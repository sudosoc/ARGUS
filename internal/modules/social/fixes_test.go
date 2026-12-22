// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// scanFor runs the module for one typed name over a one-off site list and returns the scanner and every finding.
func scanFor(t *testing.T, defs []string, user string) (*Scanner, []models.Finding) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte("["+strings.Join(defs, ",")+"]"), 0o600)
	sm, err := New(Config{SitesFile: path})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var out []models.Finding
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: user}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) {
		mu.Lock()
		out = append(out, f)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	return sm, out
}

func only(fs []models.Finding, source string) []models.Finding {
	var out []models.Finding
	for _, f := range fs {
		if f.Source == source {
			out = append(out, f)
		}
	}
	return out
}

// F1: a failing site (5xx) or a 401/451 answer is a coverage gap, not silence.
func TestServerErrorsAndLegalBlocksAreNotSilent(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	for _, code := range []int{500, 502, 504, 521, 401, 451} {
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n.Add(1); w.WriteHeader(code) }))
		_, fs := scanFor(t, []string{`{"name":"Flaky","uri_check":"` + srv.URL + `/{account}","e_code":200,"m_code":404}`}, "bob")
		srv.Close()
		got := only(fs, "Flaky")
		if len(got) != 1 || got[0].Status != models.StatusError {
			t.Errorf("HTTP %d: want one error finding, got %+v", code, got)
			continue
		}
		wantReq := int32(1)
		if code >= 500 {
			wantReq = 2 // transient: looked at again
			if models.CauseOf(got[0].Details["error"]) != models.CauseServer {
				t.Errorf("HTTP %d: cause %q", code, got[0].Details["error"])
			}
		}
		if n.Load() != wantReq {
			t.Errorf("HTTP %d: %d requests, want %d", code, n.Load(), wantReq)
		}
	}
	if classify(&Site{Check: checkRedirect}, resp(502, "")) != vBlocked {
		t.Error("redirect-style checks treat 5xx as a refusal too")
	}
}

// F2: the reported address and name are the ones that were probed.
func TestStrippedNameIsReportedAtTheProbedAddress(t *testing.T) {
	s := Site{URICheck: "https://{account}.x/", Strip: "."}
	if got := s.prettyURL("john.doe"); got != "https://johndoe.x/" {
		t.Errorf("prettyURL = %s", got)
	}
	var paths []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/johndoe" {
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	_, fs := scanFor(t, []string{`{"name":"Strip","uri_check":"` + srv.URL + `/{account}","e_code":200,"m_code":404,"strip_bad_char":"."}`}, "john.doe")
	var hit *models.Finding
	for i, f := range fs {
		if f.Source == "Strip" && f.Status == models.StatusFound {
			hit = &fs[i]
		}
	}
	if hit == nil {
		t.Fatalf("no hit: %+v", fs)
	}
	if !strings.HasSuffix(hit.URL, "/johndoe") || hit.Details["username"] != "johndoe" || hit.Details["name note"] == "" {
		t.Errorf("the finding must say what was probed: %s %v", hit.URL, hit.Details)
	}
}

// F3: sub-domain sites.
func TestSubdomainSiteMissingNameIsNotADeadDefinition(t *testing.T) {
	oldPause, oldRes, oldRetry := deadPause, dnsResolver, retryPause
	deadPause, retryPause = 0, 0
	defer func() { deadPause, dnsResolver, retryPause = oldPause, oldRes, oldRetry }()
	def := `{"name":"Sub","uri_check":"http://{account}.h.invalid/","e_code":200,"m_code":404}`

	dnsResolver = &fakeDNS{gone: map[string]bool{"bob.h.invalid": true}}
	sm, fs := scanFor(t, []string{def}, "bob")
	got := only(fs, "Sub")
	if len(got) != 1 || got[0].Status != models.StatusNotFound {
		t.Errorf("a missing sub-domain with a live site is 'not found': %+v", got)
	}
	if d := sm.deadSites(); len(d) != 0 {
		t.Errorf("site is alive: %v", d)
	}

	dnsResolver = &fakeDNS{gone: map[string]bool{"bob.h.invalid": true, "h.invalid": true}}
	sm, fs = scanFor(t, []string{def}, "bob")
	got = only(fs, "Sub")
	if len(got) != 1 || got[0].Status != models.StatusError || models.CauseOf(got[0].Details["error"]) != models.CauseDead {
		t.Errorf("site gone too: dead definition, got %+v", got)
	}
	if d := sm.deadSites(); len(d) != 1 || d[0] != "Sub" {
		t.Errorf("a dead sub-domain definition must be recorded: %v", d)
	}
}

// F4: definitions that could never report an existing account.
func TestDefinitionsThatCouldNeverReportFound(t *testing.T) {
	both := &Site{ECode: 200, MCode: 200, EString: "id=\"u\""}
	if classify(both, resp(200, `<div id="u">`)) != vPresent {
		t.Error("m_code equal to e_code with no m_string must not hide a page with the positive marker")
	}
	if classify(both, resp(200, `<div>`)) != vAbsent {
		t.Error("...and a page without the marker is still absent")
	}
	// e_code 302: the redirect itself is the answer, so it must not be followed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bob" {
			http.Redirect(w, r, "/home", http.StatusFound)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	_, fs := scanFor(t, []string{`{"name":"Redir","uri_check":"` + srv.URL + `/{account}","e_code":302,"m_code":404}`}, "bob")
	got := only(fs, "Redir")
	if len(got) != 1 || got[0].Status != models.StatusFound {
		t.Errorf("e_code 302 must be seen, not followed: %+v", got)
	}
	// Python-format doubled braces in a request body are not valid GraphQL/JSON.
	path := filepath.Join(t.TempDir(), "s.json")
	_ = os.WriteFile(path, []byte(`[{"name":"Q","uri_check":"https://q.example/g","post_body":"{{ user(name: \"{account}\") {{ id }} }}","e_code":200}]`), 0o600)
	sites, err := LoadSites(path)
	if err != nil || len(sites) != 1 || sites[0].PostBody != `{ user(name: "{account}") { id } }` {
		t.Errorf("post body: %v %+v", err, sites)
	}
}

// F5: the best definition of a site is reported whichever answers first.
func TestBestDefinitionOfASiteWinsWhoeverAnswersFirst(t *testing.T) {
	for _, slow := range []string{"/s/", "/m/"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, slow) {
				time.Sleep(300 * time.Millisecond)
			}
			if strings.HasSuffix(r.URL.Path, "/bob") {
				_, _ = w.Write([]byte(`<html><title>bob</title>profile-of-bob</html>`))
				return
			}
			w.WriteHeader(404)
		}))
		defs := []string{
			`{"name":"Dual (status)","uri_check":"` + srv.URL + `/s/{account}","e_code":200,"m_code":404}`,
			`{"name":"Dual (marker)","uri_check":"` + srv.URL + `/m/{account}","e_code":200,"e_string":"profile-of","m_code":404}`,
		}
		_, fs := scanFor(t, defs, "bob")
		srv.Close()
		var found []models.Finding
		for _, f := range fs {
			if f.Status == models.StatusFound && f.Category != "toolrun" {
				found = append(found, f)
			}
		}
		if len(found) != 1 || found[0].Source != "Dual (marker)" || found[0].Confidence < 0.9 {
			t.Errorf("slow %s: want the content-marker hit at 0.9, got %+v", slow, found)
		}
	}
}
