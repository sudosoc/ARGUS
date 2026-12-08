// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

func setup(t *testing.T, h http.HandlerFunc) (*Fetcher, *httptest.Server) {
	t.Helper()
	media.AllowPrivateHostsForTests(true)
	oldI, oldT := HostInterval, CacheTTL
	HostInterval, CacheTTL = 0, time.Minute
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); media.AllowPrivateHostsForTests(false); HostInterval, CacheTTL = oldI, oldT })
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return &Fetcher{c: c, cache: map[string]cached{}, hosts: map[string]*hostSlot{}}, srv
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		status int
		final  string
		body   string
		want   string
	}{
		{200, "https://x.example/a", `<title>Layla Hassan</title>`, OK},
		{404, "https://x.example/a", ``, NotFound},
		{410, "https://x.example/a", ``, NotFound},
		{429, "https://x.example/a", ``, RateLimited},
		{403, "https://x.example/a", `forbidden`, Blocked},
		{403, "https://x.example/a", `<title>Just a moment...</title>`, Challenge},
		{200, "https://x.example/accounts/login/?next=/a", `<title>x</title>`, SignIn},
		{200, "https://x.example/a", `<title>Log in to Facebook</title>`, SignIn},
		{200, "https://x.example/a", `<title>Sign up for Example</title>`, SignIn},
		{200, "https://x.example/a", `<title>Attention Required! | Cloudflare</title>`, Challenge},
		{200, "https://x.example/a", `<title>Login Master (@loginmaster) • Instagram</title>`, OK},
		{200, "https://x.example/a", `<title>Facebook – log in or sign up</title>`, SignIn},
		{200, "https://x.example/a", `<title>Login • Instagram</title>`, SignIn},
		{200, "https://x.example/a", `<title>A very long article title that happens to contain the words login and sign in somewhere but is clearly just content about passwords and a lot more text here</title>`, OK},
		{500, "https://x.example/a", ``, Error},
	} {
		if got := Classify(c.status, c.final, []byte(c.body)); got != c.want {
			t.Errorf("%d %s %q: got %s want %s", c.status, c.final, c.body, got, c.want)
		}
	}
}

func TestEvidenceHashAndCache(t *testing.T) {
	var hits atomic.Int32
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write([]byte("<title>ok</title>hello")) })
	p := f.Get(context.Background(), srv.URL+"/a", Options{Module: "profilecard"})
	want := sha256.Sum256([]byte("<title>ok</title>hello"))
	if p.Access != OK || p.Evidence.SHA256 != hex.EncodeToString(want[:]) || p.Evidence.Bytes != 22 || p.Evidence.Status != 200 || p.Evidence.Module != "profilecard" || p.Evidence.FetchedAt.IsZero() || p.Cached {
		t.Fatalf("%+v", p.Evidence)
	}
	q := f.Get(context.Background(), srv.URL+"/a", Options{})
	if !q.Cached || !q.Evidence.Cached || hits.Load() != 1 || !q.Evidence.FetchedAt.Equal(p.Evidence.FetchedAt) {
		t.Errorf("a second read inside the TTL is served from the cache and keeps the real fetch time: hits=%d %+v", hits.Load(), q.Evidence)
	}
	if f.Get(context.Background(), srv.URL+"/a", Options{NoCache: true}); hits.Load() != 2 {
		t.Error("NoCache must fetch again")
	}
	CacheTTL = 0
	f.Get(context.Background(), srv.URL+"/a", Options{})
	if hits.Load() != 3 {
		t.Error("TTL 0 switches the cache off")
	}
}

func TestErrorsAreNotCachedAndAreNamed(t *testing.T) {
	var hits atomic.Int32
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/429" {
			w.WriteHeader(429)
			return
		}
		w.WriteHeader(404)
	})
	for i := 0; i < 2; i++ {
		if p := f.Get(context.Background(), srv.URL+"/429", Options{}); p.Access != RateLimited || p.Evidence.Access != RateLimited {
			t.Fatalf("%+v", p)
		}
	}
	if hits.Load() != 2 {
		t.Error("a rate-limit answer must not be cached")
	}
	if p := f.Get(context.Background(), srv.URL+"/missing", Options{}); p.Access != NotFound {
		t.Errorf("%+v", p)
	}
}

func TestRefusesNonPublicAddresses(t *testing.T) {
	media.AllowPrivateHostsForTests(false)
	c, _ := httpx.New(httpx.Options{})
	f := For(c)
	for _, u := range []string{"http://127.0.0.1:1/", "http://169.254.169.254/latest/meta-data/", "http://localhost/", "ftp://example.org/", "http://10.0.0.5/"} {
		if p := f.Get(context.Background(), u, Options{}); p.Access != Unsafe {
			t.Errorf("%s: %s", u, p.Access)
		}
	}
	if For(c) != f {
		t.Error("the Fetcher is shared per client")
	}
}

func TestRedirectsAreFollowedByHand(t *testing.T) {
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			http.Redirect(w, r, "/b", 302)
		case "/b":
			w.Write([]byte("<title>B</title>"))
		case "/loop":
			http.Redirect(w, r, "/loop", 302)
		}
	})
	if p := f.Get(context.Background(), srv.URL+"/a", Options{}); p.Access != OK || p.Final != srv.URL+"/b" || p.Evidence.Final != srv.URL+"/b" {
		t.Errorf("%+v", p)
	}
	if p := f.Get(context.Background(), srv.URL+"/loop", Options{}); p.Access == OK {
		t.Errorf("a redirect loop must stop: %+v", p)
	}
}

func TestRateLimitSpacesRequestsToOneHost(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		w.Write([]byte("<title>x</title>"))
	})
	HostInterval = 80 * time.Millisecond
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			f.Get(context.Background(), srv.URL+"/p"+string(rune('a'+i)), Options{NoCache: true})
		}(i)
	}
	wg.Wait()
	if len(starts) != 4 {
		t.Fatal(len(starts))
	}
	first, last := starts[0], starts[0]
	for _, s := range starts {
		if s.Before(first) {
			first = s
		}
		if s.After(last) {
			last = s
		}
	}
	if last.Sub(first) < 200*time.Millisecond { // 4 starts, 80 ms apart: at least ~240 ms, allow slack
		t.Errorf("requests to one host were not spaced out: span %v", last.Sub(first))
	}
}

func TestCancelledContextStopsWaiting(t *testing.T) {
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	p := f.Get(ctx, srv.URL+"/slow", Options{})
	if p.Access != Timeout || time.Since(start) > 250*time.Millisecond {
		t.Errorf("%s after %v", p.Access, time.Since(start))
	}
}

func TestCacheStaysBounded(t *testing.T) {
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<title>x</title>" + r.URL.Path)) })
	for i := 0; i < cacheEntries+50; i++ {
		f.Get(context.Background(), srv.URL+"/"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676)), Options{})
	}
	if n, b := f.CacheStats(); n > cacheEntries || b > cacheMaxBytes {
		t.Errorf("cache grew without bound: %d entries, %d bytes", n, b)
	}
}

func TestDNSFailureIsANetworkProblemNotAnUnsafeAddress(t *testing.T) {
	media.AllowPrivateHostsForTests(false)
	c, _ := httpx.New(httpx.Options{})
	p := For(c).Get(context.Background(), "https://this-name-does-not-exist.invalid/", Options{})
	if p.Access != Network {
		t.Errorf("%s: %+v", p.Access, p.Evidence)
	}
}

// Last.fm answers automated readers with HTTP 600, which is not a standard status. It used to be reported as a generic "error/600".
func TestNonStandardStatusIsARefusalWithItsReason(t *testing.T) {
	f, srv := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(600)
		_, _ = w.Write([]byte(`<html><body><h1>Your request was blocked</h1><script>x()</script></body></html>`))
	})
	p := f.Get(context.Background(), srv.URL+"/user/x", Options{})
	if p.Access != Blocked || p.Status != 600 {
		t.Fatalf("a status outside 100-599 is a refusal, got %s/%d", p.Access, p.Status)
	}
	for _, want := range []string{"non-standard HTTP status 600", "Your request was blocked"} {
		if !strings.Contains(p.Evidence.Note, want) {
			t.Errorf("the note must give the real cause (%q): %q", want, p.Evidence.Note)
		}
	}
	if strings.Contains(p.Evidence.Note, "x()") {
		t.Error("scripts are not quoted")
	}
}
