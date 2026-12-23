// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package contract is the offline "does this collector still read its source" suite. A fixture is one recorded (or, where
// a source could not be recorded, hand-written from the page's documented structure) set of answers; the replayer serves it on a local
// server, points the page reader (fetch.Rewrite) at it, runs the real collector and checks which findings come out. It sends nothing
// to the Internet. A site that changes its layout is caught the day a refreshed fixture is committed, with a diff, instead of during a
// user's run.
//
// Fixtures live in testdata/<module>/<case>.json. Record a real one with scripts/record-fixture.sh (it removes personal data), and
// say so in "kind"; a fixture whose kind is "synthetic" was written by hand and proves the parser, not the live site.
package contract

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/media"
)

// Fixture is one case's recorded answers.
type Fixture struct {
	Kind      string     `json:"kind"`     // recorded | synthetic
	Recorded  string     `json:"recorded"` // date (recorded) or note (synthetic)
	Source    string     `json:"source"`   // where it came from
	Responses []Response `json:"responses"`
}

// Response is the answer to one request. Host and Path must match; Query, when set, must match too.
type Response struct {
	Host    string            `json:"host"`
	Path    string            `json:"path"`
	Query   string            `json:"query,omitempty"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body"`
}

// Load reads a fixture file.
func Load(t testing.TB, path string) Fixture {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f Fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if f.Kind != "recorded" && f.Kind != "synthetic" {
		t.Fatalf("%s: kind must be recorded or synthetic", path)
	}
	return f
}

// Replayer serves a Fixture.
type Replayer struct {
	mu        sync.Mutex
	Unmatched []string // requests that had no recorded answer (they were answered 404)
	Asked     []string
	srv       *httptest.Server
}

// Start serves f and redirects every page read to it for the life of the test. The request https://HOST/PATH?Q is sent to
// <server>/HOST/PATH?Q, which is how a fixture response is found.
func Start(t *testing.T, f Fixture) *Replayer {
	t.Helper()
	rp := &Replayer{}
	rp.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/")
		host, path, _ := strings.Cut(rest, "/")
		path = "/" + path
		rp.mu.Lock()
		rp.Asked = append(rp.Asked, host+path)
		rp.mu.Unlock()
		for _, x := range f.Responses {
			if x.Host == host && x.Path == path && (x.Query == "" || x.Query == r.URL.RawQuery) {
				for k, v := range x.Headers {
					w.Header().Set(k, v)
				}
				st := x.Status
				if st == 0 {
					st = 200
				}
				w.WriteHeader(st)
				_, _ = w.Write([]byte(x.Body))
				return
			}
		}
		rp.mu.Lock()
		rp.Unmatched = append(rp.Unmatched, host+path)
		rp.mu.Unlock()
		w.WriteHeader(404)
	}))
	media.AllowPrivateHostsForTests(true)
	oldRW, oldHI, oldTTL := fetch.Rewrite, fetch.HostInterval, fetch.CacheTTL
	fetch.HostInterval, fetch.CacheTTL = 0, 0
	fetch.Rewrite = func(u string) string {
		rest := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		return rp.srv.URL + "/" + rest
	}
	t.Cleanup(func() {
		rp.srv.Close()
		fetch.Rewrite, fetch.HostInterval, fetch.CacheTTL = oldRW, oldHI, oldTTL
		media.AllowPrivateHostsForTests(false)
	})
	return rp
}
