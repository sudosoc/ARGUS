// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package ahmia

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

const homePage = `<html><body><form id="searchForm" action="/search/" method="get">
<input type="text" name="q"><input type="hidden" name="a1b2c3" value="d4e5f6"></form></body></html>`

const resultsPage = `<ol class="searchResults">
<li class="result"><h4><a href="/search/redirect?search_term=sudosoc&amp;redirect_url=http://abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion/forum">Forum &amp; board</a></h4>
<p>user <b>sudosoc</b> posted a tool</p><cite>abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion</cite>
<span class="lastSeen" data-timestamp="1765411200">1 day</span></li>
<li class="result"><h4><a href="/search/redirect?redirect_url=http://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.onion/">Unrelated market</a></h4>
<p>nothing to do with the term</p><cite>bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.onion</cite></li>
</ol>`

func TestSearchKeepsOnlyHitsThatShowTheTerm(t *testing.T) {
	var sawToken, sawQuote bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Write([]byte(homePage))
		case "/search/":
			sawToken = r.URL.Query().Get("a1b2c3") == "d4e5f6"
			sawQuote = r.URL.Query().Get("q") == `"sudosoc"`
			w.Write([]byte(resultsPage))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := Base
	Base = srv.URL
	defer func() { Base = old }()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	if err := New().Scan(context.Background(), models.Target{Username: "sudosoc"}, scanner.Deps{HTTP: c}, func(f models.Finding) { got = append(got, f) }); err != nil {
		t.Fatal(err)
	}
	if !sawToken || !sawQuote {
		t.Fatalf("the search must send the form's hidden field and the quoted term: token=%v quote=%v", sawToken, sawQuote)
	}
	if len(got) != 1 || got[0].Status != models.StatusUncertain {
		t.Fatalf("want one uncertain finding, got %+v", got)
	}
	res := got[0].Details["results"]
	if !strings.Contains(res, "abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion") || strings.Contains(res, "bbbbbbbb") {
		t.Errorf("only the hit that shows the term is kept: %s", res)
	}
	if !strings.Contains(res, "Forum & board") || !strings.Contains(res, "last seen 2025-12-11") {
		t.Errorf("title and last-seen date are read: %s", res)
	}
	if got[0].Confidence > 0.4 {
		t.Errorf("a mention in an index must stay low trust: %v", got[0].Confidence)
	}
}

func TestRefusalStopsQuietly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	old := Base
	Base = srv.URL
	defer func() { Base = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	New().Scan(context.Background(), models.Target{Username: "sudosoc", Email: "a@example.org"}, scanner.Deps{HTTP: c}, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Fatalf("one error finding, nothing else: %+v", got)
	}
}

func TestTerms(t *testing.T) {
	got := terms(models.Target{Username: "abc", Email: "me@site.org", Domain: "https://www.site.org/"})
	if strings.Join(got, ",") != "me@site.org,site.org" {
		t.Errorf("short names are skipped and the domain host is used: %v", got)
	}
	if host("https://instagram.com/someone") != "" {
		t.Error("a profile URL is not a domain to search")
	}
}
