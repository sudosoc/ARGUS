// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func swhServer(t *testing.T, searchStatus int, hits *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/api/1/origin/search/github.com/samlee/"):
			*hits++
			if searchStatus != 200 {
				w.WriteHeader(searchStatus)
				return
			}
			_, _ = w.Write([]byte(`[{"url":"https://github.com/samlee/live","has_visits":true},{"url":"https://github.com/samlee/gone","has_visits":true},
			 {"url":"https://github.com/samlee/gone2","has_visits":true},{"url":"https://github.com/other/github.com/samlee/x","has_visits":true},
			 {"url":"https://github.com/samleeb/y","has_visits":true},{"url":"https://github.com/samlee/nested/deeper","has_visits":true}]`))
		case strings.HasPrefix(p, "/api/1/origin/search/"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(p, "/gone/visit/latest/"):
			*hits++
			_, _ = w.Write([]byte(`{"date":"2022-04-05T10:00:00+00:00","status":"full"}`))
		case strings.HasSuffix(p, "/gone2/visit/latest/"):
			w.WriteHeader(404)
		case p == "/users/samlee/repos":
			_, _ = w.Write([]byte(`[{"name":"Live"}]`))
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestSoftwareHeritage(t *testing.T) {
	hits := 0
	srv := swhServer(t, 200, &hits)
	defer srv.Close()
	oa, ob := apiBase, swhBase
	apiBase, swhBase = srv.URL, srv.URL
	defer func() { apiBase, swhBase = oa, ob }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	softwareHeritage(context.Background(), c, "samlee", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 {
		t.Fatalf("findings: %+v", got)
	}
	d := got[0].Details
	if d["archived repositories"] != "3" || d["archived but not in the live GitHub list"] != "2" {
		t.Errorf("another account's or nested origins were counted: %+v", d)
	}
	if !strings.Contains(d["not live (deleted, renamed or private since)"], "github.com/samlee/gone (last archived 2022-04-05)") || strings.Contains(d["not live (deleted, renamed or private since)"], "live (") {
		t.Errorf("not live list: %q", d["not live (deleted, renamed or private since)"])
	}
	if got[0].Confidence > 0.5 || len(got[0].Entities) != 0 || !strings.Contains(d["note"], "does not prove") {
		t.Errorf("archive hits must stay low-confidence leads without entities: %+v", got[0])
	}
}

func TestSoftwareHeritageRefusalIsAGap(t *testing.T) {
	hits := 0
	srv := swhServer(t, 429, &hits)
	defer srv.Close()
	oa, ob := apiBase, swhBase
	apiBase, swhBase = srv.URL, srv.URL
	defer func() { apiBase, swhBase = oa, ob }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	softwareHeritage(context.Background(), c, "samlee", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusError || !strings.Contains(got[0].Details["error"], "429") {
		t.Fatalf("a rate limit must be one gap: %+v", got)
	}
	if hits != 1 {
		t.Errorf("must stop at the first 429, made %d requests", hits)
	}
}
