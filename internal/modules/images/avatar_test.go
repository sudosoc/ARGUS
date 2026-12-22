// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package images

import (
	"context"
	"github.com/sudosoc/argus/internal/identity"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// unavatar.io answers 429: the scan must fall back to the platforms' own public addresses, stop hammering the resolver, and say that
// photos were unavailable instead of ending with nothing and no explanation.
func TestAvatarsFallBackToThePlatformsOwnAddressesWhenTheResolverLimits(t *testing.T) {
	var resolverHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/unavatar/"):
			resolverHits.Add(1)
			w.WriteHeader(429)
		case r.URL.Path == "/github/sudosoc.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
		case strings.HasPrefix(r.URL.Path, "/telegram/"):
			_, _ = w.Write([]byte(`<html><head><title>Seif Alsayed</title><meta property="og:title" content="Seif Alsayed"><meta property="og:image" content="https://cdn.example/p/seif.jpg"></head></html>`))
		case strings.HasPrefix(r.URL.Path, "/linktree/"): // a landing page for an account that does not exist
			_, _ = w.Write([]byte(`<html><head><title>Sign up | Linktree</title><meta property="og:image" content="https://cdn.example/linktree/logo.png"></head></html>`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	oldBase, oldRw, oldTTL, oldHI := unavatarBase, fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval
	unavatarBase = srv.URL + "/unavatar"
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	fetch.Rewrite = func(u string) string {
		switch {
		case strings.Contains(u, "github.com/"):
			return srv.URL + "/github/" + u[strings.Index(u, "github.com/")+len("github.com/"):]
		case strings.Contains(u, "t.me/"):
			return srv.URL + "/telegram/" + u[strings.Index(u, "t.me/")+len("t.me/"):]
		case strings.Contains(u, "linktr.ee/"):
			return srv.URL + "/linktree/" + u[strings.Index(u, "linktr.ee/")+len("linktr.ee/"):]
		}
		return srv.URL + "/none/"
	}
	media.AllowPrivateHostsForTests(true)
	defer func() {
		unavatarBase, fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval = oldBase, oldRw, oldTTL, oldHI
		media.AllowPrivateHostsForTests(false)
	}()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var mu sync.Mutex
	var got []models.Finding
	if err := New().Scan(context.Background(), models.Target{Username: "sudosoc"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) {
		mu.Lock()
		got = append(got, f)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	var github, telegram, linktree, warned bool
	for _, f := range got {
		switch {
		case f.Source == "Avatar: github" && strings.Contains(f.URL, "github.com/sudosoc.png"):
			github = true
		case f.Source == "Avatar: telegram" && strings.Contains(f.URL, "cdn.example/p/seif.jpg"):
			telegram = true
		case f.Source == "Avatar: linktree":
			linktree = true
		case f.Status == models.StatusError && strings.Contains(f.Details["error"], "photos unavailable") && models.CauseOf(f.Details["error"]) == models.CauseRateLimited:
			warned = true
		}
	}
	if !github || !telegram {
		t.Errorf("the platforms' own addresses must give the pictures: github=%v telegram=%v", github, telegram)
	}
	if linktree {
		t.Error("a sign-up page's logo is not a person's picture")
	}
	if !warned {
		t.Error("the resolver's 429 must be reported as photos unavailable (a rate_limited gap)")
	}
	if n := int(resolverHits.Load()); n >= len(avatarServices) {
		t.Errorf("after the first 429 the resolver is left alone, got %d requests for %d services", n, len(avatarServices))
	}
}

func TestTitleNamesThePersonInAnySpelling(t *testing.T) {
	for _, c := range []struct {
		title string
		names []string
		want  bool
	}{
		{"Seif Alsayed at work", []string{"Seif Elsayed"}, true},
		{"Seif Sayed", []string{"Seif Elsayed"}, true},
		{"Yusuf Khalid portrait", []string{"Youssef Khaled"}, true},
		{"Mohammed Sayed", []string{"Mohamed Elsayed", "Mohamed Alsayed"}, true},
		{"Seif Hassan", []string{"Seif Elsayed"}, false},
		{"Mark Aldridge", []string{"Mark Eldridge"}, false},
	} {
		if got := identity.NameInText(c.title, c.names...); got != c.want {
			t.Errorf("%q vs %v = %v want %v", c.title, c.names, got, c.want)
		}
	}
}
