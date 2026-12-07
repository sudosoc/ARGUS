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

// The users endpoint answers `"name": null` for an account with no display name (shape taken from the public API).
func TestGitHubNameFallbacks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/sam":
			_, _ = w.Write([]byte(`{"login":"sam","id":1,"name":null,"company":null,"blog":"","location":null,"email":null,"bio":null,"public_repos":3,"followers":1,"following":0,"created_at":"2020-01-01T00:00:00Z","html_url":"https://github.com/sam","type":"User"}`))
		case "/sam":
			_, _ = w.Write([]byte(`<html><title>sam (Sam Lee) · GitHub</title><body></body></html>`))
		case "/sam/sam/HEAD/README.md":
			_, _ = w.Write([]byte("# sam\n\nHi, I'm Sam Lee and I write Go.\n"))
		case "/users/sam/events/public":
			_, _ = w.Write([]byte(`[{"type":"PushEvent","payload":{"commits":[{"author":{"name":"Samuel Lee","email":"1+sam@users.noreply.github.com"}},{"author":{"name":"Samuel Lee","email":"1+sam@users.noreply.github.com"}},{"author":{"name":"Other Dev","email":"other@example.org"}},{"author":{"name":"sam","email":"1+sam@users.noreply.github.com"}}]}}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a, b, c2 := ghAPI, ghRaw, ghWeb
	defer func() { ghAPI, ghRaw, ghWeb = a, b, c2 }()
	ghAPI, ghRaw, ghWeb = srv.URL, srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	githubProfile(context.Background(), c, "sam", func(f models.Finding) { got = append(got, f) })
	by := map[string]string{}
	for _, f := range got {
		if f.Details["name source"] != "" {
			by[f.Details["name source"]] = f.Details["name"]
		}
	}
	for src, want := range map[string]string{"profile page title": "Sam Lee", "profile README": "Sam Lee", "commit author name in public events": "Samuel Lee"} {
		if by[src] != want {
			t.Errorf("%s = %q, want %q (all: %v)", src, by[src], want, by)
		}
	}
	for _, f := range got {
		if f.Details["name"] == "sam" || f.Details["name"] == "Other Dev" {
			t.Errorf("handle or another person's commit accepted as a name: %+v", f.Details)
		}
	}
}
