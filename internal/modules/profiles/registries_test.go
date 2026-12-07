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
