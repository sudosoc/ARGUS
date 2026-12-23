// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/models"
)

// A run that died leaves a journal; the next start turns it into a case that says it was interrupted, and the journal is gone.
func TestInterruptedRunBecomesACase(t *testing.T) {
	dir := t.TempDir()
	m := newManager(context.Background(), app.Options{}, 1, "")
	m.cases = &caseStore{dir: dir}
	j, err := engine.OpenJournal(dir, engine.JournalMeta{ID: "deadbeef0001", Target: models.Target{Username: "layla_hassan"}})
	if err != nil {
		t.Fatal(err)
	}
	for i, src := range []string{"github", "gitlab", "mastodon"} {
		j.Start("social", "")
		j.Kept(models.Finding{Module: "social", Source: src, URL: "https://example.org/" + src, Category: "social", Status: models.StatusFound, Confidence: 0.9, Timestamp: time.Now().UTC()})
		if i == 1 {
			j.Done("social", "")
		}
	}
	j.Close(false)
	jd := filepath.Join(dir, ".running", "deadbeef0001")

	m.recoverJournals()
	if _, err := os.Stat(jd); err != nil {
		t.Fatal("a journal whose heartbeat is fresh may belong to a live process and must be left alone")
	}

	old := time.Now().Add(-5 * time.Minute)
	if err := os.Chtimes(filepath.Join(jd, "alive"), old, old); err != nil {
		t.Fatal(err)
	}
	m.recLast = time.Time{}
	m.recoverJournals()
	if _, err := os.Stat(jd); !os.IsNotExist(err) {
		t.Fatal("the journal must be removed once the case is saved")
	}
	cs := m.cases.list()
	if len(cs) != 1 {
		t.Fatalf("cases: %+v", cs)
	}
	rep, err := m.cases.load(cs[0].ID)
	if err != nil || !rep.Interrupted || len(rep.Findings) != 3 || rep.Integrity == nil {
		t.Fatalf("err=%v rep=%+v", err, rep)
	}
}
