// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

// A slow service must not hold back the others: results arrive as they are known, and a failing one is tried once.
func TestStreamEmitsEachResultAsItArrivesAndDoesNotRetry(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/slow":
			time.Sleep(400 * time.Millisecond)
		case "/down":
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	old := Sources
	Sources = []Source{{"fast", "x", srv.URL + "/fast"}, {"slow", "x", srv.URL + "/slow"}, {"down", "x", srv.URL + "/down"}}
	defer func() { Sources = old }()

	c, _ := httpx.New(httpx.Options{Retries: 3})
	start := time.Now()
	var order []string
	var firstAt time.Duration
	Stream(context.Background(), c, func(r Result) {
		if len(order) == 0 {
			firstAt = time.Since(start)
		}
		order = append(order, r.Name)
	})
	if len(order) != 3 || order[2] != "slow" {
		t.Errorf("the slow service must come last, got %v", order)
	}
	if firstAt > 300*time.Millisecond {
		t.Errorf("the first result waited for the slow one: %v", firstAt)
	}
	if calls["/down"] != 1 {
		t.Errorf("a status probe makes one attempt, got %d", calls["/down"])
	}
	res := Check(context.Background(), c)
	if len(res) != 3 || res[0].OK || res[0].Name != "down" {
		t.Errorf("Check lists failures first: %+v", res)
	}
}
