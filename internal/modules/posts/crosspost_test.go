// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func postsOf(platform, handle string, ps ...models.Post) models.Finding {
	for i := range ps {
		ps[i].Platform, ps[i].Handle = platform, handle
		if ps[i].Kind == "" {
			ps[i].Kind = "post"
		}
	}
	return models.Finding{Module: "posts" + strings.ToLower(platform), Status: models.StatusFound, Posts: ps,
		PostSource: &models.PostSource{Platform: platform, Handle: handle, Count: len(ps)}}
}

const longText = "Spent the weekend rebuilding my home lab with three tiny machines and a very loud switch"

func TestCrossPostsLinkAccountsThatPublishedTheSameTextOrLink(t *testing.T) {
	fs := []models.Finding{
		postsOf("Mastodon", "layla@fosstodon.org",
			models.Post{URL: "https://fosstodon.org/@layla/1", Time: "2026-11-02T10:00:00Z", Text: longText + " #homelab https://blog.example/lab"},
			models.Post{URL: "https://fosstodon.org/@layla/2", Time: "2026-11-05T08:00:00Z", Text: "New write-up: https://blog.example/notes/forensics?utm_source=mastodon"},
			models.Post{URL: "https://fosstodon.org/@layla/3", Time: "2026-11-06T08:00:00Z", Text: "a boosted text that is long enough to be compared to other posts here", Kind: "boost", Author: "someone"},
		),
		postsOf("Bluesky", "layla.bsky.social",
			models.Post{URL: "https://bsky.app/profile/layla.bsky.social/post/a", Time: "2026-11-02T10:20:00Z", Text: "spent the weekend REBUILDING my home lab with three tiny machines and a very loud switch!! @friend.bsky.social"},
			models.Post{URL: "https://bsky.app/profile/layla.bsky.social/post/b", Time: "2026-11-06T07:00:00Z", Text: "Notes from this week https://blog.example/notes/forensics"},
			models.Post{URL: "https://bsky.app/profile/layla.bsky.social/post/c", Time: "2026-11-06T09:00:00Z", Text: "a boosted text that is long enough to be compared to other posts here"},
		),
		postsOf("Bluesky", "other.bsky.social", // the same platform: never compared with the account above
			models.Post{URL: "https://bsky.app/profile/other.bsky.social/post/z", Time: "2026-11-02T10:05:00Z", Text: longText},
		),
		postsOf("Reddit", "layla_h", // the same words, but a year later: outside the window
			models.Post{URL: "https://reddit.com/r/homelab/1", Time: "2025-11-02T10:00:00Z", Text: longText, Kind: "comment"},
		),
		postsOf("GitHub", "layla-h", // short texts and bare sites say nothing
			models.Post{URL: "https://github.com/layla-h/x", Time: "2026-11-02T10:00:00Z", Text: "fix typo https://blog.example/"},
		),
	}
	got := CrossPosts(fs)
	var pair *models.Finding
	for i := range got {
		f := &got[i]
		if f.Category != models.CrossPostCategory || !strings.Contains(f.Details["note"], "never proof") {
			t.Fatalf("every cross-posting finding says it is a supporting signal: %+v", f)
		}
		a, b := f.Details["account a"], f.Details["account b"]
		if strings.HasPrefix(a, "bluesky:") && strings.HasPrefix(b, "bluesky:") {
			t.Fatalf("accounts on the same platform must not be paired: %v", f.Details)
		}
		if strings.Contains(a+b, "reddit:") || strings.Contains(a+b, "github:") {
			t.Fatalf("posts a year apart, short texts and bare sites must not pair: %v", f.Details)
		}
		if a == "bluesky:layla.bsky.social" && b == "mastodon:layla@fosstodon.org" {
			pair = f
		}
	}
	if pair == nil {
		t.Fatalf("the two accounts that posted the same text should be paired: %+v", got)
	}
	d := pair.Details
	if d["same text"] != "1" || d["same link"] != "1" || d["match"] != "text" {
		t.Fatalf("one text (the boost does not count) and one link (tracking tags dropped): %v", d)
	}
	ex := d["example 1"]
	if !strings.HasPrefix(ex, "the same text") || !strings.Contains(ex, "https://fosstodon.org/@layla/1") || !strings.Contains(ex, "2026-11-02T10:20:00Z") {
		t.Fatalf("an example names both posts and their times: %q", ex)
	}
	if !strings.Contains(d["example 2"], "blog.example/notes/forensics") {
		t.Fatalf("the shared link is named: %v", d)
	}
	if pair.Record != nil || pair.PostSource != nil || len(pair.Entities) != 0 {
		t.Fatal("a cross-posting finding is evidence about two accounts, not an account or a lead of its own")
	}
}

func TestNormaliseTextAndLink(t *testing.T) {
	a := normaliseText("Hello   WORLD, this is the same post #tag https://x.example/a @someone@mastodon.social written twice")
	b := normaliseText("hello world this is the same post written twice")
	if a == "" || a != b {
		t.Fatalf("%q vs %q", a, b)
	}
	if normaliseText("too short #a #b https://x.example/abc") != "" {
		t.Fatal("a short text is not compared")
	}
	for _, c := range []struct{ in, self, want string }{
		{"https://www.Blog.example/post/1/?utm_source=x&id=7", "", "blog.example/post/1?id=7"},
		{"https://blog.example/", "", ""},
		{"https://fosstodon.org/@someone", "fosstodon.org", ""},
		{"mailto:a@b.example", "", ""},
	} {
		if got := normaliseLink(c.in, c.self); got != c.want {
			t.Errorf("normaliseLink(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
