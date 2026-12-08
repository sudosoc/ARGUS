// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestRegistryAuthors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/query":
			_, _ = w.Write([]byte(`{"totalHits":2,"data":[{"id":"Acme.Tools","authors":["Sam Lee"],"owners":["samlee"],"totalDownloads":120},{"id":"Other.Pkg","authors":["Someone Else"],"owners":["samlee2"],"totalDownloads":5}]}`))
		case "/packages/list.json":
			_, _ = w.Write([]byte(`{"packageNames":["samlee/a","samlee/b"]}`))
		case "/2.0/workspaces/samlee":
			_, _ = w.Write([]byte(`{"slug":"samlee","name":"samlee","links":{"html":{"href":"https://bitbucket.org/samlee/"}}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a, b, c2 := nugetBase, packagistBase, bitbucketBase
	defer func() { nugetBase, packagistBase, bitbucketBase = a, b, c2 }()
	nugetBase, packagistBase, bitbucketBase = srv.URL, srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	run := func(f func(context.Context, *httpx.Client, string, func(models.Finding)), u string) (out []models.Finding) {
		f(context.Background(), c, u, func(x models.Finding) { out = append(out, x) })
		return
	}
	n := run(nugetOwner, "samlee")
	if len(n) != 1 || n[0].Details["packages"] != "1" || n[0].Details["authors named on packages"] != "Sam Lee" {
		t.Errorf("nuget: %+v", n)
	}
	if got := run(nugetOwner, "nobody"); len(got) != 0 {
		t.Errorf("a fuzzy hit without ownership was reported: %+v", got)
	}
	if p := run(packagistVendor, "samlee"); len(p) != 1 || p[0].Details["packages"] != "2" {
		t.Errorf("packagist: %+v", p)
	}
	bb := run(bitbucketWorkspace, "samlee")
	if len(bb) != 1 || bb[0].Details["real name"] != "" {
		t.Errorf("bitbucket: %+v", bb)
	}
	if got := run(bitbucketWorkspace, "ghost"); len(got) != 0 {
		t.Errorf("404 reported: %+v", got)
	}
}

func TestMoreKeylessReaders(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/pypi/samlee/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"info":{"name":"samlee","version":"1.2","summary":"tools","author":"Sam Lee","author_email":"sam@example.org","home_page":"https://github.com/samlee/samlee/","project_urls":{"Source":"https://github.com/samlee/samlee"}}}`))
	})
	mux.HandleFunc("/pypi/stranger/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"info":{"name":"stranger","version":"0.1","author":"Someone","author_email":"x@example.org","home_page":"https://example.net"}}`))
	})
	mux.HandleFunc("/v1/usernames/users", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":42,"name":"samlee","displayName":"Sammy"}]}`))
	})
	mux.HandleFunc("/v1/users/42", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"description":"builds things","created":"2016-05-01T00:00:00Z","isBanned":false,"displayName":"Sammy"}`))
	})
	mux.HandleFunc("/~samlee", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<title>~samlee</title>`)) })
	mux.HandleFunc("/api/v4/users", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":7,"username":"samlee"}]`))
	})
	mux.HandleFunc("/api/v4/users/7/projects", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"path_with_namespace":"samlee/a","star_count":3,"created_at":"2019-01-01T00:00:00Z","last_activity_at":"2024-02-02T00:00:00Z","topics":["go","cli"]},{"path_with_namespace":"samlee/b","star_count":1,"created_at":"2020-01-01T00:00:00Z","last_activity_at":"2023-02-02T00:00:00Z","topics":["go"]}]`))
	})
	mux.HandleFunc("/api/v1/accounts/lookup", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"display_name":"Sam","note":"<p>pixels</p>","url":"https://pix.example/sam","followers_count":4,"statuses_count":9,"created_at":"2021-01-01T00:00:00Z"}`))
	})
	mux.HandleFunc("/2.3/users/9/associated", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"site_name":"Stack Overflow","reputation":10},{"site_name":"Super User","reputation":5}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	oP, oR, oS, oG, oK, oF := pypiBase, robloxBase, srhtBase, gitlabBase, stackexBase, fediBaseFunc
	defer func() { pypiBase, robloxBase, srhtBase, gitlabBase, stackexBase, fediBaseFunc = oP, oR, oS, oG, oK, oF }()
	pypiBase, robloxBase, srhtBase, gitlabBase, stackexBase = srv.URL, srv.URL, srv.URL, srv.URL, srv.URL
	fediBaseFunc = func(string) string { return srv.URL }
	c, _ := httpx.New(httpx.Options{Retries: 0})
	run := func(f func(context.Context, *httpx.Client, string, func(models.Finding)), u string) (out []models.Finding) {
		f(context.Background(), c, u, func(x models.Finding) { out = append(out, x) })
		return
	}
	if p := run(pypiPackage, "samlee"); len(p) != 1 || p[0].Confidence < 0.7 || p[0].Details["maintainer e-mail"] != "sam@example.org" {
		t.Errorf("pypi linked: %+v", p)
	}
	if p := run(pypiPackage, "stranger"); len(p) != 1 || p[0].Confidence > 0.35 || p[0].Details["maintainer e-mail"] != "" {
		t.Errorf("an unlinked package must stay existence-only and publish no e-mail: %+v", p)
	}
	if r := run(robloxUser, "samlee"); len(r) != 1 || r[0].Details["numeric id"] != "42" || r[0].Details["created"] == "" {
		t.Errorf("roblox: %+v", r)
	}
	if r := run(sourcehut, "samlee"); len(r) != 1 {
		t.Errorf("sourcehut: %+v", r)
	}
	if r := run(sourcehut, "nobody"); len(r) != 0 {
		t.Errorf("sourcehut 404: %+v", r)
	}
	if g := run(gitlabProjects, "samlee"); len(g) != 1 || g[0].Details["stars received"] != "4" || g[0].Details["topics"] != "cli, go" {
		t.Errorf("gitlab projects: %+v", g)
	}
	if f := run(fediverseProfile, "sam@pix.example"); len(f) != 1 || f[0].Details["followers"] != "4" {
		t.Errorf("fediverse: %+v", f)
	}
	if f := run(fediverseProfile, "plainhandle"); len(f) != 0 {
		t.Errorf("a handle without a server was asked about: %+v", f)
	}
	var got []models.Finding
	stackNetwork(context.Background(), c, 9, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["sites"] != "2" {
		t.Errorf("stack network: %+v", got)
	}
}
