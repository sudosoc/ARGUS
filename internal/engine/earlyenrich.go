// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// Early enrichment.
//
// An enricher reads the accounts the first pass found (profilecard reads each account's own profile page). It used to start only
// when the whole first pass had ended, so an account found in the first second waited for the slowest collector. The early
// enricher watches the first pass instead: each time a finding is kept, it asks the enricher which reads the case so far calls
// for (Enricher.Jobs) and starts the new ones at once, a few at a time, while the first pass goes on.
//
// The content of the case does not change, only when the reads happen:
//   - nothing read early is added to the case by itself. After the first pass, the pivot rounds and the de-duplication, the enrich
//     stage asks Jobs again, on the finished case, exactly as it would without early enrichment. It uses the result of an early read
//     only for a read that list contains, and does every other read itself. A read started early that the finished case does not
//     call for (the account was read in depth by another collector after all, or a later finding pushed it past the limit) is thrown
//     away, so there are no extra or duplicate findings, and every trust check the enricher makes runs the same way;
//   - only enrichers made of independent reads (Jobs and Read) start early; one that looks at the whole case (Run) keeps waiting for
//     the first pass, because what it does depends on everything the pass found;
//   - only enrichers whose collector is part of the first pass, at most as many early reads as the enricher's own limit, and none
//     once the first pass is over or the run is stopped;
//   - early reads are counted on the enricher's module run (ModuleRun.Early) and, when following is on, logged as a round-0 step of
//     the discovery log ("enriched").
//
// Switched on by default (Config.EarlyEnrich), off with -no-early-enrich.

// earlyRead is one read started during the first pass.
type earlyRead struct {
	done chan struct{}
	out  []models.Finding
}

// enrichWatch follows the first pass for one enricher.
type enrichWatch struct {
	en    Enricher
	limit int // the most early reads (the enricher's own limit, read from the first Jobs answer that reached it)

	mu      sync.Mutex
	kept    []models.Finding // the first pass's kept findings so far (append only)
	reads   map[string]*earlyRead
	stopped bool
	wake    chan struct{}
	sem     chan struct{}
}

// limitOf is how many reads an enricher may start early: its own EarlyLimit, or maxEarlyReads.
func limitOf(en Enricher) int {
	if en.EarlyLimit > 0 {
		return en.EarlyLimit
	}
	return maxEarlyReads
}

// earlyEnricher starts enricher reads while the first pass runs. A nil *earlyEnricher is valid and does nothing.
type earlyEnricher struct {
	e        *Engine
	target   models.Target // what the operator typed: a job list that skips typed links needs it
	ctx      context.Context
	cancel   context.CancelFunc
	watches  []*enrichWatch
	quit     chan struct{}  // closed when the first pass is over
	planners sync.WaitGroup // one per watch; stop waits for them, so no list is computed while later stages change the case
	reads    sync.WaitGroup
	live     sync.Once
}

// maxEarlyReads bounds the reads one enricher may start early.
const maxEarlyReads = 200

// earlyLook is the least time between two looks at the growing first pass, so a scan that keeps a finding every few milliseconds
// does not make the planner recompute its list for every one.
var earlyLook = 150 * time.Millisecond

func (e *Engine) newEarlyEnricher(ctx context.Context, mods []scanner.Scanner) *earlyEnricher {
	if !e.cfg.EarlyEnrich {
		return nil
	}
	inPass := map[string]bool{}
	for _, m := range mods {
		inPass[m.Name()] = true
	}
	ee := &earlyEnricher{e: e, quit: make(chan struct{})}
	ee.ctx, ee.cancel = context.WithCancel(ctx)
	for _, en := range e.enrichers {
		if !en.split() || !inPass[en.Module] {
			continue // a whole-case enricher, or one whose collector is not in the first pass: the old path
		}
		w := &enrichWatch{en: en, limit: limitOf(en), reads: map[string]*earlyRead{}, wake: make(chan struct{}, 1), sem: make(chan struct{}, en.parallel())}
		ee.watches = append(ee.watches, w)
		ee.planners.Add(1)
		go ee.plan(w)
	}
	if len(ee.watches) == 0 {
		ee.cancel()
		return nil
	}
	return ee
}

// seen is the first pass's kept hook.
func (ee *earlyEnricher) seen(f models.Finding) {
	for _, w := range ee.watches {
		w.mu.Lock()
		if !w.stopped {
			w.kept = append(w.kept, f)
		}
		w.mu.Unlock()
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
}

// plan starts the reads the case so far calls for, each time the first pass keeps something new.
func (ee *earlyEnricher) plan(w *enrichWatch) {
	defer ee.planners.Done()
	for {
		select {
		case <-ee.ctx.Done():
			return
		case <-ee.quit:
			return
		case <-w.wake:
		}
		w.mu.Lock()
		snap := w.kept[:len(w.kept):len(w.kept)] // append only: the prefix never changes
		w.mu.Unlock()
		for _, j := range w.en.Jobs(&models.Report{Target: ee.target, Findings: snap}) {
			w.mu.Lock()
			_, dup := w.reads[j.Key]
			if dup || len(w.reads) >= w.limit || w.stopped {
				w.mu.Unlock()
				continue
			}
			r := &earlyRead{done: make(chan struct{})}
			w.reads[j.Key] = r
			w.mu.Unlock()
			ee.started(w)
			ee.reads.Add(1)
			go ee.read(w, j, r)
		}
		select { // look again at most this often
		case <-ee.ctx.Done():
			return
		case <-ee.quit:
			return
		case <-time.After(earlyLook):
		}
	}
}

// started tells the live view, once, that the enricher began working while the first pass runs.
func (ee *earlyEnricher) started(w *enrichWatch) {
	if ee.e.OnModule == nil {
		return
	}
	ee.live.Do(func() {
		ee.e.OnModule(ModuleLive{Name: w.en.Module + " (enrich)", State: "running", Started: time.Now().UTC(), Phase: "early"})
	})
}

func (ee *earlyEnricher) read(w *enrichWatch, j EnrichJob, r *earlyRead) {
	defer ee.reads.Done()
	defer close(r.done)
	select {
	case w.sem <- struct{}{}:
	case <-ee.ctx.Done():
		return
	}
	defer func() { <-w.sem }()
	if ee.ctx.Err() != nil {
		return
	}
	r.out = ee.e.readJob(ee.ctx, w.en, j)
}

// stop ends early starts when the first pass is over: reads already started go on, nothing new is started, and it returns once
// no planner is looking at the case any more.
func (ee *earlyEnricher) stop() {
	if ee == nil {
		return
	}
	for _, w := range ee.watches {
		w.mu.Lock()
		w.stopped = true
		w.kept = nil
		w.mu.Unlock()
	}
	close(ee.quit)
	ee.planners.Wait()
}

// take returns the early read of one job of an enricher, if one was started.
func (ee *earlyEnricher) take(module, key string) *earlyRead {
	if ee == nil {
		return nil
	}
	for _, w := range ee.watches {
		if w.en.Module != module {
			continue
		}
		w.mu.Lock()
		r := w.reads[key]
		w.mu.Unlock()
		return r
	}
	return nil
}

// close cancels the reads nobody used and waits for every early goroutine, so none outlives the run.
func (ee *earlyEnricher) close() {
	if ee == nil {
		return
	}
	ee.cancel()
	ee.planners.Wait()
	ee.reads.Wait()
}

// runJobs does the reads Jobs picks from the finished case, in that order, taking each from the early enricher when it was started
// there and reading it now otherwise, and hands the findings to emit in job order. It returns how many reads came from early.
func (e *Engine) runJobs(ctx context.Context, en Enricher, rep *models.Report, early *earlyEnricher, emit func(models.Finding)) int {
	jobs := en.Jobs(rep)
	out := make([][]models.Finding, len(jobs))
	fromEarly := make([]*earlyRead, len(jobs))
	sem := make(chan struct{}, en.parallel())
	var wg sync.WaitGroup
	for i, j := range jobs {
		if r := early.take(en.Module, j.Key); r != nil {
			fromEarly[i] = r
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() == nil {
				out[i] = e.readJob(ctx, en, j)
			}
		}()
	}
	usedEarly := 0
	for i, r := range fromEarly {
		if r == nil {
			continue
		}
		select {
		case <-r.done:
		case <-ctx.Done():
			continue
		}
		out[i] = r.out
		usedEarly++
	}
	wg.Wait()
	for _, fs := range out {
		for _, f := range fs {
			emit(f)
		}
	}
	return usedEarly
}

// noteEarlyEnrich writes into the discovery log (when there is one) that an enricher's reads started during the first pass. The
// step is filed with the other round-0 steps.
func noteEarlyEnrich(rep *models.Report, module string, early, results int) {
	d := rep.Discovery
	if d == nil {
		return
	}
	st := models.DiscoveryStep{Round: 0, Early: true, Action: "enriched", Source: module + " (enrich)", Findings: results,
		Reason: fmt.Sprintf("%d of the accounts this collector reads were read while the first pass still ran; the list of accounts to read was then taken from the finished case, as without early reading", early)}
	at := len(d.Steps)
	for i, s := range d.Steps {
		if s.Round > 0 {
			at = i
			break
		}
	}
	d.Steps = append(d.Steps[:at], append([]models.DiscoveryStep{st}, d.Steps[at:]...)...)
}
