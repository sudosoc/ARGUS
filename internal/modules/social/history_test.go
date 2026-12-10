// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func TestOutcomeOfAFirstPassCheck(t *testing.T) {
	for _, c := range []struct {
		outcome, retry string
		took           time.Duration
		want           byte
		ok             bool
	}{
		{"found", "", time.Second, outFine, true},
		{"not found", "", 7 * time.Second, outSlow, true},
		{"rejected: a random username also matched", "", 0, outFine, true},
		{"inconclusive: the response matched no signature", "", 0, outFine, true},
		{"blocked by a bot check or login page", "", 0, outBlocked, true},
		{"blocked: forbidden (HTTP 403)", "", 0, outBlocked, true},
		{"blocked: server error (HTTP 502)", "", 0, outError, true},
		{"", "blocked: too many requests (HTTP 429)", 0, outBlocked, true},
		{"", "Get \"https://x\": context deadline exceeded (Client.Timeout exceeded while awaiting headers)", 0, outTimeout, true},
		{"", "dial tcp: lookup x: no such host", 0, outError, true},
		{"failed: connection refused", "", 0, outError, true},
		{"", "", 0, 0, false}, // not checked, or the run was stopped
	} {
		got, ok := outcomeOf(c.outcome, c.retry, c.took)
		if got != c.want || ok != c.ok {
			t.Errorf("outcomeOf(%q, %q, %s) = %q %v, want %q %v", c.outcome, c.retry, c.took, got, ok, c.want, c.ok)
		}
	}
}

func TestOrderPutsReliableSitesFirstAndKeepsEverySite(t *testing.T) {
	sites := []Site{{Name: "Blocked"}, {Name: "New1"}, {Name: "Slow"}, {Name: "Quick"}, {Name: "New2"}, {Name: "Mixed"}}
	h := map[string]siteRecord{
		"Blocked": {Outcomes: "bbbtb"},
		"Slow":    {Outcomes: "ssss"},
		"Quick":   {Outcomes: "ffff"},
		"Mixed":   {Outcomes: "fffffbff"}, // mostly fine, blocked once
	}
	names := func(ss []*Site) string {
		var out []string
		for _, s := range ss {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}
	want := "Quick,Mixed,New1,New2,Slow,Blocked"
	for i := 0; i < 5; i++ { // the same history always gives the same order
		if got := names(orderSites(sites, h)); got != want {
			t.Fatalf("order %s, want %s", got, want)
		}
	}
	if got := names(orderSites(sites, nil)); got != "Blocked,New1,Slow,Quick,New2,Mixed" {
		t.Fatalf("with no history the site list's order must stay: %s", got)
	}
}

func TestHistoryFileIsToleratedBoundedAndReplacedWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site-history.json")
	if h := loadHistory(path); len(h) != 0 {
		t.Fatalf("a missing file is an empty history: %v", h)
	}
	_ = os.WriteFile(path, []byte("{not json"), 0o600)
	if h := loadHistory(path); len(h) != 0 {
		t.Fatalf("a corrupt file is an empty history: %v", h)
	}
	_ = os.WriteFile(path, []byte(`{"Good":{"o":"ff","at":"2026-01-01T00:00:00Z"},"Bad":{"o":"zz"},"Long":{"o":"fffffffffffffffff"}}`), 0o600)
	if h := loadHistory(path); len(h) != 1 || h["Good"].Outcomes != "ff" {
		t.Fatalf("damaged entries must be dropped, good ones kept: %v", h)
	}

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	n := &siteNotes{}
	for i := 0; i < 15; i++ {
		n.add("Good", outSlow)
	}
	n.add("Other", outBlocked)
	if err := saveHistory(path, n, now); err != nil {
		t.Fatal(err)
	}
	h := loadHistory(path)
	if h["Good"].Outcomes != strings.Repeat("s", historyKeep) || !h["Good"].Last.Equal(now) || h["Other"].Outcomes != "b" {
		t.Fatalf("history after a run: %+v", h)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file must be private: %v %v", fi, err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("no temporary file may be left behind: %v", ents)
	}

	big := map[string]siteRecord{}
	for i := 0; i < 30; i++ {
		big["site"+strconv.Itoa(i)] = siteRecord{Outcomes: "f", Last: now.Add(time.Duration(i) * time.Minute)}
	}
	trimHistory(big, 10)
	if len(big) != 10 || big["site29"].Outcomes == "" || big["site0"].Outcomes != "" {
		t.Fatalf("the least recently checked sites go first: %d kept", len(big))
	}
}

// The scan checks the usually reliable sites first, still checks the usually blocked one, and notes how each answered this time.
func TestScanChecksReliableSitesFirstAndNotesTheOutcomes(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	var mu sync.Mutex
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[0]
		mu.Lock()
		order = append(order, site)
		mu.Unlock()
		if site == "walled" {
			_, _ = w.Write([]byte(`<html><title>Just a moment...</title>Checking your browser</html>`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	def := func(n string) string {
		return `{"name":"` + n + `","uri_check":"` + srv.URL + `/` + n + `/{account}","e_code":200,"e_string":"x","m_code":404}`
	}
	dir := t.TempDir()
	sitesPath := filepath.Join(dir, "sites.json")
	_ = os.WriteFile(sitesPath, []byte("["+strings.Join([]string{def("walled"), def("newsite"), def("quick")}, ",")+"]"), 0o600)
	histPath := filepath.Join(dir, "site-history.json")
	seed, _ := json.Marshal(map[string]siteRecord{"walled": {Outcomes: "bbbb"}, "quick": {Outcomes: "ffff"}})
	_ = os.WriteFile(histPath, seed, 0o600)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	sm, err := New(Config{SitesFile: sitesPath, HistoryFile: histPath, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(1, 8) // one worker: the server sees the checks in the order they were queued
	defer p.Close()
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(models.Finding) {}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(order, ","); got != "quick,newsite,walled" {
		t.Fatalf("checked in the order %s", got)
	}
	h := loadHistory(histPath)
	if h["quick"].Outcomes != "fffff" || h["newsite"].Outcomes != "f" || h["walled"].Outcomes != "bbbbb" || !h["newsite"].Last.Equal(now) {
		t.Fatalf("history after the run: %+v", h)
	}
}

func TestNoHistoryFileKeepsTheListOrderAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	n := &siteNotes{}
	n.add("x", outFine)
	if err := saveHistory("", n, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("nothing may be written: %v", ents)
	}
}
