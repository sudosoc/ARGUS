// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package snapshot

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

func TestTakeWritesWARCAndManifest(t *testing.T) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "secret=1")
		fmt.Fprint(w, "<html>hello page</html>")
	}))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{})
	dir := t.TempDir()
	m, err := Take(context.Background(), c, srv.URL+"/a/b", dir, false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != 200 || m.BodySHA256 == "" || len(m.Files) != 1 || !strings.HasSuffix(m.Files[0].Name, ".warc") {
		t.Fatalf("%+v", m)
	}
	b, _ := os.ReadFile(filepath.Join(dir, m.Files[0].Name))
	s := string(b)
	if !strings.HasPrefix(s, "WARC/1.1") || !strings.Contains(s, "WARC-Type: warcinfo") || !strings.Contains(s, "WARC-Target-URI: "+srv.URL+"/a/b") ||
		!strings.Contains(s, "hello page") || strings.Contains(s, "secret=1") || !strings.Contains(s, "WARC-Payload-Digest: sha256:") {
		t.Fatalf("bad WARC: %s", s)
	}
	if fi, _ := os.Stat(filepath.Join(dir, m.Files[0].Name)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if _, err := Take(context.Background(), c, "ftp://x", dir, false, "t"); err == nil {
		t.Fatal("non-http accepted")
	}
	media.AllowPrivateHostsForTests(false)
	if _, err := Take(context.Background(), c, srv.URL, dir, false, "t"); err == nil {
		t.Fatal("private host must be refused")
	}
}

func TestTimestampAndArchiveAreOptInAndWork(t *testing.T) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	var got int
	cal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 64)
		n, _ := r.Body.Read(b)
		got = n
		w.Write([]byte("\xf0\x10aaaaaaaaaaaaaaaa\x00\x83\xdf\xe3\x0d\x2e\xf9\x0c\x8e"))
	}))
	defer cal.Close()
	arch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Location", "/web/20260101000000/"+strings.TrimPrefix(r.URL.Path, "/save/"))
	}))
	defer arch.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>x</html>") }))
	defer page.Close()
	oc, oa := Calendars, ArchiveBase
	Calendars, ArchiveBase = []string{"http://127.0.0.1:1", cal.URL}, arch.URL+"/save/"
	defer func() { Calendars, ArchiveBase = oc, oa }()
	c, _ := httpx.New(httpx.Options{})
	dir := t.TempDir()
	m, err := Take(context.Background(), c, page.URL, dir, false, "t")
	if err != nil || len(m.Files) != 1 || m.Archive != "" {
		t.Fatalf("nothing third-party may happen by default: %+v %v", m, err)
	}
	m, err = Take(context.Background(), c, page.URL+"/z", dir, false, "t", Extra{Timestamp: true, Archive: true})
	if err != nil || len(m.Files) != 2 || got != 32 || !strings.Contains(m.Archive, "/web/2026") {
		t.Fatalf("%+v %v got=%d", m, err, got)
	}
	var ots string
	for _, f := range m.Files {
		if strings.Contains(f.Name, ".ots") {
			ots = strings.Fields(f.Name)[0]
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, ots))
	if !strings.HasPrefix(string(b), "\x00OpenTimestamps\x00\x00Proof\x00") || len(b) < 31+2+32 {
		t.Fatalf("bad .ots: %q", b)
	}
}
