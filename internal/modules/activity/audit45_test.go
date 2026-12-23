// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func scanOnce(t *testing.T, handle string) []models.Finding {
	t.Helper()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	d := scanner.Deps{HTTP: c, Pool: pool.New(2, 8)}
	defer d.Pool.Close()
	var got []models.Finding
	var mu sync.Mutex
	if err := New().Scan(context.Background(), models.Target{Username: handle}, d, func(f models.Finding) { mu.Lock(); got = append(got, f); mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	return got
}

func useOnly(t *testing.T, srv string) {
	oldS, oldG, oldH := sources, githubAPI, hnAPI
	t.Cleanup(func() { sources, githubAPI, hnAPI = oldS, oldG, oldH })
	sources = map[string]func(context.Context, *httpx.Client, string) []time.Time{"GitHub": githubTimes, "Hacker News": hnTimes}
	githubAPI, hnAPI = srv, srv
}

func TestHandlesAreEscapedInRequests(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.WriteHeader(404)
	}))
	defer srv.Close()
	useOnly(t, srv.URL)
	for _, h := range []string{"bob#1234", "a&b", "a?b"} {
		scanOnce(t, h)
	}
	for _, s := range seen {
		if strings.Contains(s, "/users/bob/") || strings.Contains(s, "author_bob&") || strings.Contains(s, "author_a&") || strings.Contains(s, "/users/a/") {
			t.Errorf("handle was cut by URL syntax: %s", s)
		}
	}
	if len(seen) != 6 {
		t.Errorf("requests: %v", seen)
	}
}

func TestRefusedSourceIsAGapNotNoActivity(t *testing.T) {
	code := 403
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
	defer srv.Close()
	useOnly(t, srv.URL)
	got := scanOnce(t, "alice")
	if len(got) != 2 {
		t.Fatalf("want one gap per source, got %+v", got)
	}
	for _, f := range got {
		if f.Status != models.StatusError || !strings.Contains(f.Details["error"], "HTTP 403") {
			t.Errorf("gap: %+v", f)
		}
	}
	code = 404
	if got := scanOnce(t, "alice"); len(got) != 0 {
		t.Errorf("a 404 must stay silent: %+v", got)
	}
}

func TestUnreadableAnswerIsAGap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>maintenance</html>")) }))
	defer srv.Close()
	useOnly(t, srv.URL)
	got := scanOnce(t, "alice")
	if len(got) != 2 {
		t.Fatalf("want one gap per source: %+v", got)
	}
	for _, f := range got {
		if f.Status != models.StatusError || !strings.Contains(f.Details["error"], "unreadable") {
			t.Errorf("%+v", f)
		}
	}
}
