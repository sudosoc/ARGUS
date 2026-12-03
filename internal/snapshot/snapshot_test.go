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
