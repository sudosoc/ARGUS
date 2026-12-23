// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

type reader = func(context.Context, *httpx.Client, string, func(models.Finding))

func runReader(t *testing.T, f reader, u string) (out []models.Finding) {
	t.Helper()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	f(context.Background(), c, u, func(x models.Finding) { out = append(out, x) })
	return
}

func TestGitHubSocialAccounts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/samlee/social_accounts":
			_, _ = w.Write([]byte(`[{"provider":"mastodon","url":"https://hachyderm.io/@samlee"},{"provider":"twitter","url":"https://twitter.com/sam_lee"},{"provider":"linkedin","url":"https://www.linkedin.com/in/samlee/"},{"provider":"bluesky","url":"https://bsky.app/profile/sam.example.org"},{"provider":"generic","url":"javascript:alert(1)"}]`))
		case "/users/limited/social_accounts":
			w.WriteHeader(403)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := ghAPI
	ghAPI = srv.URL
	defer func() { ghAPI = old }()
	got := runReader(t, githubSocial, "samlee")
	if len(got) != 1 {
		t.Fatalf("findings: %+v", got)
	}
	want := map[string]bool{"samlee@hachyderm.io": false, "sam_lee": false, "sam.example.org": false}
	for _, e := range got[0].Entities {
		if e.Basis == "" {
			t.Errorf("owner-stated entity without a basis: %+v", e)
		}
		if e.Type == models.EntUsername {
			if !e.Strong {
				t.Errorf("username should be strong with a basis: %+v", e)
			}
			want[e.Value] = true
		}
		if strings.HasPrefix(e.Value, "javascript") {
			t.Errorf("non-http link kept: %+v", e)
		}
	}
	for k, v := range want {
		if !v {
			t.Errorf("missing username entity %s: %+v", k, got[0].Entities)
		}
	}
	if len(runReader(t, githubSocial, "nobody")) != 0 {
		t.Error("404 must say nothing")
	}
	// a refusal is a gap, not "no accounts": the refusal note is filled
	note := &refusalNote{}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	githubSocial(context.WithValue(context.Background(), refusalKey{}, note), c, "limited", func(models.Finding) {})
	if f, ok := refusalFinding("github-social", "limited", note); !ok || !strings.Contains(f.Details["error"], "403") {
		t.Errorf("403 not reported as a gap: %+v", f)
	}
}

func TestRegistriesThree(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v5/accounts/account/samlee/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":5,"name":"Sam","username":"samlee","url":"https://addons.example/user/5/","homepage":"https://github.com/samlee","location":"Cairo","num_addons_listed":3,"created":"2015-01-02T00:00:00Z"}`))
	})
	mux.HandleFunc("/api/v5/accounts/account/stranger/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":6,"name":"Str","username":"stranger","homepage":"https://example.net","num_addons_listed":1}`))
	})
	mux.HandleFunc("/api/samlee", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"samlee","verified":true,"extensions":{"tool":"http://` + r.Host + `/api/samlee/tool"}}`))
	})
	mux.HandleFunc("/api/samlee/tool", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"repository":"https://github.com/samlee/tool.git","homepage":"https://samlee.dev"}`))
	})
	mux.HandleFunc("/api/ghost", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":"Namespace not found: ghost"}`))
	})
	mux.HandleFunc("/plugins/info/1.2/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"info":{"results":2},"plugins":[
		 {"name":"Sam Cache","slug":"sam-cache","author":"<a href=\"https://profiles.wordpress.org/samlee/\">Sam</a>","author_profile":"https://profiles.wordpress.org/samlee/","homepage":"https://github.com/samlee/sam-cache","active_installs":1000,"added":"2014-03-01"},
		 {"name":"Other","slug":"other","author":"<a href=\"https://profiles.wordpress.org/samlee2/\">Else</a>","author_profile":"https://profiles.wordpress.org/samlee2/","active_installs":50000}]}`))
	})
	mux.HandleFunc("/rpc/v5/search/samlee", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("by") != "maintainer" {
			t.Error("AUR search must be by maintainer")
		}
		_, _ = w.Write([]byte(`{"resultcount":2,"type":"search","results":[{"Name":"samtool","Maintainer":"samlee","URL":"https://github.com/samlee/samtool","FirstSubmitted":1400000000,"NumVotes":4},{"Name":"x","Maintainer":"samlee-other","URL":"https://example.org","NumVotes":99}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	a, b, c2, d, e := amoBase, openVSXBase, wpOrgBase, aurBase, wpProfile
	defer func() { amoBase, openVSXBase, wpOrgBase, aurBase, wpProfile = a, b, c2, d, e }()
	amoBase, openVSXBase, wpOrgBase, aurBase = srv.URL, srv.URL, srv.URL, srv.URL

	if f := runReader(t, mozillaAddons, "samlee"); len(f) != 1 || f[0].Confidence < 0.7 || f[0].Details["linked back"] == "" || f[0].Details["location"] != "Cairo" {
		t.Errorf("amo linked: %+v", f)
	}
	f := runReader(t, mozillaAddons, "stranger")
	if len(f) != 1 || f[0].Confidence > 0.4 || f[0].Details["linked back"] != "" || len(f[0].Entities) != 0 {
		t.Errorf("an unlinked add-on author must be existence-only and offer no lead: %+v", f)
	}
	if f := runReader(t, openVSX, "samlee"); len(f) != 1 || f[0].Details["linked back"] == "" || f[0].Details["extensions"] != "1" || f[0].Details["namespace verified"] == "" {
		t.Errorf("open vsx: %+v", f)
	}
	if f := runReader(t, openVSX, "ghost"); len(f) != 0 {
		t.Errorf("open vsx missing namespace reported: %+v", f)
	}
	if f := runReader(t, wordpressOrg, "samlee"); len(f) != 1 || f[0].Details["plugins"] != "1" || f[0].Details["linked back"] == "" || f[0].Details["active installs (sum, rounded by WordPress.org)"] != "1000" {
		t.Errorf("wordpress (another author's plugin must not count): %+v", f)
	}
	if f := runReader(t, archAUR, "samlee"); len(f) != 1 || f[0].Details["packages maintained"] != "1" || f[0].Details["votes"] != "4" || f[0].Details["linked back"] == "" {
		t.Errorf("aur (substring maintainer must not count): %+v", f)
	}
}

// A listing that links back to the typed handle is scored up by attribute; one that does not stays "unverified".
func TestLinkedBackScoresAttribution(t *testing.T) {
	linked := models.Finding{Source: "Mozilla add-ons author", Category: "profile", Status: models.StatusFound, Confidence: 0.75,
		Details: map[string]string{"linked back": "github.com/samlee"}, Entities: []models.Entity{{Type: models.EntDomain, Value: "samlee.dev", Strong: true}}}
	plain := models.Finding{Source: "Open VSX publisher", Category: "profile", Status: models.StatusFound, Confidence: 0.35,
		Details: map[string]string{}, Entities: []models.Entity{{Type: models.EntDomain, Value: "other.dev", Strong: true}}}
	out := attribute("samlee", []models.Finding{linked, plain}, models.Target{Username: "samlee"})
	if !strings.HasPrefix(out[0].Details["attribution"], "corroborated") || !out[0].Entities[0].Strong {
		t.Errorf("linked listing: %+v", out[0])
	}
	if !strings.HasPrefix(out[1].Details["attribution"], "unverified") || out[1].Entities[0].Strong {
		t.Errorf("unlinked listing must stay unverified: %+v", out[1])
	}
	for in, want := range map[string]string{"https://github.com/samlee": "y", "https://github.com/samlee/x.git": "y", "https://github.com/samleeb/x": "", "see github.com/samlee, thanks": "y"} {
		if (linkedBack("samlee", in) != "") != (want != "") {
			t.Errorf("linkedBack(%q)", in)
		}
	}
}

func TestWikimediaCentralAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("guiuser") {
		case "samlee":
			_, _ = w.Write([]byte(`{"query":{"globaluserinfo":{"home":"enwiki","id":77,"name":"Samlee","registration":"2013-02-03T00:00:00Z","editcount":1292,"groups":["global-rollbacker"],
			"merged":[{"wiki":"enwiki","url":"https://en.wikipedia.org","timestamp":"2013-02-03T00:00:00Z","editcount":1204},
			 {"wiki":"arwiki","url":"https://ar.wikipedia.org","timestamp":"2015-01-01T00:00:00Z","editcount":12},
			 {"wiki":"commonswiki","url":"https://commons.wikimedia.org","timestamp":"2014-01-01T00:00:00Z","editcount":76},
			 {"wiki":"evilwiki","url":"https://evil.example","timestamp":"2014-01-01T00:00:00Z","editcount":5},
			 {"wiki":"dewiki","url":"https://de.wikipedia.org","timestamp":"2016-01-01T00:00:00Z","editcount":0}]}}}`))
		case "ghost":
			_, _ = w.Write([]byte(`{"query":{"globaluserinfo":{"name":"Ghost","missing":""}}}`))
		case "hidden":
			_, _ = w.Write([]byte(`{"query":{"globaluserinfo":{"id":9,"name":"Hidden","hidden":"","merged":[]}}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := wikimediaMeta
	wikimediaMeta = srv.URL
	defer func() { wikimediaMeta = old }()
	got := runReader(t, wikimediaAccounts, "samlee")
	if len(got) < 2 {
		t.Fatalf("findings: %+v", got)
	}
	s := got[0]
	if s.Details["edits (all wikis)"] != "1292" || s.Details["wikis with this account"] != "3" || s.Details["home wiki"] != "enwiki" || !strings.HasPrefix(s.Details["wikis"], "enwiki (1204 edits)") {
		t.Errorf("summary: %+v", s.Details)
	}
	if strings.Contains(s.Details["wikis"], "evil") || strings.Contains(s.Details["wikis"], "dewiki") {
		t.Errorf("foreign host or zero-edit wiki listed: %v", s.Details["wikis"])
	}
	if s.Confidence > 0.7 || s.Details["note"] == "" {
		t.Errorf("a name match must stay existence-level: %+v", s)
	}
	for _, n := range []string{"ghost", "hidden", "nobody"} {
		if f := runReader(t, wikimediaAccounts, n); len(f) != 0 {
			t.Errorf("%s: %+v", n, f)
		}
	}
}

func TestMastodonVerifiedLinkAndMoved(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"display_name":"Sam","url":"https://mastodon.social/@samlee","note":"<p>hi</p>","followers_count":3,"statuses_count":4,
		"fields":[{"name":"Web","value":"<a href=\"https://samlee.dev\">samlee.dev</a>","verified_at":"2024-05-01T10:00:00.000+00:00"},{"name":"Blog","value":"https://notverified.example","verified_at":null}],
		"moved":{"acct":"samlee@hachyderm.io","url":"https://hachyderm.io/@samlee"}}`))
	}))
	defer srv.Close()
	old := mastodonLookup
	mastodonLookup = srv.URL + "/?acct="
	defer func() { mastodonLookup = old }()
	got := runReader(t, mastodon, "samlee")
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	var withBasis, without int
	for _, e := range got[0].Entities {
		if e.Type == models.EntDomain && e.Basis != "" && e.Value == "samlee.dev" {
			withBasis++
		}
		if e.Type == models.EntDomain && e.Value == "notverified.example" && e.Basis == "" {
			without++
		}
	}
	if withBasis != 1 || without != 1 {
		t.Errorf("only the server-verified link carries a basis: %+v", got[0].Entities)
	}
	if got[0].Details["moved to"] != "samlee@hachyderm.io" || got[0].Details["verified link: Web"] == "" {
		t.Errorf("details: %+v", got[0].Details)
	}
}

func TestOpenStreetMapContributor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/0.6/changesets.json":
			if r.URL.Query().Get("display_name") != "mapperjoe" {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write([]byte(`{"changesets":[
			{"created_at":"2024-05-01T10:00:00Z","uid":55,"user":"MapperJoe","changes_count":12,"min_lat":30.01,"max_lat":30.03,"min_lon":31.20,"max_lon":31.22,"tags":{"created_by":"JOSM/1.5 (19001 en)"}},
			{"created_at":"2023-01-01T10:00:00Z","uid":55,"user":"MapperJoe","changes_count":3,"min_lat":30.05,"max_lat":30.07,"min_lon":31.24,"max_lon":31.26,"tags":{"created_by":"JOSM/1.5 (19001 en)"}},
			{"created_at":"2022-01-01T10:00:00Z","uid":55,"user":"MapperJoe","changes_count":1,"min_lat":48.8,"max_lat":48.9,"min_lon":2.3,"max_lon":2.4,"tags":{"created_by":"iD 2.27.3"}},
			{"created_at":"2022-01-02T10:00:00Z","uid":99,"user":"SomeoneElse","changes_count":1,"min_lat":0,"max_lat":0,"min_lon":0,"max_lon":0}]}`))
		case "/api/0.6/user/55.json":
			_, _ = w.Write([]byte(`{"user":{"id":55,"display_name":"MapperJoe","account_created":"2018-02-03T00:00:00Z","description":"I map <b>Cairo</b>","changesets":{"count":412}}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := osmBase
	osmBase = srv.URL
	defer func() { osmBase = old }()
	got := runReader(t, osmContributor, "mapperjoe")
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got[0].Details
	if d["recent changesets read"] != "3" || d["editors"] != "JOSM, iD" || d["changesets (all time)"] != "412" || d["account created"] == "" {
		t.Errorf("details: %+v", d)
	}
	if !strings.HasPrefix(d["edit area"], "30.0, 31.2") || !strings.Contains(d["edit area"], "2 of 3") {
		t.Errorf("edit area must be the busiest cell, rounded: %q", d["edit area"])
	}
	if len(got[0].Entities) != 0 {
		t.Errorf("the edit area must never become a location entity: %+v", got[0].Entities)
	}
	if len(runReader(t, osmContributor, "nobody")) != 0 {
		t.Error("404 reported")
	}
}
