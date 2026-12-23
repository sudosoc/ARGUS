// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

func TestNoteDeadSurvivesConcurrencyNullAndDamage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "dead.json")
	now := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); noteDead(p, []string{fmt.Sprint("site", i)}, now) }(i)
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	for i := 0; i < 8; i++ {
		if !strings.Contains(string(b), fmt.Sprint("site", i)) {
			t.Fatalf("record %d lost: %s", i, b)
		}
	}
	// "null" must not panic
	_ = os.WriteFile(p, []byte("null"), 0o600)
	noteDead(p, []string{"a"}, now)
	// a damaged file is left alone
	_ = os.WriteFile(p, []byte(`{"A":{"runs":1,`), 0o600)
	if d := noteDead(p, []string{"B"}, now); len(d) != 0 {
		t.Errorf("disabled from a damaged store: %v", d)
	}
	if b, _ := os.ReadFile(p); string(b) != `{"A":{"runs":1,` {
		t.Errorf("damaged store was overwritten: %s", b)
	}
}

func TestOldSightingIsForgotten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dead.json")
	t0 := time.Now().Add(-90 * 24 * time.Hour)
	noteDead(p, []string{"S"}, t0)
	if d := noteDead(p, []string{"S"}, time.Now()); len(d) != 0 {
		t.Errorf("a sighting 90 days old counted: %v", d)
	}
}

func TestHistoryNullFileDoesNotPanic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h.json")
	_ = os.WriteFile(p, []byte("null"), 0o600)
	n := &siteNotes{}
	n.add("X", outFine)
	if err := saveHistory(p, n, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryHoldsAFullScan(t *testing.T) {
	sites, err := LoadSites("")
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) > maxHistorySites {
		t.Errorf("%d embedded sites, history keeps %d", len(sites), maxHistorySites)
	}
}

func TestDoHSecondOpinion(t *testing.T) {
	status := 3
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"Status":%d}`, status) }))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	if !dohSaysGone(context.Background(), c, srv.URL, "x.invalid") {
		t.Error("NXDOMAIN from outside must confirm")
	}
	status = 0
	if dohSaysGone(context.Background(), c, srv.URL, "x.invalid") {
		t.Error("a site the outside resolver finds is not gone (a local DNS filter)")
	}
}
