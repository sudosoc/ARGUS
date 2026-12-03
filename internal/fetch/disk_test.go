// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

func TestDiskCacheSurvivesANewFetcherAndExpires(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	oldTTL, oldHI, oldDir, oldD := CacheTTL, HostInterval, DiskDir, DiskTTL
	CacheTTL, HostInterval, DiskDir, DiskTTL = time.Minute, 0, t.TempDir(), time.Hour
	defer func() { CacheTTL, HostInterval, DiskDir, DiskTTL = oldTTL, oldHI, oldDir, oldD }()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/boom" {
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, "hello")
	}))
	defer srv.Close()
	get := func(path string) Page {
		c, _ := httpx.New(httpx.Options{}) // a new client = a new Fetcher with an empty memory cache
		return For(c).Get(context.Background(), srv.URL+path, Options{})
	}
	a := get("/x")
	b := get("/x")
	if hits != 1 || !b.Cached || string(b.Body) != "hello" || b.Evidence.SHA256 != a.Evidence.SHA256 {
		t.Fatalf("second read must come from disk: hits=%d %+v", hits, b)
	}
	if st, _ := os.ReadDir(DiskDir); len(st) != 1 {
		t.Fatalf("one file expected: %v", st)
	}
	fi, _ := os.Stat(filepath.Join(DiskDir, mustName(t)))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	get("/boom")
	get("/boom")
	if hits != 3 {
		t.Fatalf("errors must not be cached on disk: hits=%d", hits)
	}
	DiskTTL = time.Nanosecond
	time.Sleep(5 * time.Millisecond)
	get("/x")
	if hits != 4 {
		t.Fatalf("an expired file must not be used: hits=%d", hits)
	}
}

func mustName(t *testing.T) string {
	ents, _ := os.ReadDir(DiskDir)
	if len(ents) == 0 {
		t.Fatal("no file")
	}
	return ents[0].Name()
}
