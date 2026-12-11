// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

func TestSecurityHeadersAndCookieFlags(t *testing.T) {
	ts := newTestServer(t)
	r := do(t, "GET", ts.URL+"/api/info", "", authed())
	for h, want := range map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "no-referrer",
		"Cache-Control":                "no-store",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := r.Header.Get(h); got != want {
			t.Errorf("%s = %q, want %q", h, got, want)
		}
	}
	csp := r.Header.Get("Content-Security-Policy")
	for _, d := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(csp, d) {
			t.Errorf("CSP lacks %q: %s", d, csp)
		}
	}
	// the session cookie is Secure only when it is served over https (here: behind a TLS proxy)
	plain := do(t, "GET", ts.URL+"/?token="+testToken, "", nil)
	if strings.Contains(plain.Header.Get("Set-Cookie"), "Secure") {
		t.Errorf("Secure cookie over plain http would never be sent back: %q", plain.Header.Get("Set-Cookie"))
	}
	behind := do(t, "GET", ts.URL+"/?token="+testToken, "", map[string]string{"X-Forwarded-Proto": "https"})
	if c := behind.Header.Get("Set-Cookie"); !strings.Contains(c, "Secure") || !strings.Contains(c, "HttpOnly") {
		t.Errorf("cookie behind https: %q", c)
	}
	// a null Origin (sandboxed frame, file:// page) is refused like any other foreign one
	h := authed()
	h["Origin"] = "null"
	if r := do(t, "POST", ts.URL+"/api/scans", `{}`, h); r.StatusCode != 403 {
		t.Errorf("null origin: %d", r.StatusCode)
	}
	// the token header works for scripts, a wrong one does not
	if r := do(t, "GET", ts.URL+"/api/info", "", map[string]string{"X-Argus-Token": testToken}); r.StatusCode != 200 {
		t.Errorf("token header: %d", r.StatusCode)
	}
	if r := do(t, "GET", ts.URL+"/api/info", "", map[string]string{"X-Argus-Token": testToken[:20]}); r.StatusCode != 401 {
		t.Errorf("short token: %d", r.StatusCode)
	}
}

func TestBodyLimitsPerRoute(t *testing.T) {
	ts, srv := newTestServerWith(t)
	// the scan form may carry a long list of sites to retry: far above the default 64 KB limit, below 1 MB
	sites := make([]string, 0, 8000)
	for i := 0; i < 8000; i++ {
		sites = append(sites, fmt.Sprintf("site-%d", i))
	}
	big, _ := json.Marshal(map[string]any{"username": "x", "modules": []string{"nope"}, "retry_sites": sites})
	if len(big) < 70<<10 {
		t.Fatalf("test body too small: %d", len(big))
	}
	r := do(t, "POST", ts.URL+"/api/scans", string(big), authed())
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "unknown module") {
		t.Errorf("a large scan request was cut off: %d %s", r.StatusCode, b)
	}
	// the default is still small
	huge, _ := json.Marshal(map[string]string{"key": strings.Repeat("a", 100<<10)})
	if r := do(t, "PUT", ts.URL+"/api/settings/openai", string(huge), authed()); r.StatusCode != 400 {
		t.Errorf("oversized settings body: %d", r.StatusCode)
	}
	// a hypothesis board of realistic size (about 120 KB) is accepted
	rep := &models.Report{Target: models.Target{Username: "x"}}
	sc := srv.mgr.restore(rep)
	var board []models.Hypothesis
	for i := 0; i < 20; i++ {
		h := models.Hypothesis{ID: fmt.Sprintf("h%d", i), Title: "t", Status: "open"}
		for j := 0; j < 12; j++ {
			h.Evidence = append(h.Evidence, models.HypProof{Side: "for", Text: strings.Repeat("e", 450), Ref: "r"})
		}
		board = append(board, h)
	}
	body, _ := json.Marshal(map[string]any{"hypotheses": board})
	if len(body) < 100<<10 {
		t.Fatalf("board too small: %d", len(body))
	}
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/hypotheses", string(body), authed()); r.StatusCode != 200 {
		t.Errorf("board of %d bytes: %d", len(body), r.StatusCode)
	}
}

// Notes, the board, splits and exports run at the same time on one case: under -race this fails if the report is
// written while another request reads it, and the saved case must always be a complete, readable file.
func TestConcurrentNotesAndExportsOnOneCase(t *testing.T) {
	ts, srv := newTestServerWith(t)
	dir := t.TempDir()
	srv.cases.dir = dir
	rep := &models.Report{Target: models.Target{Username: "x"}, StartedAt: time.Now().UTC(), Notes: map[string]string{"a": "b"}}
	id := srv.cases.save(rep)
	if id == "" {
		t.Fatal("case not saved")
	}
	sc := srv.mgr.restore(rep, id)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", fmt.Sprintf(`{"key":"k%d","text":"note %d"}`, i, i), authed()).Body.Close()
		}(i)
		go func() {
			defer wg.Done()
			r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/export?format=json", "", authed())
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
		}()
	}
	wg.Wait()
	got, err := srv.cases.load(id)
	if err != nil {
		t.Fatalf("saved case unreadable: %v", err)
	}
	if len(got.Notes) != 13 {
		t.Errorf("notes saved: %d", len(got.Notes))
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("temporary files left behind: %v", ents)
	}
	if fi, _ := os.Stat(filepath.Join(dir, id+".json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("case file mode %v", fi.Mode().Perm())
	}
}

func TestEditingADeletedCaseDoesNotBringItBack(t *testing.T) {
	ts, srv := newTestServerWith(t)
	srv.cases.dir = t.TempDir()
	rep := &models.Report{Target: models.Target{Username: "x"}, StartedAt: time.Now().UTC()}
	id := srv.cases.save(rep)
	sc := srv.mgr.restore(rep, id)
	if r := do(t, "DELETE", ts.URL+"/api/cases/"+id, "", authed()); r.StatusCode != 200 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", `{"key":"k","text":"late note"}`, authed()).Body.Close()
	if _, err := os.Stat(filepath.Join(srv.cases.dir, id+".json")); err == nil {
		t.Error("a deleted case was written again by a late note")
	}
}

func TestCaseIDsCannotEscapeTheCaseDirectory(t *testing.T) {
	ts, srv := newTestServerWith(t)
	srv.cases.dir = t.TempDir()
	secret := filepath.Join(filepath.Dir(srv.cases.dir), "outside.json")
	_ = os.WriteFile(secret, []byte(`{}`), 0o600)
	for _, id := range []string{"..%2Foutside", "..%2F..%2Fetc%2Fpasswd", "20260101_000000_zzzzzzzz", "%2e%2e%2foutside"} {
		for _, m := range []string{"GET", "DELETE"} {
			if r := do(t, m, ts.URL+"/api/cases/"+id, "", authed()); r.StatusCode != 404 {
				t.Errorf("%s %s: %d", m, id, r.StatusCode)
			}
		}
		if r := do(t, "POST", ts.URL+"/api/cases/"+id+"/open", "", authed()); r.StatusCode != 404 {
			t.Errorf("open %s: %d", id, r.StatusCode)
		}
	}
	if _, err := os.Stat(secret); err != nil {
		t.Error("a file outside the case directory was touched")
	}
}

func TestOnlyOneSelfTestAtATime(t *testing.T) {
	ts, srv := newTestServerWith(t)
	release := make(chan struct{})
	started := make(chan struct{}, 64)
	srv.selftestRun = func(ctx context.Context, module string, _ models.Target) (*models.Report, error) {
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return &models.Report{}, nil
	}
	done := make(chan int, 1)
	go func() {
		r := do(t, "POST", ts.URL+"/api/selftest", "", authed())
		io.Copy(io.Discard, r.Body)
		done <- r.StatusCode
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first self-test did not start")
	}
	if r := do(t, "POST", ts.URL+"/api/selftest", "", authed()); r.StatusCode != http.StatusTooManyRequests {
		t.Errorf("second self-test: %d", r.StatusCode)
	}
	close(release)
	if code := <-done; code != 200 {
		t.Errorf("first self-test: %d", code)
	}
	// and it can run again afterwards
	srv.selftestRun = func(context.Context, string, models.Target) (*models.Report, error) { return &models.Report{}, nil }
	if r := do(t, "POST", ts.URL+"/api/selftest", "", authed()); r.StatusCode != 200 {
		t.Errorf("after the first finished: %d", r.StatusCode)
	}
}

// A finished scan names its saved case, so the page can reopen the case after the server restarts (Settings > General > On start).
func TestScanSummaryNamesItsSavedCase(t *testing.T) {
	ts, srv := newTestServerWith(t)
	srv.cases.dir = t.TempDir()
	rep := &models.Report{Target: models.Target{Username: "x"}, StartedAt: time.Now().UTC()}
	id := srv.cases.save(rep)
	sc := srv.mgr.restore(rep, id)
	r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID, "", authed())
	defer r.Body.Close()
	var got Summary
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got.Case != id {
		t.Fatalf("summary case = %q (%v), want %q", got.Case, err, id)
	}
	r2 := do(t, "POST", ts.URL+"/api/cases/"+got.Case+"/open", "", authed())
	r2.Body.Close()
	if r2.StatusCode != 200 {
		t.Fatalf("reopen by case: %d", r2.StatusCode)
	}
}
