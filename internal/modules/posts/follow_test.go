// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestFollowTargetReadsTheAccountFromItsAddress(t *testing.T) {
	cases := []struct{ plat, handle, url, mod, arg string }{
		{"GitHub", "", "https://github.com/sudosoc", "postsgithub", "sudosoc"},
		{"GitHub", "", "https://github.com/orgs/acme", "", ""},
		{"Instagram", "", "https://www.instagram.com/sudosoc/", "postsinstagram", "sudosoc"},
		{"Instagram", "", "https://www.instagram.com/p/Cxyz/", "", ""},
		{"Reddit", "", "https://www.reddit.com/user/ann_b/", "postsreddit", "ann_b"},
		{"Telegram", "", "https://t.me/s/annchannel", "poststelegram", "annchannel"},
		{"Telegram", "", "https://t.me/joinchat/abc", "", ""},
		{"Bluesky", "", "https://bsky.app/profile/ann.bsky.social", "postsbluesky", "ann.bsky.social"},
		{"Hacker News", "", "https://news.ycombinator.com/user?id=annb", "postshackernews", "annb"},
		{"Stack Overflow", "", "https://stackoverflow.com/users/12345/ann", "poststackoverflow", "12345"},
		{"YouTube", "", "https://www.youtube.com/channel/UC" + strings.Repeat("a", 22), "postsyoutube", "UC" + strings.Repeat("a", 22)},
		{"YouTube", "", "https://www.youtube.com/@ann", "", ""},
		{"Medium", "", "https://medium.com/@ann", "postsmedium", "ann"},
		{"Medium", "", "https://ann.medium.com", "postsmedium", "ann"},
		{"DEV", "", "https://dev.to/ann", "postsdevto", "ann"},
		{"Tumblr", "", "https://ann.tumblr.com", "poststumblr", "ann"},
		{"Substack", "", "https://ann.substack.com/", "postssubstack", "ann"},
		{"WordPress", "", "https://ann.wordpress.com", "postswordpress", "ann"},
		{"Blogger", "", "https://ann.blogspot.com", "postsblogger", "ann"},
		{"GitLab", "", "https://gitlab.com/ann", "postsgitlab", "ann"},
		{"Codeberg", "", "https://codeberg.org/ann", "postscodeberg", "ann"},
		{"Pinterest", "", "https://www.pinterest.com/ann/", "postspinterest", "ann"},
		{"Vimeo", "", "https://vimeo.com/ann", "postsvimeo", "ann"},
		{"Vimeo", "", "https://vimeo.com/123456", "", ""},
		{"Letterboxd", "", "https://letterboxd.com/ann/", "postsletterboxd", "ann"},
		{"Wikipedia", "", "https://de.wikipedia.org/wiki/User:Ann_B", "postswikipedia", "Ann B@de.wikipedia.org"},
		{"Mastodon", "", "https://infosec.exchange/@ann", "postsmastodon", "ann@infosec.exchange"},
		{"Pixelfed", "", "https://pixelfed.social/@ann", "postsmastodon", "ann@pixelfed.social"},
		{"Lemmy", "", "https://lemmy.world/u/ann", "postslemmy", "ann@lemmy.world"},
		{"Twitter", "ann", "https://x.com/ann", "", ""},
		{"Personal site", "", "https://ann.example/@ann", "", ""}, // a path like a fediverse one on a host that is not known to run it
		{"GitHub", "", "javascript:alert(1)", "", ""},
	}
	for _, c := range cases {
		mod, arg := followTarget(c.plat, c.handle, c.url)
		if mod != c.mod || arg != c.arg {
			t.Errorf("%s %s: got %q %q, want %q %q", c.plat, c.url, mod, arg, c.mod, c.arg)
		}
	}
}

func TestOnlyTheBestMatchesAccountsAreFollowed(t *testing.T) {
	rep := &models.Report{
		Identities: []models.Identity{
			{ID: 1, Label: "Ann B", Primary: true, Score: 0.9, Accounts: []models.AccountSummary{
				{Platform: "GitHub", Handle: "annb", URL: "https://github.com/annb"},
				{Platform: "Instagram", Handle: "annb", URL: "https://www.instagram.com/annb/"},
				{Platform: "Twitter", Handle: "annb", URL: "https://x.com/annb"},
				{Platform: "TikTok", Handle: "annb", URL: "https://www.tiktok.com/@annb"},
				{Platform: "GitHub", Handle: "annb", URL: "https://github.com/AnnB"}, // the same account twice
			}},
			{ID: 2, Label: "annb", Weak: true, Score: 0.95, Accounts: []models.AccountSummary{{Platform: "Reddit", URL: "https://www.reddit.com/user/annb"}}},
			{ID: 3, Label: "Other Ann", Score: 0.3, Accounts: []models.AccountSummary{{Platform: "DEV", URL: "https://dev.to/otherann"}}},
			{ID: 4, Label: "Ann (work)", Score: 0.7, Records: []models.RecordRef{{Platform: "GitLab", URL: "https://gitlab.com/annb-work"}}},
		},
		Findings: []models.Finding{ // Instagram was already ticked and copied
			{Module: "postsinstagram", Category: "posts", Status: models.StatusFound, PostSource: &models.PostSource{Platform: "Instagram", Handle: "annb"}},
		},
	}
	list, gaps := followable(rep)
	var got []string
	for _, f := range list {
		got = append(got, f.module+":"+f.arg)
	}
	if strings.Join(got, ",") != "postsgithub:annb,postsgitlab:annb-work" {
		t.Fatalf("followed %v: only the primary person and a good match, never a weak one or a poor one, each account once", got)
	}
	if len(gaps) != 2 || gaps[0].plat != "X (Twitter)" || gaps[1].plat != "TikTok" {
		t.Fatalf("gaps %+v", gaps)
	}

	many := &models.Report{Identities: []models.Identity{{Primary: true, Score: 1}}}
	for i := 0; i < 40; i++ {
		many.Identities[0].Accounts = append(many.Identities[0].Accounts, models.AccountSummary{Platform: "GitHub", URL: fmt.Sprintf("https://github.com/a%d", i)})
	}
	if l, _ := followable(many); len(l) != MaxFollowedAccounts {
		t.Fatalf("followed %d accounts, the limit is %d", len(l), MaxFollowedAccounts)
	}
}

func TestFollowingCopiesTheFoundAccountsPostsAsLateFindings(t *testing.T) {
	fast(t)
	var mu sync.Mutex
	asked := map[string]int{}
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>1</id><title>Pushed to main</title><published>2026-12-01T10:00:00Z</published><link href="https://gitlab.com/annb/x/-/commit/1"/><content>Same words on two places, shared link https://ann.example/post</content></entry></feed>`)
	})
	old := feedBase
	feedBase = func(u string) string {
		return srv.URL + "/" + strings.SplitN(strings.TrimPrefix(u, "https://"), "/", 2)[0]
	}
	t.Cleanup(func() { feedBase = old })

	rep := &models.Report{
		Modules:    []models.ModuleRun{{Name: "social"}},
		Identities: []models.Identity{{ID: 1, Label: "Ann B", Primary: true, Score: 0.9, Accounts: []models.AccountSummary{{Platform: "GitLab", URL: "https://gitlab.com/annb"}, {Platform: "X", URL: "https://x.com/annb"}}}},
	}
	var out []models.Finding
	en := FollowEnricher(true)
	if !en.Late || en.Module != FollowModule {
		t.Fatalf("following must run after the people are resolved: %+v", en)
	}
	en.Run(context.Background(), client(t), rep, func(f models.Finding) { out = append(out, f) })
	if len(out) != 2 {
		t.Fatalf("want the GitLab posts and the X gap, got %d: %+v", len(out), out)
	}
	gl := out[0]
	if gl.PostSource == nil || gl.PostSource.Platform != "GitLab" || len(gl.Posts) != 1 || gl.Status != models.StatusFound {
		t.Fatalf("%+v", gl)
	}
	if gl.Record != nil || gl.Details["followed from"] != "https://gitlab.com/annb" || gl.Details["person"] != "Ann B" {
		t.Fatalf("a late finding names where it was followed from and carries no profile record: %+v", gl.Details)
	}
	if gap := out[1]; gap.Status != models.StatusUncertain || gap.Details["gap"] == "" || gap.PostSource == nil || !strings.Contains(gap.PostSource.Note, "sign in") {
		t.Fatalf("an account on a sign-in-only place is a visible gap: %+v", gap)
	}
	if asked["/gitlab.com"] != 1 {
		t.Fatalf("asked %v", asked)
	}

	var none []models.Finding
	FollowEnricher(false).Run(context.Background(), client(t), rep, func(f models.Finding) { none = append(none, f) })
	if len(none) != 0 {
		t.Fatal("switched off, nothing is followed")
	}
}
