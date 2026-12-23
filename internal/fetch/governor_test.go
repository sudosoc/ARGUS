// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/hostgov"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

// throttle answers 429 to any request that comes less than gap after the last accepted one (a 5 requests/second site).
func throttle(gap time.Duration, n429 *int, accepted *int) http.HandlerFunc {
	var mu sync.Mutex
	var last time.Time
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(last) < gap {
			*n429++
			w.WriteHeader(429)
			return
		}
		last = time.Now()
		*accepted++
		_, _ = w.Write([]byte("<title>ok</title>"))
	}
}

func runThrottled(t *testing.T, memory bool) (n429, accepted int) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	oldI, oldT := HostInterval, CacheTTL
	HostInterval, CacheTTL = 0, 0
	defer func() { HostInterval, CacheTTL = oldI, oldT }()
	srv := httptest.NewServer(throttle(200*time.Millisecond, &n429, &accepted))
	defer srv.Close()
	c, err := httpx.New(httpx.Options{Retries: 0})
	if err != nil {
		t.Fatal(err)
	}
	f := &Fetcher{c: c, cache: map[string]cached{}, hosts: map[string]*hostSlot{}}
	for i := 0; i < 12; i++ {
		if !memory {
			c.Gov = hostgov.New() // the old behaviour: nothing is remembered between requests
		}
		f.Get(context.Background(), srv.URL+"/p", Options{NoCache: true})
	}
	return
}

func TestGovernorCutsRateLimitAnswers(t *testing.T) {
	if testing.Short() {
		t.Skip("takes a few seconds")
	}
	base429, _ := runThrottled(t, false)
	gov429, _ := runThrottled(t, true)
	t.Logf("429 answers out of 12 requests: without memory %d, with the governor %d", base429, gov429)
	if base429 < 8 {
		t.Fatalf("the test server should throttle the memoryless client hard, got %d", base429)
	}
	if gov429*5 > base429 { // at least 80 % fewer
		t.Fatalf("governor: %d 429s vs %d without it", gov429, base429)
	}
}
