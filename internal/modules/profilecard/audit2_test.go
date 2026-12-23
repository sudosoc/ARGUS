// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestLinksBackNeedsTheSameAccount(t *testing.T) {
	sp := specs[0]
	cases := []struct {
		links   []string
		profile string
		want    bool
	}{
		{[]string{"https://github.com/lhassan"}, "https://t.me/lhassan", false},
		{[]string{"https://github.com/lhassan"}, "https://lhassan.tumblr.com/", false},
		{[]string{"https://lhassan.tumblr.com/post/1"}, "https://lhassan.tumblr.com/", true},
		{[]string{"https://forum.example/member.php?u=999"}, "https://forum.example/member.php?u=1", false},
		{[]string{"https://forum.example/member.php?u=1"}, "https://forum.example/member.php?u=1", true},
		{[]string{"https://twitter.com/lhassan"}, "https://x.com/lhassan", true},
		{[]string{"https://t.me/lhassan"}, "https://t.me/lhassan", true},
	}
	for _, c := range cases {
		if got := linksBack(c.links, sp, "lhassan", c.profile); got != c.want {
			t.Errorf("%v -> %s: got %v want %v", c.links, c.profile, got, c.want)
		}
	}
}

func readPage(t *testing.T, sp spec, body string) models.Finding {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := fetch.Rewrite
	fetch.Rewrite = func(string) string { return srv.URL }
	defer func() { fetch.Rewrite = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	return read(context.Background(), c, sp, "lhassan")
}

func specNamed(t *testing.T, n string) spec {
	for _, sp := range specs {
		if sp.name == n {
			return sp
		}
	}
	t.Fatalf("no spec %s", n)
	return spec{}
}

func TestWallsAreGapsNotProfilesOrMissingAccounts(t *testing.T) {
	cases := []struct{ site, page string }{
		{"Instagram", `<title>Instagram</title><meta property="og:description" content="Create an account or log in to Instagram - Share what you're into with the people who get you.">`},
		{"Facebook", `<title>Facebook</title><meta property="og:description" content="Log into Facebook to start sharing and connecting with your friends, family, and people you know.">`},
		{"Facebook", `<title>Log into Facebook</title><meta name="description" content="Log into Facebook to start sharing and connecting with your friends.">`},
		{"TikTok", `<title>TikTok - Make Your Day</title><meta name="description" content="TikTok - trends start here.">`},
		{"Threads", `<title>Threads</title>`},
	}
	for _, c := range cases {
		f := readPage(t, specNamed(t, c.site), c.page)
		if f.Status != models.StatusError || f.Details["access"] != fetch.SignIn || f.Record != nil {
			t.Errorf("%s %q: status %v access %q record %v", c.site, c.page[:30], f.Status, f.Details["access"], f.Record != nil)
		}
	}
}

func TestBioWordsDoNotMakeARealProfileMissing(t *testing.T) {
	for _, bio := range []string{"Singer. New album coming soon", "I help you grow your business"} {
		page := `<meta property="og:title" content="Layla Hassan (@lhassan) • Instagram photos and videos" /><meta property="og:description" content="1,234 Followers, 321 Following, 87 Posts - Layla Hassan (@lhassan) on Instagram: &quot;` + bio + `&quot;" />`
		f := readPage(t, specNamed(t, "Instagram"), page)
		if f.Status != models.StatusFound || !strings.Contains(f.Details["bio"], strings.Fields(bio)[0]) {
			t.Errorf("%q: %v %v", bio, f.Status, f.Details)
		}
	}
}

func TestInstagramExternalLinkBelongsToTheAccount(t *testing.T) {
	a := `[{"username":"other","external_url":"https://other.example/"},{"username":"lhassan","external_url":""}]`
	b := `[{"external_url":"","username":"lhassan"},{"external_url":"https://next.example/","username":"next"}]`
	for _, d := range []string{a, b} {
		if got := igExternal(d, "lhassan"); len(got) != 0 {
			t.Errorf("%s -> %v", d, got)
		}
	}
	if got := igExternal(`[{"username":"lhassan","external_url":"https://mine.example/"}]`, "lhassan"); len(got) != 1 {
		t.Errorf("own link lost: %v", got)
	}
}

func TestBoilerplateBioIsDropped(t *testing.T) {
	sp := specNamed(t, "Facebook")
	for _, b := range []string{"Layla Hassan is on Facebook. Join Facebook to connect with Layla", "See what Layla Hassan (lhassan) has discovered on Pinterest, the world's biggest collection of ideas."} {
		if got := tidy(card{Name: "Layla Hassan", Bio: b}, sp).Bio; got != "" {
			t.Errorf("kept %q", got)
		}
	}
	if got := tidy(card{Bio: "I am on Facebook too, DM me"}, sp).Bio; got == "" {
		t.Error("a real bio was dropped")
	}
}

func TestPlatformAndShortenerPagesAreNotOwnSites(t *testing.T) {
	for _, h := range []string{"beacons.ai", "bit.ly", "bio.link", "ko-fi.com"} {
		if !hostedPage(h) {
			t.Errorf("%s", h)
		}
	}
	if hostedPage("layla.example") {
		t.Error("own site")
	}
}
