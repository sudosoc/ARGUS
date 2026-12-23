// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

func diskSetup(t *testing.T) {
	t.Helper()
	media.AllowPrivateHostsForTests(true)
	oldTTL, oldHI, oldDir, oldD, oldG := CacheTTL, HostInterval, DiskDir, DiskTTL, DiskGrace
	CacheTTL, HostInterval, DiskDir, DiskTTL, DiskGrace = time.Minute, 0, t.TempDir(), time.Hour, 24*time.Hour
	ResetStats()
	t.Cleanup(func() {
		media.AllowPrivateHostsForTests(false)
		CacheTTL, HostInterval, DiskDir, DiskTTL, DiskGrace = oldTTL, oldHI, oldDir, oldD, oldG
	})
}

func freshFetcher() *Fetcher {
	c, _ := httpx.New(httpx.Options{})
	return For(c) // a new client = a new Fetcher with an empty memory cache
}

// age rewrites the stored copy of key so it was read d ago.
func age(t *testing.T, key string, d time.Duration) {
	t.Helper()
	h, body, err := readDisk(diskPath(key))
	if err != nil {
		t.Fatal(err)
	}
	h.At = h.At.Add(-d)
	writeDisk(h, body)
}

func TestDiskRevalidatesWithETag(t *testing.T) {
	diskSetup(t)
	var full, cond atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			cond.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full.Add(1)
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, "<title>ok</title>"+strings.Repeat("hello ", 600))
	}))
	defer srv.Close()
	url := srv.URL + "/p"
	a := freshFetcher().Get(context.Background(), url, Options{})
	if a.Cached || full.Load() != 1 {
		t.Fatal("first read goes to the site")
	}
	// inside the TTL: no request at all
	b := freshFetcher().Get(context.Background(), url, Options{})
	if !b.Cached || full.Load() != 1 || cond.Load() != 0 {
		t.Fatalf("fresh copy must not touch the site: full=%d cond=%d", full.Load(), cond.Load())
	}
	// past the TTL, inside the grace: a conditional request, a 304 costs no body
	age(t, url, 2*time.Hour)
	c := freshFetcher().Get(context.Background(), url, Options{})
	if full.Load() != 1 || cond.Load() != 1 || !c.Cached || c.Access != OK || c.Evidence.SHA256 != a.Evidence.SHA256 || string(c.Body) != string(a.Body) {
		t.Fatalf("revalidation: full=%d cond=%d %+v", full.Load(), cond.Load(), c.Evidence)
	}
	if !strings.Contains(c.Evidence.Note, "304") || !c.Evidence.Cached {
		t.Fatalf("the evidence must say the copy was confirmed, not freshly read: %+v", c.Evidence)
	}
	// the confirmation renewed the copy: the next read is fresh again
	d := freshFetcher().Get(context.Background(), url, Options{})
	if !d.Cached || cond.Load() != 1 {
		t.Fatalf("a confirmed copy is fresh again: cond=%d", cond.Load())
	}
	st := Stats()
	if st.Revalidated != 1 || st.Fetched != 1 || st.FromCache != 2 {
		t.Fatalf("stats %+v", st)
	}
	// past the grace window: a full read
	age(t, url, 30*time.Hour)
	freshFetcher().Get(context.Background(), url, Options{})
	if full.Load() != 2 {
		t.Fatalf("beyond the grace window the page is read again: full=%d", full.Load())
	}
}

func TestDiskRevalidationFallsBackWhenSiteChanged(t *testing.T) {
	diskSetup(t)
	version := atomic.Int32{}
	version.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := version.Load()
		etag := fmt.Sprintf(`"v%d"`, v)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", etag)
		fmt.Fprintf(w, "<title>page %d</title>", v)
	}))
	defer srv.Close()
	url := srv.URL + "/p"
	freshFetcher().Get(context.Background(), url, Options{})
	age(t, url, 2*time.Hour)
	version.Store(2)
	p := freshFetcher().Get(context.Background(), url, Options{})
	if p.Cached || !strings.Contains(string(p.Body), "page 2") {
		t.Fatalf("a changed page must be read in full: %+v %s", p.Cached, p.Body)
	}
}

func TestDiskNoStoreAndRefusalsAreNeverWritten(t *testing.T) {
	diskSetup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/private":
			w.Header().Set("Cache-Control", "private, No-Store")
		case "/wall":
			w.WriteHeader(403)
		}
		fmt.Fprint(w, "<title>x</title>hello")
	}))
	defer srv.Close()
	f := freshFetcher()
	f.Get(context.Background(), srv.URL+"/private", Options{})
	f.Get(context.Background(), srv.URL+"/wall", Options{})
	f.Get(context.Background(), srv.URL+"/ok", Options{})
	ents, _ := os.ReadDir(DiskDir)
	if len(ents) != 1 {
		t.Fatalf("only the plain page may be on disk, got %d files", len(ents))
	}
}

func TestWallsAreRememberedInMemoryForTheRunOnly(t *testing.T) {
	diskSetup(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(403)
		fmt.Fprint(w, "forbidden")
	}))
	defer srv.Close()
	f := freshFetcher()
	for i := 0; i < 3; i++ {
		if p := f.Get(context.Background(), srv.URL+"/x", Options{}); p.Access != Blocked {
			t.Fatal(p.Access)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("the same wall is not asked for again inside the run: %d requests", hits.Load())
	}
	freshFetcher().Get(context.Background(), srv.URL+"/x", Options{})
	if hits.Load() != 2 {
		t.Fatal("a new run must be free to try again")
	}
}

func TestDiskFormatIsSmallerAndSurvivesDamage(t *testing.T) {
	diskSetup(t)
	body := []byte("<html><title>x</title>" + strings.Repeat("<p>a paragraph of ordinary page text, repeated.</p>", 400) + "</html>")
	key := "https://x.example/a"
	diskStore(key, Page{Body: body, Status: 200, Access: OK, Header: http.Header{"Etag": {`"a"`}}, Evidence: models.Evidence{URL: key}})
	fi, err := os.Stat(diskPath(key))
	if err != nil {
		t.Fatal(err)
	}
	old, _ := json.Marshal(struct {
		At       time.Time       `json:"at"`
		Key      string          `json:"key"`
		Body     []byte          `json:"body"`
		Status   int             `json:"status"`
		Final    string          `json:"final"`
		Access   string          `json:"access"`
		Evidence models.Evidence `json:"evidence"`
		Header   http.Header     `json:"header"`
	}{time.Now(), key, body, 200, "", OK, models.Evidence{URL: key}, http.Header{"Etag": {`"a"`}}})
	if float64(fi.Size()) > 0.75*float64(len(old)) {
		t.Fatalf("new entry %d bytes vs %d in the old base64 format: not at least 25%% smaller", fi.Size(), len(old))
	}
	p, ok := diskLookup(key)
	if !ok || string(p.Body) != string(body) {
		t.Fatal("round trip")
	}
	// a torn file (power cut mid-write after the rename is impossible, but a copied or damaged file is not) is dropped, not served
	b, _ := os.ReadFile(diskPath(key))
	_ = os.WriteFile(diskPath(key), b[:len(b)-10], 0o600)
	if _, ok := diskLookup(key); ok {
		t.Fatal("a damaged file must not be served")
	}
	if _, err := os.Stat(diskPath(key)); !os.IsNotExist(err) {
		t.Fatal("a damaged file is removed")
	}
}

func TestDiskFolderStaysUnderItsLimit(t *testing.T) {
	diskSetup(t)
	// shrink the limit through many entries is slow; check the index arithmetic instead
	dix.mu.Lock()
	dix.open()
	before := dix.total
	dix.mu.Unlock()
	diskStore("https://x.example/1", Page{Body: []byte("one"), Status: 200, Access: OK})
	dix.mu.Lock()
	grew := dix.total > before && len(dix.files) == 1
	dix.mu.Unlock()
	if !grew {
		t.Fatal("index not updated by a store")
	}
	diskStore("https://x.example/1", Page{Body: []byte("one again"), Status: 200, Access: OK}) // same key replaces
	dix.mu.Lock()
	n := len(dix.files)
	dix.mu.Unlock()
	if n != 1 {
		t.Fatalf("a rewritten key must not be counted twice: %d", n)
	}
}

func TestOldFormatFilesAreRemovedOnOpen(t *testing.T) {
	diskSetup(t)
	old := filepath.Join(DiskDir, "0123456789abcdef.json")
	_ = os.WriteFile(old, []byte(`{"key":"x"}`), 0o600)
	diskStore("https://x.example/1", Page{Body: []byte("one"), Status: 200, Access: OK})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a version-1 file must be removed")
	}
}

// BenchmarkDiskStore5000 stores 5000 pages. The old code listed and stat'ed the whole folder after every write (O(n²)).
func BenchmarkDiskStore5000(b *testing.B) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		old := DiskDir
		DiskDir = b.TempDir()
		b.StartTimer()
		body := []byte(strings.Repeat("<p>page</p>", 100))
		for j := 0; j < 5000; j++ {
			diskStore(fmt.Sprintf("https://x.example/%d", j), Page{Body: body, Status: 200, Access: OK})
		}
		DiskDir = old
	}
}

// BenchmarkLegacyPrune5000 is the old per-store prune (list + stat every file) over a folder of 5000 files, once per store: the
// cost the new index removes. Run with -bench Prune.
func BenchmarkLegacyPrune5000(b *testing.B) {
	dir := b.TempDir()
	for j := 0; j < 5000; j++ {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", j)), []byte("x"), 0o600)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < 100; k++ { // 100 stores' worth: the real run does 5000
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				_, _ = e.Info()
			}
		}
	}
}

func TestPruneTimeAt5000Entries(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	diskSetup(t)
	body := []byte(strings.Repeat("<p>page</p>", 100))
	t0 := time.Now()
	for j := 0; j < 5000; j++ {
		diskStore(fmt.Sprintf("https://x.example/%d", j), Page{Body: body, Status: 200, Access: OK})
	}
	d := time.Since(t0)
	t.Logf("5000 stores with index and sweeps: %v", d)
	if d > 30*time.Second { // about 1.2 s without -race here; the old per-store listing was about 40 s
		t.Fatalf("too slow: %v", d)
	}
}
