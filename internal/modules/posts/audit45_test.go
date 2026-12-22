// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

const igPrivateJSON = `{"user":"lhassan","profile":{"userid":123,"username":"lhassan","full_name":"Layla Hassan","biography":"Hi","followers":10,"is_private":true,"profile_pic_url":"https://cdn.example/p.jpg"},"posts":[],"partial":"login_required"}`

func TestInstagramCardSurvivesWhenNoPostCouldBeRead(t *testing.T) {
	for _, in := range []string{igPrivateJSON, strings.Replace(igPrivateJSON, `"is_private":true`, `"is_private":false`, 1)} {
		r := parseInstagram([]byte(in), "lhassan", "https://www.instagram.com/lhassan/", nil, false)
		f := finding(collector{module: "postsinstagram", platform: "Instagram"}, "lhassan", r)
		if f.Status != models.StatusFound || f.Record == nil || f.Record.Name != "Layla Hassan" || f.Details["error"] != "" {
			t.Errorf("the profile card was thrown away: status=%v record=%v details=%v", f.Status, f.Record, f.Details)
		}
	}
}

func TestOutagesAreNotNoAccount(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }))
	defer srv.Close()
	ob, og, orr, om, oh := blueskyAPI, githubAPI, redditBase, mastodonBase, mastodonHosts
	defer func() { blueskyAPI, githubAPI, redditBase, mastodonBase, mastodonHosts = ob, og, orr, om, oh }()
	blueskyAPI, githubAPI, redditBase = srv.URL+"/xrpc", srv.URL, srv.URL
	mastodonBase, mastodonHosts = func(string) string { return srv.URL }, []string{"a.example", "b.example"}
	for name, f := range map[string]func(context.Context, string) result{
		"bluesky": func(ctx context.Context, h string) result {
			i, u, n := bluesky(ctx, client(t), h)
			return result{Items: i, URL: u, Note: n}
		},
		"github": func(ctx context.Context, h string) result {
			i, u, n := github(ctx, client(t), h)
			return result{Items: i, URL: u, Note: n}
		},
		"reddit": func(ctx context.Context, h string) result {
			i, u, n := reddit(ctx, client(t), h)
			return result{Items: i, URL: u, Note: n}
		},
		"mastodon": func(ctx context.Context, h string) result {
			i, u, n := mastodon(ctx, client(t), h)
			return result{Items: i, URL: u, Note: n}
		},
	} {
		res := f(context.Background(), "ann")
		fd := finding(collector{platform: name}, "ann", res)
		if fd.Status != models.StatusError || strings.Contains(res.Note, "account with this name") || res.Note == "" {
			t.Errorf("%s: a 502 must be a gap, got status=%v note=%q", name, fd.Status, res.Note)
		}
	}
}

func TestBoostsAreDatedByTheBoost(t *testing.T) {
	var it bItem
	if err := json.Unmarshal([]byte(`{"post":{"uri":"at://did:plc:x/app.bsky.feed.post/3k2","author":{"handle":"dina.example"},"record":{"text":"old","createdAt":"2023-04-01T12:00:00Z"}},"reason":{"$type":"app.bsky.feed.defs#reasonRepost","indexedAt":"2026-12-01T08:00:00Z"}}`), &it); err != nil {
		t.Fatal(err)
	}
	if p := bskyPost(it, "ann.bsky.social"); p.Kind != "boost" || !strings.HasPrefix(p.Time, "2026-12-01") {
		t.Errorf("bluesky repost dated by the original: %+v", p)
	}
	obj := apObject{ID: "https://x.example/n/1", Published: "2020-01-01T00:00:00Z", Content: "<p>hi</p>", Type: json.RawMessage(`"Note"`)}
	act := apObject{ID: "https://y.example/a/1", Published: "2026-12-01T08:00:00Z"}
	if p, ok := apPost(act, obj, "boost", "Mastodon", "ann@y.example"); !ok || !strings.HasPrefix(p.Time, "2026-12-01") {
		t.Errorf("announce dated by the note: %+v", p)
	}
}

func TestGitHubForkDateCapAndReducedPush(t *testing.T) {
	fast(t)
	var ev []string
	for i := 0; i < 100; i++ { // 100 pushes of 2 commits = 200 items that used to push the repositories out
		ev = append(ev, fmt.Sprintf(`{"id":"%d","type":"PushEvent","created_at":"2026-06-01T10:00:00Z","repo":{"name":"ann/t"},"payload":{"commits":[{"sha":"a%d","message":"m"},{"sha":"b%d","message":"m"}]}}`, i, i, i))
	}
	ev = append(ev, `{"id":"r","type":"PushEvent","created_at":"2026-06-02T10:00:00Z","repo":{"name":"ann/t"},"payload":{"ref":"refs/heads/main","head":"deadbeef"}}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/events/public") {
			fmt.Fprint(w, "["+strings.Join(ev, ",")+"]")
			return
		}
		fmt.Fprint(w, `[{"name":"forked","full_name":"ann/forked","html_url":"https://github.com/ann/forked","fork":true,"created_at":"2026-11-01T00:00:00Z","pushed_at":"2015-01-02T00:00:00Z"}]`)
	}))
	defer srv.Close()
	old := githubAPI
	githubAPI = srv.URL
	defer func() { githubAPI = old }()
	items, _, note := github(context.Background(), client(t), "ann")
	var repo *models.Post
	for i := range items {
		if items[i].Kind == "repo" {
			repo = &items[i]
		}
	}
	if repo == nil {
		t.Fatalf("the repository was lost at the cap (%d items)", len(items))
	}
	if !strings.HasPrefix(repo.Time, "2026-11-01") {
		t.Errorf("a fork must be dated by its creation, got %s", repo.Time)
	}
	if note == "" {
		t.Errorf("a capped read must say so")
	}
}

func TestReducedPushPayloadGivesAnItem(t *testing.T) {
	var e ghEvent
	if err := json.Unmarshal([]byte(`{"id":"r","type":"PushEvent","created_at":"2026-06-02T10:00:00Z","repo":{"name":"ann/t"},"payload":{"ref":"refs/heads/main","head":"deadbeef"}}`), &e); err != nil {
		t.Fatal(err)
	}
	ps := ghEventPosts(e, "ann")
	if len(ps) != 1 || !strings.Contains(ps[0].Text, "pushed to main") || !strings.HasSuffix(ps[0].URL, "/commit/deadbeef") {
		t.Errorf("%+v", ps)
	}
}
