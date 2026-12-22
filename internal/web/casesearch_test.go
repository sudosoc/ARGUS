// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/demo"
	"github.com/sudosoc/argus/internal/models"
)

func TestSearchAcrossSavedCases(t *testing.T) {
	cs := &caseStore{dir: t.TempDir()}
	a := demo.Report()
	cs.save(a)
	b := &models.Report{StartedAt: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Target: models.Target{Username: "other"}, Notes: map[string]string{"x": "Met the Demo_Person handle on a forum"}}
	cs.save(b)
	hits := cs.search("demo_person")
	cases := map[string]bool{}
	for _, h := range hits {
		cases[h.Case] = true
		if !strings.Contains(strings.ToLower(h.Snippet), "demo_person") {
			t.Fatalf("snippet lacks the match: %+v", h)
		}
	}
	if len(cases) != 2 {
		t.Fatalf("both cases should match: %+v", hits)
	}
	if hits[0].At < hits[len(hits)-1].At {
		t.Fatal("newest case first")
	}
	if len(cs.search("de")) != 0 || len(cs.search("zzzzzz")) != 0 {
		t.Fatal("short or absent text must give nothing")
	}
}

// The list index is reused while a file is unchanged, refreshed when it changes, and drops deleted cases.
func TestCaseIndexInvalidation(t *testing.T) {
	cs := &caseStore{dir: t.TempDir()}
	rep := &models.Report{StartedAt: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Target: models.Target{Username: "first"}}
	id := cs.save(rep)
	l1 := cs.list()
	if len(l1) != 1 || l1[0].Title != "first" || l1[0].Size == 0 {
		t.Fatalf("list: %+v", l1)
	}
	path := filepath.Join(cs.dir, id+".json")
	// Corrupt the file but keep size and mtime: the cached row must still be served (no re-read).
	st, _ := os.Stat(path)
	data, _ := os.ReadFile(path)
	bad := []byte(strings.Repeat("x", len(data)))
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(path, st.ModTime(), st.ModTime())
	if l := cs.list(); len(l) != 1 || l[0].Title != "first" {
		t.Fatalf("unchanged mtime and size should be served from the index: %+v", l)
	}
	// A real rewrite (new size) is picked up.
	rep.Target.Username = "second-name"
	cs.update(id, rep)
	if l := cs.list(); len(l) != 1 || l[0].Title != "second-name" {
		t.Fatalf("changed file should be re-read: %+v", l)
	}
	if err := cs.remove(id); err != nil {
		t.Fatal(err)
	}
	if l := cs.list(); len(l) != 0 {
		t.Fatalf("deleted case should vanish: %+v", l)
	}
	cs.mu.Lock()
	n := len(cs.index)
	cs.mu.Unlock()
	if n != 0 {
		t.Fatalf("index should be pruned, has %d", n)
	}
}

func TestSnippetSurvivesCaseFoldingThatChangesLength(t *testing.T) {
	text := "Ⱥ" + strings.Repeat("x", 30) + " needle here"
	got, ok := snippet(text, "needle")
	if !ok || !strings.Contains(got, "needle") {
		t.Fatalf("snippet = %q, %v", got, ok)
	}
}
