// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package pool implements a bounded worker pool shared by all modules, so the
// total number of in-flight tasks stays fixed no matter how many modules or
// targets are queued. Each module submits through its own lane and the workers
// take from the lanes in turn, so one module with ten thousand tasks cannot keep
// the others waiting behind its queue.
package pool

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

type core struct {
	mu     sync.Mutex
	lanes  []*lane
	next   int
	closed bool
	wake   chan struct{} // a task was queued or the pool was closed
	work   chan func()   // handed to the workers
	idle   chan struct{} // one token per worker that is ready: a task is taken from a lane only when a worker can start it at once
	wg     sync.WaitGroup
	once   sync.Once
	queue  int
	// submitting counts Submit calls in progress. A lane without a buffer takes a task only while the dispatcher is receiving, so the
	// dispatcher keeps polling while any Submit is waiting instead of sleeping until the next wake-up.
	submitting atomic.Int64
}

type lane struct{ ch chan func() }

// Pool runs submitted functions on a fixed number of goroutines. A Pool value is a view onto the shared workers: New returns the
// first view, Lane returns another one with its own queue.
type Pool struct {
	c *core
	l *lane
}

// New starts workers goroutines consuming queues of the given capacity (one per lane).
func New(workers, queue int) *Pool {
	if workers < 1 {
		workers = 1
	}
	if queue < 0 {
		queue = 0
	}
	c := &core{wake: make(chan struct{}, 1), work: make(chan func()), idle: make(chan struct{}, workers), queue: queue}
	p := &Pool{c: c, l: c.newLane()}
	c.wg.Add(workers + 1)
	for i := 0; i < workers; i++ {
		go c.worker()
	}
	go c.dispatch()
	return p
}

func (c *core) newLane() *lane {
	l := &lane{ch: make(chan func(), c.queue)}
	c.mu.Lock()
	c.lanes = append(c.lanes, l)
	c.mu.Unlock()
	return l
}

// Lane returns a view of the same workers with a queue of its own. Give each module its own lane.
func (p *Pool) Lane() *Pool { return &Pool{c: p.c, l: p.c.newLane()} }

func (c *core) worker() {
	defer c.wg.Done()
	c.idle <- struct{}{}
	for fn := range c.work {
		func() {
			// A misbehaving task must not take the whole process down.
			defer func() { _ = recover() }()
			fn()
		}()
		c.idle <- struct{}{}
	}
}

// pick takes one waiting task, starting after the lane served last, so every lane with work is served in turn.
func (c *core) pick() (func(), bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.lanes)
	for i := 0; i < n; i++ {
		k := (c.next + i) % n
		select {
		case fn := <-c.lanes[k].ch:
			c.next = (k + 1) % n
			return fn, true
		default:
		}
	}
	return nil, false
}

func (c *core) dispatch() {
	defer c.wg.Done()
	defer close(c.work)
	for {
		<-c.idle // a worker is free: only now is a task taken from a lane, so a full pool keeps back-pressure on Submit
		fn, ok := c.waitTask()
		if !ok {
			return
		}
		c.work <- fn
	}
}

// waitTask returns the next task in lane order, waiting for one; it reports false once the pool is closed and every lane is empty.
func (c *core) waitTask() (func(), bool) {
	for {
		if fn, ok := c.pick(); ok {
			return fn, true
		}
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			if fn, ok := c.pick(); ok {
				return fn, true
			}
			return nil, false // closed and every lane empty
		}
		if c.submitting.Load() > 0 {
			time.Sleep(200 * time.Microsecond)
			continue
		}
		<-c.wake
	}
}

func (c *core) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Submit enqueues fn on this view's lane, blocking while that lane is full (back-pressure).
// It returns ctx.Err() if the context ends first; fn is then NOT run.
// Submit must not be called after Close.
func (p *Pool) Submit(ctx context.Context, fn func()) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	p.c.submitting.Add(1)
	defer p.c.submitting.Add(-1)
	p.c.signal()
	select {
	case p.l.ch <- fn:
		p.c.signal()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting work and waits for queued tasks to finish. Call it once, on the Pool New returned.
func (p *Pool) Close() {
	p.c.once.Do(func() {
		p.c.mu.Lock()
		p.c.closed = true
		p.c.mu.Unlock()
		p.c.signal()
	})
	p.c.wg.Wait()
}
