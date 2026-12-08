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

func repoMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/seif/repos", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
 {"full_name":"seif/Cloud_Project","fork":false,"pushed_at":"2026-11-01T00:00:00Z"},
 {"full_name":"seif/SUDOPLAY","fork":false,"pushed_at":"2026-12-01T00:00:00Z"},
 {"full_name":"seif/forked","fork":true,"pushed_at":"2026-12-05T00:00:00Z"},
 {"full_name":"seif/oldtool","fork":false,"pushed_at":"2024-01-01T00:00:00Z"}]`))
	})
	mux.HandleFunc("/repos/seif/SUDOPLAY/commits", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
 {"commit":{"author":{"name":"Seif Alsayed","email":"ceo@sudosoc.com"}},"author":null},
 {"commit":{"author":{"name":"Seif Alsayed","email":"ceo@sudosoc.com"}},"author":null},
 {"commit":{"author":{"name":"Seif","email":"seif@users.noreply.github.com"}},"author":{"login":"seif"}},
 {"commit":{"author":{"name":"Eve","email":"eve@evil.example"}},"author":{"login":"eve"}}]`))
	})
	mux.HandleFunc("/repos/seif/Cloud_Project/commits", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"commit":{"author":{"name":"Seif Alsayed","email":"seif@school.example"}},"author":{"login":"seif"}}]`))
	})
	mux.HandleFunc("/repos/seif/oldtool/commits", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"commit":{"author":{"name":"S","email":"old@old.example"}},"author":{"login":"seif"}}]`))
	})
	return mux
}

func runAuthors(t *testing.T, lim Limits) models.Finding {
	t.Helper()
	srv := httptest.NewServer(repoMux())
	defer srv.Close()
	apiBase = srv.URL
	defer func() { apiBase = "https://api.github.com" }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	if !commitAuthors(context.Background(), c, "seif", lim, func(f models.Finding) { got = append(got, f) }) || len(got) == 0 {
		t.Fatal("no finding")
	}
	return got[len(got)-1]
}

// The unlinked address in the newest repository is found on every run, other accounts' commits and forks are left out, and the report
// says how many repositories the limit left unread.
func TestCommitAuthorsReadAllOwnReposDeterministically(t *testing.T) {
	f := runAuthors(t, Limits{Repos: 40, Commits: 30})
	a := f.Details["authors in public commits"]
	for _, want := range []string{"ceo@sudosoc.com", "seif@school.example", "old@old.example", "e-mail not linked to any GitHub account", "2 commit(s) in 1 repo(s) (seif/SUDOPLAY"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %s", want, a)
		}
	}
	if strings.Contains(a, "eve@evil.example") || strings.Contains(a, "noreply") {
		t.Errorf("another account's commit or a no-reply address was kept: %s", a)
	}
	d := f.Details
	if d["own repositories (not forks)"] != "3" || d["repositories read"] != "3" || d["repositories not read"] != "0" || d["distinct authors"] != "3" {
		t.Errorf("counts: %v", d)
	}
	if again := runAuthors(t, Limits{Repos: 40, Commits: 30}); again.Details["authors in public commits"] != a {
		t.Error("two runs on the same account must give the same answer")
	}
}

func TestCommitAuthorsSayHowManyReposTheLimitLeftUnread(t *testing.T) {
	f := runAuthors(t, Limits{Repos: 2, Commits: 30})
	d := f.Details
	if d["repositories read"] != "2" || d["repositories not read"] != "1" || !strings.Contains(d["not read"], "1 of 3") {
		t.Errorf("%v", d)
	}
	if strings.Contains(d["authors in public commits"], "old@old.example") {
		t.Error("the oldest repository is past the limit and must not be read")
	}
}

func TestLimitsFromEnv(t *testing.T) {
	t.Setenv("ARGUS_COMMIT_REPOS", "7")
	t.Setenv("ARGUS_COMMIT_COMMITS", "999")
	if l := LimitsFromEnv(); l.Repos != 7 || l.Commits != maxCommitsPerRepo {
		t.Errorf("%+v", l)
	}
	t.Setenv("ARGUS_COMMIT_REPOS", "")
	if l := LimitsFromEnv(); l.Repos != DefaultCommitRepos {
		t.Errorf("%+v", l)
	}
}
