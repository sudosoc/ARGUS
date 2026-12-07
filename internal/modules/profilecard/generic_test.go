// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../pagecheck/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const twitchPage = `<html><head><title>sudosoc - Twitch</title><meta property="og:title" content="sudosoc - Twitch">
<meta property="og:description" content="sudosoc is a streamer on Twitch. Welcome to my channel!">
<meta property="og:image" content="https://static-cdn.jtvnw.net/ttv-static/metadata/twitch_logo3.jpg"></head><body>sudosoc</body></html>`

// P1: a sign-up page, a landing page and the platform's own logo must never become a name, a picture or an account.
func TestGenericPagesProduceNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/bandcamp/"):
			w.Write(fixture(t, "bandcamp_signup.html"))
		case strings.HasPrefix(r.URL.Path, "/taplink/"):
			w.Write(fixture(t, "taplink_landing.html"))
		case strings.HasPrefix(r.URL.Path, "/twitch/"):
			w.Write([]byte(twitchPage))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := fetch.Rewrite
	fetch.Rewrite = func(u string) string {
		rest := strings.TrimPrefix(u, "https://")
		host, path, _ := strings.Cut(rest, "/")
		host = strings.TrimPrefix(host, "www.")
		return srv.URL + "/" + strings.SplitN(host, ".", 2)[0] + "/" + path
	}
	defer func() { fetch.Rewrite = old }()
	c, _ := httpx.New(httpx.Options{})
	wp := pool.New(4, 16)
	defer wp.Close()
	var mu sync.Mutex
	got := map[string]models.Finding{}
	if err := New().Scan(context.Background(), models.Target{Username: "sudosoc"}, scanner.Deps{HTTP: c, Pool: wp}, func(f models.Finding) {
		mu.Lock()
		got[f.Source] = f
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Bandcamp profile card", "Taplink profile card"} {
		f := got[s]
		if f.Status != models.StatusNotFound || f.Record != nil || len(f.Entities) != 0 {
			t.Errorf("%s: a generic page must give no record and no entity: %+v", s, f)
		}
	}
	f := got["Twitch profile card"]
	if f.Record == nil {
		t.Fatalf("a real channel page is still read: %+v", f)
	}
	if f.Record.Photo != "" {
		t.Errorf("the Twitch logo is not the subject's picture: %q", f.Record.Photo)
	}
	for _, e := range f.Entities {
		if e.Type == models.EntImage {
			t.Errorf("the logo reached the picture stage: %v", e)
		}
	}
}

// the enricher (pages found by the username scan) also rejects them
func TestEnrichRejectsGenericPages(t *testing.T) {
	for _, file := range []string{"replit_signup.html", "taplink_landing.html", "login_page.html", "soft404.html", "parked.html"} {
		doc := string(fixture(t, file))
		cd := tidy(parseOG(doc, "sudosoc"), spec{name: "Example"})
		if looksLikeProfile(cd, doc, "sudosoc", "Example") {
			t.Errorf("%s was taken for a profile", file)
		}
	}
	doc := string(fixture(t, "profile_ok.html"))
	if !looksLikeProfile(tidy(parseOG(doc, "lhassan"), spec{name: "Example"}), doc, "lhassan", "Example") {
		t.Error("a real profile must still pass")
	}
}

// A PayPal.Me page names its owner in the title ("Pay <Name> using PayPal.Me"): that name is self-reported, and the card keeps it.
func TestPayPalMeTitleIsASelfReportedName(t *testing.T) {
	doc := string(fixture(t, "paypalme_sudosoc.html"))
	sp := spec{name: "PayPal.Me"}
	cd := tidy(parseOG(doc, "sudosoc"), sp)
	if cd.Name != "Seif Alsayed" {
		t.Fatalf("name %q", cd.Name)
	}
	if !looksLikeProfile(cd, doc, "sudosoc", "PayPal.Me") {
		t.Fatal("the page was not taken for a profile")
	}
	f := build(models.Finding{Source: "PayPal.Me profile card", URL: "https://www.paypal.me/sudosoc", Details: map[string]string{}}, sp, "sudosoc", cd)
	if f.Record == nil || f.Record.Name != "Seif Alsayed" || f.Record.NameKind != "title" || !f.Record.Self {
		t.Errorf("record %+v", f.Record)
	}
	if !strings.Contains(f.Details["name source"], "self-reported") {
		t.Errorf("details %v", f.Details)
	}
	// a title that only names the site is still no name
	if pagecheck.NameFor("Pay using PayPal.Me", "PayPal.Me", "sudosoc") != "" || pagecheck.NameFor("Pay sudosoc using PayPal.Me", "PayPal.Me", "sudosoc") != "" {
		t.Error("a handle or an empty template became a name")
	}
}
