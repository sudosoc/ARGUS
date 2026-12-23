// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package snapshot

import (
	"context"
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

// fetch converts a page to UTF-8; the WARC must not keep a header that still names the old character set, must say that the
// payload differs from the served bytes, and must file the record under the address that answered.
func TestConvertedPageIsDescribedHonestlyInTheWARC(t *testing.T) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/new", http.StatusFound) })
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=windows-1256")
		w.Write([]byte("<html><body>\xd3\xed\xdd</body></html>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{})
	dir := t.TempDir()
	m, err := Take(context.Background(), c, srv.URL+"/old", dir, false, "test")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, m.Files[0].Name))
	s := string(b)
	if strings.Contains(strings.ToLower(s), "windows-1256") {
		t.Fatalf("header still names the old character set:\n%s", s)
	}
	if !strings.Contains(s, "WARC-Target-URI: "+srv.URL+"/new") {
		t.Fatalf("record not filed under the final address:\n%s", s)
	}
	if m.WARCPayloadDigest == "" || !strings.Contains(s, "WARC-Payload-Digest: "+m.WARCPayloadDigest) {
		t.Fatalf("manifest does not carry the digest of what the WARC stores: %+v", m)
	}
}
