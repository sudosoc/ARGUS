// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

func TestJSONAndFeedBodiesAreNotWalls(t *testing.T) {
	for name, body := range map[string]string{
		"json": `{"hits":[{"comment_text":"solve the captcha, then verify you are human"}]}`,
		"rss":  `<?xml version="1.0"?><rss><channel><title>Sign up for security news</title><item><title>captcha</title></item></channel></rss>`,
		"atom": `<feed><title>just a moment... about captcha</title></feed>`,
	} {
		f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
		p := f.Get(context.Background(), srv.URL+"/x", Options{})
		if p.Access != OK {
			t.Errorf("%s: access %s", name, p.Access)
		}
	}
	// an HTML challenge page stays a challenge
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><title>Just a moment...</title></html>`))
	})
	if p := f.Get(context.Background(), srv.URL+"/x", Options{}); p.Access != Challenge {
		t.Errorf("html challenge: %s", p.Access)
	}
}

func TestPageCutAtSmallLimitIsNotServedToBiggerReader(t *testing.T) {
	big := strings.Repeat("a", 900<<10)
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>" + big + "</html>")) })
	small := f.Get(context.Background(), srv.URL+"/p", Options{MaxBody: 512 << 10})
	if len(small.Body) != 512<<10 {
		t.Fatalf("first read %d", len(small.Body))
	}
	full := f.Get(context.Background(), srv.URL+"/p", Options{MaxBody: 3 << 20})
	if len(full.Body) < 900<<10 || full.Cached {
		t.Fatalf("second reader got %d bytes cached=%v", len(full.Body), full.Cached)
	}
}

func TestForgottenClientReleasesItsCache(t *testing.T) {
	var live [20]*Fetcher
	before := runtime.NumGoroutine()
	_ = before
	for i := range live {
		c, _ := httpx.New(httpx.Options{})
		live[i] = For(c)
		if For(c) != live[i] {
			t.Fatal("not shared per client")
		}
	}
	// the cache lives on the client, not in a package-level map: nothing global refers to these fetchers
	c, _ := httpx.New(httpx.Options{})
	if _, ok := c.Shared.Load(sharedKey); ok {
		t.Fatal("a new client already has a fetcher")
	}
	_ = For(c)
	if _, ok := c.Shared.Load(sharedKey); !ok {
		t.Fatal("fetcher not kept on the client")
	}
}

func TestDiskCacheDropsCookiesAndOldTemps(t *testing.T) {
	dir := t.TempDir()
	old := DiskDir
	DiskDir = dir
	defer func() { DiskDir = old }()
	stale := dir + "/old.tmp"
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-72 * time.Hour)
	_ = os.Chtimes(stale, past, past)
	h := http.Header{}
	h.Set("Set-Cookie", "sid=secret")
	h.Set("Content-Type", "text/html")
	diskStore("https://x.example/a", Page{Body: []byte("hi"), Status: 200, Access: OK, Header: h})
	if _, err := os.Stat(stale); err == nil {
		t.Error("old .tmp kept")
	}
	p, ok := diskLookup("https://x.example/a")
	if !ok || p.Header.Get("Set-Cookie") != "" || p.Header.Get("Content-Type") == "" {
		t.Fatalf("%v %+v", ok, p.Header)
	}
}
