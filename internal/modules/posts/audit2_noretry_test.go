// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// "The first refusal stops that place": the client's own repeat of a 429 must not happen for posts.
func TestRefusalIsNotRepeated(t *testing.T) {
	fast(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(429)
	}))
	defer srv.Close()
	ob, om, oh := blueskyAPI, mastodonBase, mastodonHosts
	defer func() { blueskyAPI, mastodonBase, mastodonHosts = ob, om, oh }()
	mastodonBase, mastodonHosts = func(string) string { return srv.URL }, []string{"a.example"}
	c, _ := httpx.New(httpx.Options{Retries: 3})
	_, _, note := mastodon(context.Background(), c, "ann")
	if n.Load() != 1 {
		t.Errorf("%d requests after a 429, want 1", n.Load())
	}
	if !strings.Contains(note, "429") {
		t.Errorf("the refusal must be named: %q", note)
	}
}

func TestBlueskyOneBadCreatedAtKeepsThePage(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/app.bsky.actor.getProfile":
			_, _ = w.Write([]byte(`{"did":"did:plc:abc","handle":"ann.bsky.social"}`))
		default:
			_, _ = w.Write([]byte(`{"feed":[{"post":{"uri":"at://x/app.bsky.feed.post/1","author":{"handle":"ann.bsky.social"},"record":{"text":"no zone","createdAt":"2026-05-01T12:00:00.123"}}},{"post":{"uri":"at://x/app.bsky.feed.post/2","author":{"handle":"ann.bsky.social"},"record":{"text":"ok","createdAt":"2026-05-02T12:00:00Z"}}}]}`))
		}
	}))
	defer srv.Close()
	old := blueskyAPI
	blueskyAPI = srv.URL + "/xrpc"
	defer func() { blueskyAPI = old }()
	items, _, note := bluesky(context.Background(), client(t), "ann")
	if len(items) != 2 || items[0].Time == "" || note != "" {
		t.Fatalf("items=%+v note=%q", items, note)
	}
}

func TestWikipediaRateLimitBodyIsARefusal(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":"ratelimited","info":"slow down"}}`))
	}))
	defer srv.Close()
	old := wikiBase
	wikiBase = func(string) string { return srv.URL }
	defer func() { wikiBase = old }()
	r := wikipedia(context.Background(), client(t), "Ann")
	if !strings.Contains(r.Note, "ratelimited") || strings.Contains(r.Note, "no account") {
		t.Errorf("%q", r.Note)
	}
}

func TestAbsentChannelIsNotFoundNotError(t *testing.T) {
	fd := finding(collector{platform: "YouTube"}, "UCx", result{Note: "no YouTube channel with this name"})
	if fd.Status != models.StatusNotFound || fd.Details["error"] != "" {
		t.Errorf("%v %v", fd.Status, fd.Details)
	}
}

func TestOutboxPageRefusalMarksSigned(t *testing.T) {
	res := apResult{}
	apStopped(&res, 401)
	if res.signed != 401 {
		t.Error("signed")
	}
	res = apResult{}
	apStopped(&res, 502)
	if res.note == "" {
		t.Error("a 502 on a later page must leave a note")
	}
	res = apResult{}
	apStopped(&res, 0)
	if res.note != "" || res.signed != 0 {
		t.Error("the end of the collection is not a failure")
	}
}
