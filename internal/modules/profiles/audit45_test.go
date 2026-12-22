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
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func TestEnricherNamesAreUnique(t *testing.T) {
	seen := map[string]int{}
	for _, e := range enrichers {
		seen[e.name]++
	}
	for n, c := range seen {
		if c > 1 {
			t.Errorf("reader %q is registered %d times", n, c)
		}
	}
}

func TestRefusalIsAGapNotAbsence(t *testing.T) {
	code := 403
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
	defer srv.Close()
	a := ghAPI
	defer func() { ghAPI = a }()
	ghAPI = srv.URL
	old := enrichers
	defer func() { enrichers = old }()
	enrichers = []enricher{{"github", githubProfile}}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	d := scanner.Deps{HTTP: c, Pool: pool.New(2, 8)}
	defer d.Pool.Close()
	run := func() []models.Finding {
		var got []models.Finding
		if err := New().Scan(context.Background(), models.Target{Username: "alice"}, d, func(f models.Finding) { got = append(got, f) }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := run()
	if len(got) != 1 || got[0].Status != models.StatusError || !strings.Contains(got[0].Details["error"], "HTTP 403") || got[0].Confidence != 0 {
		t.Fatalf("a 403 must be one gap: %+v", got)
	}
	code = 404
	if got := run(); len(got) != 0 {
		t.Errorf("a real 404 must stay silent: %+v", got)
	}
}

func TestColleagueCommitEmailOnGiteeIsNotStrong(t *testing.T) {
	fs := []models.Finding{
		{Source: "Gitee profile", Status: models.StatusFound, Details: map[string]string{"name": "Seif X"}},
		{Source: "Gitee commit authors", Status: models.StatusFound, Confidence: 0.7, Details: map[string]string{},
			Entities: []models.Entity{{Type: models.EntEmail, Value: "bob.jones@othercorp.example"}, {Type: models.EntName, Value: "Bob Jones"}}},
	}
	out := attribute("seifx", fs, models.Target{Username: "seifx"})
	for _, f := range out {
		for _, e := range f.Entities {
			if e.Strong {
				t.Errorf("colleague's entity is strong: %+v in %s (%v)", e, f.Source, f.Details["attribution"])
			}
		}
	}
	if out[1].Confidence >= strongThreshold {
		t.Errorf("confidence %v", out[1].Confidence)
	}
}

func TestGiteeCommitListRefusalIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v5/users/samlee":
			_, _ = w.Write([]byte(giteeUser))
		case "/api/v5/users/samlee/repos":
			_, _ = w.Write([]byte(giteeReposBody))
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	old := giteeBase
	defer func() { giteeBase = old }()
	giteeBase = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	gitee(context.Background(), c, "samlee", func(f models.Finding) { got = append(got, f) })
	var ca *models.Finding
	for i := range got {
		if got[i].Source == "Gitee commit authors" {
			ca = &got[i]
		}
	}
	if ca == nil || ca.Status != models.StatusError || !strings.Contains(ca.Details["error"], "HTTP 403") {
		t.Fatalf("a refused commit list must be an error: %+v", ca)
	}
}

func TestPyPIAuthorEmailWithName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"info":{"name":"seifx","version":"1","summary":"x","home_page":"https://github.com/seifx/seifx","author_email":"Seif X <seifx@z.example>, Bob Jones <bob@corp.example>"}}`))
	}))
	defer srv.Close()
	old := pypiBase
	defer func() { pypiBase = old }()
	pypiBase = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	pypiPackage(context.Background(), c, "seifx", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	out := attribute("seifx", got, models.Target{Username: "seifx"})
	var vals []string
	for _, e := range out[0].Entities {
		if e.Type == models.EntEmail {
			vals = append(vals, e.Value)
			if strings.ContainsAny(e.Value, "<> ,") {
				t.Errorf("malformed e-mail entity %q", e.Value)
			}
			if e.Value == "bob@corp.example" && e.Strong {
				t.Errorf("the other author's address is strong")
			}
		}
	}
	if len(vals) != 2 {
		t.Errorf("want two clean addresses, got %v", vals)
	}
}

func TestEventsColleagueNameIsNotTheAccountsName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/users/sam/events/public" {
			_, _ = w.Write([]byte(`[{"type":"PushEvent","payload":{"commits":[{"author":{"name":"Bob Jones","email":"bob@corp.example"}},{"author":{"name":"Bob Jones","email":"bob@corp.example"}},{"author":{"name":"Sam","email":"1+sam@users.noreply.github.com"}}]}}]`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	a, b, c2 := ghAPI, ghRaw, ghWeb
	defer func() { ghAPI, ghRaw, ghWeb = a, b, c2 }()
	ghAPI, ghRaw, ghWeb = srv.URL, srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	githubNameFallbacks(context.Background(), c, "sam", func(f models.Finding) { got = append(got, f) })
	for _, f := range got {
		if f.Details["name"] == "Bob Jones" {
			t.Errorf("a colleague's name was given to the account: %+v", f.Details)
		}
	}
}
