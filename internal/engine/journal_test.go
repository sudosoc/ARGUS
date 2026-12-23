// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func journalEngine(t *testing.T, root string) (*Engine, *Journal) {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(Config{Workers: 4}, c)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		e.Register(&fake{name: name, can: func(models.Target) bool { return true },
			run: func(_ models.Target, emit func(models.Finding)) {
				for i := 0; i < 4; i++ {
					emit(models.Finding{Source: fmt.Sprintf("%s-%d", name, i), Category: "x", Status: models.StatusFound, Confidence: 0.9,
						Entities: []models.Entity{{Type: models.EntUsername, Value: fmt.Sprintf("%s%d", name, i)}}})
				}
			}})
	}
	j, err := OpenJournal(root, JournalMeta{ID: "scan1", Target: models.Target{Username: "layla_hassan"}})
	if err != nil {
		t.Fatal(err)
	}
	e.Journal = j
	return e, j
}

func sources(fs []models.Finding) []string {
	var s []string
	for _, f := range fs {
		s = append(s, f.Module+"/"+f.Source)
	}
	sort.Strings(s)
	return s
}

// A finished run's journal replays to exactly the findings the run kept.
func TestJournalReplayEqualsTheRun(t *testing.T) {
	root := t.TempDir()
	e, j := journalEngine(t, root)
	rep, err := e.Run(context.Background(), models.Target{Username: "layla_hassan"})
	if err != nil {
		t.Fatal(err)
	}
	j.Close(false)
	got, info, err := ReadJournal(filepath.Join(root, ".running", "scan1"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Findings != 12 || info.Finished != 3 || len(info.ModulesCut) != 0 || info.TornLines != 0 {
		t.Fatalf("%+v", info)
	}
	if a, b := sources(got.Findings), sources(rep.Findings); strings.Join(a, ",") != strings.Join(b, ",") {
		t.Fatalf("journal %v\nrun %v", a, b)
	}
	if !got.Interrupted || len(got.Skipped) == 0 || !strings.Contains(got.Skipped[len(got.Skipped)-1], "recovered") {
		t.Fatal("a recovered case must say it was interrupted")
	}
}

// Kill the run after every record: the journal cut there must read without error, keep every finding written before the cut,
// say which collectors were cut short, and salvage into a normal case.
func TestJournalKilledAfterEveryRecord(t *testing.T) {
	root := t.TempDir()
	e, j := journalEngine(t, root)
	if _, err := e.Run(context.Background(), models.Target{Username: "layla_hassan"}); err != nil {
		t.Fatal(err)
	}
	j.Close(false)
	dir := filepath.Join(root, ".running", "scan1")
	full, err := os.ReadFile(filepath.Join(dir, journalFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(full, []byte{'\n'})
	lines = lines[:len(lines)-1]
	prev := -1
	for cut := 0; cut <= len(lines); cut++ {
		for _, torn := range []bool{false, true} {
			part := bytes.Join(lines[:cut], nil)
			if torn && cut < len(lines) {
				part = append(append([]byte(nil), part...), lines[cut][:len(lines[cut])/2]...) // half of the next line, no newline
			}
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, journalFile), part, 0o600); err != nil {
				t.Fatal(err)
			}
			meta, _ := os.ReadFile(filepath.Join(dir, journalMeta))
			_ = os.WriteFile(filepath.Join(d, journalMeta), meta, 0o600)
			rep, info, err := ReadJournal(d)
			if err != nil {
				t.Fatalf("cut %d torn=%v: %v", cut, torn, err)
			}
			want := 0
			for _, l := range lines[:cut] {
				if bytes.Contains(l, []byte(`"k":"f"`)) {
					want++
				}
			}
			if len(rep.Findings) != want {
				t.Fatalf("cut %d torn=%v: %d findings, want %d", cut, torn, len(rep.Findings), want)
			}
			if torn && cut < len(lines) && info.TornLines != 1 {
				t.Fatalf("cut %d: torn line not noticed (%d)", cut, info.TornLines)
			}
			if want < prev {
				t.Fatalf("findings went backwards at cut %d", cut)
			}
			prev = want
			if info.Started-info.Finished != len(info.ModulesCut) {
				t.Fatalf("cut %d: %+v", cut, info)
			}
			for _, m := range rep.Modules {
				if m.Error != "" && !strings.Contains(m.Error, "interrupted") {
					t.Fatalf("module error %q", m.Error)
				}
			}
			if !torn && cut%5 == 0 {
				Salvage(rep) // must not panic and must give a checkable case
				if rep.Integrity == nil || rep.Integrity.Findings != want || !rep.Interrupted {
					t.Fatalf("salvage at cut %d: %+v", cut, rep.Integrity)
				}
			}
		}
	}
}

func TestJournalUnfinishedAndRetention(t *testing.T) {
	root := t.TempDir()
	_, j := journalEngine(t, root)
	if got := UnfinishedJournals(root, nil); len(got) != 0 {
		t.Fatalf("a journal with a fresh heartbeat is still running: %v", got)
	}
	j.Close(false)
	dir := filepath.Join(root, ".running", "scan1")
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(filepath.Join(dir, journalLive), old, old); err != nil {
		t.Fatal(err)
	}
	if got := UnfinishedJournals(root, nil); len(got) != 1 {
		t.Fatalf("an abandoned journal must be listed: %v", got)
	}
	if got := UnfinishedJournals(root, func(id string) bool { return id == "scan1" }); len(got) != 0 {
		t.Fatal("a journal of a scan this process is running is never salvaged")
	}
	ancient := time.Now().Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, journalLive), ancient, ancient)
	if got := UnfinishedJournals(root, nil); len(got) != 0 {
		t.Fatal("past the retention an old journal is deleted, not listed")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("old journal not removed")
	}
}

func TestJournalFilesArePrivateAndCloseRemoves(t *testing.T) {
	root := t.TempDir()
	_, j := journalEngine(t, root)
	dir := filepath.Join(root, ".running", "scan1")
	for _, f := range []string{journalFile, journalMeta} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, st, err)
		}
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode())
	}
	j.Close(true)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
	j.Kept(models.Finding{}) // after Close: ignored, no panic
	var nilJ *Journal
	nilJ.Kept(models.Finding{})
	nilJ.Done("x", "")
	nilJ.Close(true)
	if _, err := OpenJournal(root, JournalMeta{ID: "../evil"}); err == nil {
		t.Fatal("a path-like id must be refused")
	}
}

// The journal must not slow a run measurably: 3000 findings.
func BenchmarkJournalKept(b *testing.B) {
	root := b.TempDir()
	j, err := OpenJournal(root, JournalMeta{ID: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	f := models.Finding{Module: "social", Source: "github", URL: "https://github.com/layla", Category: "social", Status: models.StatusFound,
		Details: map[string]string{"name": "Layla", "bio": strings.Repeat("x", 200)}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		j.Kept(f)
	}
	j.Close(true)
}
