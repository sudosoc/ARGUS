// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package doc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

func TestFetchTextChecksEveryRedirectHop(t *testing.T) {
	// The guard still refuses an address with embedded credentials when private hosts are allowed for tests, so a redirect
	// to one stands for "a redirect to an address the guard refuses".
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>internal secret</body></html>"))
	}))
	defer target.Close()
	pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(target.URL, "http://", "http://u:p@", 1)+"/", http.StatusFound)
	}))
	defer pub.Close()
	c, err := httpx.New(httpx.Options{Timeout: 5e9})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FetchText(context.Background(), c, pub.URL+"/"); err == nil {
		t.Fatal("a redirect to a refused address was followed")
	}
	if hits.Load() != 0 {
		t.Fatal("the redirect target was contacted")
	}
}

func TestFetchTextFollowsAllowedRedirect(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>hello cv</body></html>"))
	}))
	defer dst.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL+"/cv", http.StatusFound)
	}))
	defer src.Close()
	c, _ := httpx.New(httpx.Options{Timeout: 5e9})
	got, err := FetchText(context.Background(), c, src.URL+"/")
	if err != nil || !strings.Contains(got, "hello cv") {
		t.Fatalf("got %q, %v", got, err)
	}
}
