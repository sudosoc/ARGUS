// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/hostgov"
)

// A host that throttles: the first n answers are 429. The governor must space the requests that follow, and it must
// send far fewer requests into the throttle than a client with no memory of it.
func TestGovernorSpacesRequestsToAThrottlingHost(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		n := len(times)
		mu.Unlock()
		if n <= 3 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c := newClient(t, Options{Retries: 0})
	for i := 0; i < 5; i++ {
		if _, err := c.Do(context.Background(), Request{URL: srv.URL}); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(times) != 5 {
		t.Fatalf("requests %d", len(times))
	}
	g1, g2 := times[2].Sub(times[1]), times[3].Sub(times[2])
	if g1 < 900*time.Millisecond || g2 < 1900*time.Millisecond {
		t.Fatalf("spacing did not grow after each 429: %v then %v", g1, g2)
	}
	if st := c.Gov.Stats(); len(st) != 1 || st[0].Signals != 3 || st[0].PeakMS < 4000 {
		t.Fatalf("stats %+v", st)
	}
}

func TestGovernorObeysRetryAfterDateForLaterRequests(t *testing.T) {
	var first sync.Once
	var at []time.Time
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		first.Do(func() {
			w.Header().Set("Retry-After", time.Now().Add(2500*time.Millisecond).UTC().Format(http.TimeFormat))
			w.WriteHeader(503)
		})
	}))
	defer srv.Close()
	c := newClient(t, Options{Retries: 0})
	_, _ = c.Do(context.Background(), Request{URL: srv.URL})
	_, _ = c.Do(context.Background(), Request{URL: srv.URL})
	mu.Lock()
	defer mu.Unlock()
	if d := at[1].Sub(at[0]); d < time.Second {
		t.Fatalf("the next request went out %v after a 503 with an HTTP-date Retry-After", d)
	}
}

func TestGovernorSpacedRequestsAreNotWaitedOnTwice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	c := newClient(t, Options{})
	c.Gov.Report(hostKey(srv.URL), hostgov.RateLimit, 0)
	t0 := time.Now()
	_, _ = c.Do(context.Background(), Request{URL: srv.URL, Spaced: true})
	_, _ = c.Do(context.Background(), Request{URL: srv.URL, Spaced: true})
	if time.Since(t0) > 800*time.Millisecond {
		t.Fatal("Spaced must skip the governor's wait")
	}
}

func TestSignalFor(t *testing.T) {
	for st, want := range map[int]hostgov.Signal{200: hostgov.OK, 404: hostgov.OK, 429: hostgov.RateLimit, 503: hostgov.RateLimit, 403: hostgov.Refusal, 500: hostgov.OK} {
		if SignalFor(st) != want {
			t.Errorf("%d", st)
		}
	}
}
