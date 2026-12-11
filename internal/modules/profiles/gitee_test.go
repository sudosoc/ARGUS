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

// Fixture bodies shaped like the Gitee v5 API's public answers (users, repos, commits). Tested on these only, not live.
const (
	giteeUser      = `{"id":101,"login":"samlee","name":"Sam Lee","avatar_url":"https://gitee.com/assets/no_portrait.png","html_url":"https://gitee.com/samlee","blog":"https://samlee.example.org","weibo":null,"bio":"tools and compilers","public_repos":3,"followers":12,"following":4,"created_at":"2019-03-01T10:00:00+08:00","updated_at":"2026-11-02T09:00:00+08:00","email":"sam@samlee.example.org","company":"Acme"}`
	giteeReposBody = `[{"full_name":"samlee/old","fork":false,"pushed_at":"2021-01-01T00:00:00+08:00","language":"Go","owner":{"login":"samlee"}},
{"full_name":"samlee/new","fork":false,"pushed_at":"2026-10-01T00:00:00+08:00","language":"C","owner":{"login":"samlee"}},
{"full_name":"samlee/forked","fork":true,"pushed_at":"2026-11-01T00:00:00+08:00","owner":{"login":"samlee"}}]`
	giteeCommitsNew = `[{"sha":"a1","commit":{"author":{"name":"Sam Lee","email":"Sam.Lee@corp.example.com","date":"2026-10-01T00:00:00+08:00"}},"author":{"login":"samlee"}},
{"sha":"a2","commit":{"author":{"name":"Sam Lee","email":"samlee@user.noreply.gitee.com"}},"author":{"login":"samlee"}},
{"sha":"a3","commit":{"author":{"name":"Other Person","email":"other@example.net"}},"author":{"login":"someoneelse"}},
{"sha":"a4","commit":{"author":{"name":"Sam L","email":"sam.home@example.net"}},"author":null}]`
)

func TestGiteeProfileReposAndCommitAuthors(t *testing.T) {
	var commitCalls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v5/users/samlee":
			_, _ = w.Write([]byte(giteeUser))
		case r.URL.Path == "/api/v5/users/samlee/repos":
			if r.URL.Query().Get("type") != "owner" {
				t.Errorf("repos asked without type=owner: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(giteeReposBody))
		case r.URL.Path == "/api/v5/repos/samlee/new/commits":
			commitCalls = append(commitCalls, "new")
			_, _ = w.Write([]byte(giteeCommitsNew))
		case r.URL.Path == "/api/v5/repos/samlee/old/commits":
			commitCalls = append(commitCalls, "old")
			w.WriteHeader(403) // the hourly limit is reached: the reading stops here
		case r.URL.Path == "/api/v5/users/limited":
			w.WriteHeader(429)
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	defer srv.Close()
	old := giteeBase
	defer func() { giteeBase = old }()
	giteeBase = srv.URL
	t.Setenv("ARGUS_COMMIT_REPOS", "")
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	gitee(context.Background(), c, "samlee", func(f models.Finding) { got = append(got, f) })
	if len(got) != 2 {
		t.Fatalf("want profile + commit authors, got %d: %+v", len(got), got)
	}
	p := got[0]
	if p.Source != "Gitee profile" || p.URL != "https://gitee.com/samlee" || p.Details["name"] != "Sam Lee" || p.Details["followers"] != "12" ||
		p.Details["public repos"] != "3" || p.Details["company"] != "Acme" || p.Details["created"] == "" || p.Details["website"] != "https://samlee.example.org" {
		t.Errorf("profile: %+v", p.Details)
	}
	if !strings.HasPrefix(p.Details["repositories (newest push first)"], "samlee/new (C), samlee/old (Go)") || strings.Contains(p.Details["repositories (newest push first)"], "forked") {
		t.Errorf("repos (forks left out, newest first): %q", p.Details["repositories (newest push first)"])
	}
	var email, site bool
	for _, e := range p.Entities {
		email = email || (e.Type == models.EntEmail && e.Value == "sam@samlee.example.org" && e.Strong)
		site = site || (e.Type == models.EntDomain && e.Value == "samlee.example.org")
	}
	if !email || !site {
		t.Errorf("profile entities: %+v", p.Entities)
	}
	ca := got[1]
	if ca.Source != "Gitee commit authors" || ca.Status != models.StatusFound {
		t.Fatalf("commit authors: %+v", ca)
	}
	a := ca.Details["authors in public commits"]
	if !strings.Contains(a, "sam.lee@corp.example.com") || !strings.Contains(a, "sam.home@example.net") || !strings.Contains(a, "e-mail not linked to any Gitee account") {
		t.Errorf("authors: %q", a)
	}
	if strings.Contains(a, "noreply") || strings.Contains(a, "other@example.net") {
		t.Errorf("a noreply address or another account's commit was kept: %q", a)
	}
	if !strings.Contains(ca.Details["stopped"], "HTTP 403") || ca.Details["repositories read"] != "1" {
		t.Errorf("the refusal must stop the reading and be reported: %+v", ca.Details)
	}
	if strings.Join(commitCalls, ",") != "new,old" {
		t.Errorf("repositories must be read newest push first, forks skipped: %v", commitCalls)
	}

	got = nil
	gitee(context.Background(), c, "nobody", func(f models.Finding) { got = append(got, f) })
	if len(got) != 0 {
		t.Errorf("a missing account was reported: %+v", got)
	}
	gitee(context.Background(), c, "limited", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusError || !strings.Contains(got[0].Details["error"], "HTTP 429") {
		t.Errorf("a refusal must be a gap, not silence: %+v", got)
	}
}
