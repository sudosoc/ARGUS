// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestResearchIndexes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/author/api", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":{"hits":{"hit":[{"info":{"author":"Jane Roe","url":"https://dblp.org/pid/1/2","notes":{"note":{"@type":"affiliation","text":"Example University"}}}},{"info":{"author":"Janet Rowe","url":"https://dblp.org/pid/9/9"}}]}}}`))
	})
	mux.HandleFunc("/graph/v1/author/search", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"authorId":"123","name":"Jane Roe","url":"https://www.semanticscholar.org/author/123","affiliations":["Example University"],"homepage":"https://jane.example","paperCount":12,"citationCount":340,"externalIds":{"ORCID":["0000-0002-1825-0097"]}}]}`))
	})
	mux.HandleFunc("/api/records", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"hits":{"total":2,"hits":[{"links":{"html":"https://zenodo.org/records/1"},"metadata":{"title":"Dataset A","publication_date":"2024-01-02","creators":[{"name":"Roe, Jane","affiliation":"Example University","orcid":"0000-0002-1825-0097"}]}}]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	a, b, c2 := dblpBase, semscholBase, zenodoBase
	defer func() { dblpBase, semscholBase, zenodoBase = a, b, c2 }()
	dblpBase, semscholBase, zenodoBase = srv.URL, srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	tg := models.Target{FullName: "Jane Roe"}
	run := func(f func(context.Context, *httpx.Client, models.Target, func(models.Finding))) (out []models.Finding) {
		f(context.Background(), c, tg, func(x models.Finding) { out = append(out, x) })
		return
	}
	if d := run(dblp); len(d) != 1 || d[0].Details["employers"] != "Example University" {
		t.Errorf("dblp (only the exact name may be kept): %+v", d)
	}
	if s := run(semanticScholar); len(s) != 1 || s[0].Details["name"] != "Jane Roe" {
		t.Errorf("semantic scholar: %+v", s)
	}
	if z := run(zenodo); len(z) != 1 || z[0].Confidence > 0.5 {
		t.Errorf("zenodo: %+v", z)
	}
}
