// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pool

import (
	"context"
	"testing"
	"time"
)

// Replaces the assertion-free TestCloseIdempotentAndClampedArgs: a pool clamped to zero workers would never run the task.
func TestZeroWorkersAndNegativeQueueStillRunTasks(t *testing.T) {
	p := New(0, -5)
	done := make(chan struct{})
	if err := p.Submit(context.Background(), func() { close(done) }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("task never ran: the clamp left no worker")
	}
	p.Close()
	p.Close()
}
