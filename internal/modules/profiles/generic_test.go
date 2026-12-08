// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../pagecheck/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// P1: "Sign Up" (Replit), "Signup" (Bandcamp) and the Taplink marketing line must not become a profile or a name.
func TestSignupAndLandingPagesAreNotProfiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/replit/"):
			w.Write(fixture(t, "replit_signup.html"))
		case strings.HasPrefix(r.URL.Path, "/bandcamp/"):
			w.Write(fixture(t, "bandcamp_signup.html"))
		case strings.HasPrefix(r.URL.Path, "/taplink/"):
			w.Write(fixture(t, "taplink_landing.html"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{})
	var out []models.Finding
	emit := func(f models.Finding) { out = append(out, f) }
	ogProfile(context.Background(), c, ogSite{"Replit", "coding", srv.URL + "/replit/@%s"}, "sudosoc", emit)
	ogProfile(context.Background(), c, ogSite{"Bandcamp", "music", srv.URL + "/bandcamp/%s"}, "sudosoc", emit)
	if len(out) != 0 {
		t.Fatalf("sign-up pages produced findings: %+v", out)
	}
	hubSitesSaved := hubSites
	defer func() { hubSites = hubSitesSaved }()
	hubSites = []hubSite{{"Taplink", srv.URL + "/taplink/%s"}}
	linkHubs(context.Background(), c, "sudosoc", emit)
	if len(out) != 0 {
		t.Fatalf("a landing page produced a link hub: %+v", out)
	}
	// a real profile still works
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(fixture(t, "profile_ok.html")) }))
	defer ok.Close()
	ogProfile(context.Background(), c, ogSite{"Example", "coding", ok.URL + "/%s"}, "lhassan", emit)
	if len(out) != 1 || out[0].Details["name"] != "Layla Hassan (@lhassan)" && out[0].Details["name"] == "" {
		t.Fatalf("a real profile should be kept: %+v", out)
	}
}
