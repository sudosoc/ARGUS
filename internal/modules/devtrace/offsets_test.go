// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestCommitOffsetsReadOnlyTheAccountsOwnCommits(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/bob/events/public", func(w http.ResponseWriter, r *http.Request) {
		var cs []string
		for i := 0; i < 8; i++ { // bob's own commits
			cs = append(cs, fmt.Sprintf(`{"sha":"own%d","author":{"name":"Bob","email":"bob@example.org"}}`, i))
		}
		cs = append(cs, `{"sha":"other1","author":{"name":"Eve","email":"eve@example.org"}}`)
		_, _ = w.Write([]byte(`[{"type":"PushEvent","repo":{"name":"bob/proj"},"payload":{"commits":[` + strings.Join(cs, ",") + `]}}]`))
	})
	mux.HandleFunc("/repos/bob/proj/commits", func(w http.ResponseWriter, r *http.Request) { // the list filtered by the handle names bob's address
		_, _ = w.Write([]byte(`[{"sha":"own0","commit":{"author":{"email":"bob@example.org"}}}]`))
	})
	mux.HandleFunc("/bob/proj/commit/", func(w http.ResponseWriter, r *http.Request) {
		sha := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/bob/proj/commit/"), ".patch")
		switch {
		case sha == "other1":
			_, _ = fmt.Fprint(w, "From: Eve <eve@example.org>\nDate: Mon, 1 Jan 2026 10:00:00 -0800\nSubject: x\n")
		case sha == "own7":
			_, _ = fmt.Fprint(w, "From: Bob <bob@example.org>\nDate: Mon, 1 Jan 2026 10:00:00 +0300\nSubject: x\n") // travelled
		default:
			_, _ = fmt.Fprint(w, "From: Bob <bob@example.org>\nDate: Mon, 1 Jan 2026 10:00:00 +0200\nSubject: x\n")
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	apiBase, webBase = srv.URL, srv.URL
	defer func() { apiBase, webBase = "https://api.github.com", "https://github.com" }()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	commitOffsets(context.Background(), c, "bob", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 {
		t.Fatalf("want one finding, got %d", len(got))
	}
	d := got[0].Details
	if d["dominant offset"] != "UTC+02:00" || d["commits read"] != "8" || !strings.Contains(d["commit offsets"], "UTC+03:00 ×1") {
		t.Errorf("details: %v", d)
	}
	if strings.Contains(d["commit offsets"], "-08:00") {
		t.Errorf("another author's commit was counted: %v", d)
	}
}

// GitHub's public events may list a push without its commits; the commit list of the repository then supplies them.
func TestCommitOffsetsFallBackToTheCommitList(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/amy/events/public", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"type":"PushEvent","repo":{"name":"amy/lib"},"payload":{"head":"abc","before":"def","size":3}}]`))
	})
	mux.HandleFunc("/repos/amy/lib/commits", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"sha":"c1","commit":{"author":{"email":"amy@example.org"}}},{"sha":"c2","commit":{"author":{"email":"amy@example.org"}}}]`))
	})
	mux.HandleFunc("/amy/lib/commit/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "From: Amy <amy@example.org>\nDate: Mon, 1 Jan 2026 10:00:00 -0500\nSubject: x\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	apiBase, webBase = srv.URL, srv.URL
	defer func() { apiBase, webBase = "https://api.github.com", "https://github.com" }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	commitOffsets(context.Background(), c, "amy", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["dominant offset"] != "UTC-05:00" {
		t.Fatalf("fallback failed: %+v", got)
	}
}

func TestCommitOffsetsSayWhyNothingWasRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	defer srv.Close()
	apiBase, webBase = srv.URL, srv.URL
	defer func() { apiBase, webBase = "https://api.github.com", "https://github.com" }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	commitOffsets(context.Background(), c, "idle", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusNotFound || !strings.Contains(got[0].Details["why not"], "no public push events") {
		t.Fatalf("no reason given: %+v", got)
	}
}

// A colleague's commits in the pushes (the majority here) must not be read as the account's own clock.
func TestCommitOffsetsIgnoreAColleaguesMajority(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/bob/events/public", func(w http.ResponseWriter, r *http.Request) {
		var cs []string
		for i := 0; i < 6; i++ {
			cs = append(cs, fmt.Sprintf(`{"sha":"eve%d","author":{"name":"Eve","email":"eve@example.org"}}`, i))
		}
		cs = append(cs, `{"sha":"own0","author":{"name":"Bob","email":"1+bob@users.noreply.github.com"}}`)
		_, _ = w.Write([]byte(`[{"type":"PushEvent","repo":{"name":"bob/proj"},"payload":{"commits":[` + strings.Join(cs, ",") + `]}}]`))
	})
	mux.HandleFunc("/repos/bob/proj/commits", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	mux.HandleFunc("/bob/proj/commit/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "eve") {
			_, _ = fmt.Fprint(w, "From: Eve <eve@example.org>\nDate: Mon, 1 Jan 2026 10:00:00 +0900\nSubject: x\n")
			return
		}
		_, _ = fmt.Fprint(w, "From: Bob <1+bob@users.noreply.github.com>\nDate: Mon, 1 Jan 2026 10:00:00 -0500\nSubject: x\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	apiBase, webBase = srv.URL, srv.URL
	defer func() { apiBase, webBase = "https://api.github.com", "https://github.com" }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	commitOffsets(context.Background(), c, "bob", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["dominant offset"] != "UTC-05:00" || strings.Contains(got[0].Details["commit offsets"], "+09:00") {
		t.Fatalf("the colleague's offset was reported as the account's: %+v", got)
	}
}

// A rate-limited commit list is a refusal, not "no commit by this account".
func TestCommitOffsetsCommitListRefusalIsSaid(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/users/bob/events/public", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"type":"PushEvent","repo":{"name":"bob/proj"},"payload":{}}]`))
	})
	mux.HandleFunc("/repos/bob/proj/commits", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	apiBase, webBase = srv.URL, srv.URL
	defer func() { apiBase, webBase = "https://api.github.com", "https://github.com" }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	commitOffsets(context.Background(), c, "bob", func(f models.Finding) { got = append(got, f) })
	all := ""
	for _, f := range got {
		all += f.Details["why not"] + f.Details["error"] + " "
	}
	if !strings.Contains(all, "HTTP 403") {
		t.Fatalf("the refusal must be named: %+v", got)
	}
}
