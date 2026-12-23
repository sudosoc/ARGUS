// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func ghServer(t *testing.T, searchCode int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/users":
			if searchCode != 200 {
				w.WriteHeader(searchCode)
				return
			}
			_, _ = w.Write([]byte(`{"total_count":2,"items":[{"login":"sam","html_url":"https://github.com/sam"},{"login":"limited","html_url":"https://github.com/limited"}]}`))
		case r.URL.Path == "/users/sam":
			_, _ = w.Write([]byte(`{"email":"sam@example.org"}`))
		case r.URL.Path == "/users/limited":
			w.WriteHeader(403)
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestGitHubEmailReadGaps(t *testing.T) {
	old := ghBase
	defer func() { ghBase = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	collect := func(code int) (out []models.Finding) {
		srv := ghServer(t, code)
		defer srv.Close()
		ghBase = srv.URL
		githubByEmail(context.Background(), c, "sam@example.org", func(f models.Finding) { out = append(out, f) })
		return
	}
	for _, code := range []int{403, 429, 502} {
		got := collect(code)
		if len(got) == 0 || got[0].Status != models.StatusError || !strings.Contains(got[0].Details["error"], "not checked") {
			t.Errorf("search %d must be a gap: %+v", code, got)
		}
	}
	got := collect(200)
	var found, gap bool
	for _, f := range got {
		if f.Status == models.StatusFound && f.Details["logins"] == "sam" {
			found = true
		}
		if f.Status == models.StatusError && strings.Contains(f.Details["error"], "1 of the 2") {
			gap = true
		}
	}
	if !found || !gap {
		t.Errorf("the confirmed account must be reported, and the unreadable profile said once: %+v", got)
	}
}
