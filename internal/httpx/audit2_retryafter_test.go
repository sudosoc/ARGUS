// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetryAfterParsing(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"2": 2 * time.Second, " 3 ": 3 * time.Second, "0": 0, "-4": 0, "": 0, "soon": 0,
		"600":                           6 * time.Second, // capped
		"Wed, 21 Oct 2026 07:28:00 GMT": 0,               // the date form is not read; the normal back-off applies
	} {
		h := http.Header{}
		if in != "" {
			h.Set("Retry-After", in)
		}
		if got := retryAfter(h); got != want {
			t.Errorf("%q -> %v want %v", in, got, want)
		}
	}
}

func TestDoObeysRetryAfterOn429(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c := newClient(t, Options{Retries: 1})
	t0 := time.Now()
	r, err := c.Do(context.Background(), Request{URL: srv.URL})
	if err != nil || r.StatusCode != 200 || n.Load() != 2 {
		t.Fatalf("err=%v attempts=%d", err, n.Load())
	}
	if d := time.Since(t0); d < 900*time.Millisecond {
		t.Fatalf("did not wait for Retry-After: %v", d)
	}
}
