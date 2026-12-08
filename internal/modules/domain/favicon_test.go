// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

func TestMurmur3KnownValues(t *testing.T) {
	for in, want := range map[string]int32{"": 0, "foo": -156908512, "hello": 613153351, "The quick brown fox jumps over the lazy dog": 776992547} {
		if got := murmur3([]byte(in)); got != want {
			t.Errorf("murmur3(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFaviconFindingUsesThePageIconAndRefusesSoft404s(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	icon := []byte("\x00\x00\x01\x00\x01\x00 some icon bytes that are long enough to count")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/static/brand.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			_, _ = w.Write(icon)
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not found, but served with 200</html>"))
		}
	}))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	faviconFinding(context.Background(), c, srv.URL+"/", `<link rel="shortcut icon" href="/static/brand.ico">`, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["mmh3 (as scanner indexes store it)"] != strconv.Itoa(int(faviconHash(icon))) {
		t.Fatalf("icon: %+v", got)
	}
	got = nil
	faviconFinding(context.Background(), c, srv.URL+"/", `<html></html>`, func(f models.Finding) { got = append(got, f) })
	if len(got) != 0 {
		t.Errorf("an HTML answer at /favicon.ico was hashed: %+v", got)
	}
}
