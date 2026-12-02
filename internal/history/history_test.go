// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func snap(at time.Time, name, bio, hash string, links ...string) Snapshot {
	return Snapshot{At: at, Name: name, Bio: bio, PhotoHash: hash, Links: links}
}

func TestChangesBetweenReadings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.json")
	s := Open(path)
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if ch, n := s.Observe("instagram:l", snap(t0, "Layla H", "Security engineer", "ffff0000ffff0000", "layla.example")); len(ch) != 0 || n != 0 {
		t.Fatalf("first reading has no history: %v %d", ch, n)
	}
	// a picture re-encoded by the site (3 bits) is not a change
	ch, n := s.Observe("instagram:l", snap(t0.AddDate(0, 1, 0), "Layla Hassan", "Security  ENGINEER", "ffff0000ffff0007", "layla.example", "github.com/lhassan"))
	if n != 1 || len(ch) != 2 {
		t.Fatalf("expected a name change and a link change, got %+v (earlier %d)", ch, n)
	}
	got := map[string]string{}
	for _, c := range ch {
		got[c.Field] = c.New
		if c.From != "2026-01-01" || c.To != "2026-02-01" {
			t.Errorf("dates %+v", c)
		}
	}
	if got["name"] != "Layla Hassan" || got["links"] != "added: github.com/lhassan" {
		t.Errorf("%v", got)
	}
	ch, _ = s.Observe("instagram:l", snap(t0.AddDate(0, 2, 0), "Layla Hassan", "I now write about DFIR", "0000ffff0000ffff", "layla.example", "github.com/lhassan"))
	f := map[string]bool{}
	for _, c := range ch {
		f[c.Field] = true
	}
	if !f["bio"] || !f["photo"] || f["name"] {
		t.Errorf("a new bio and a different picture: %+v", ch)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("history file: %v %v", fi, err)
	}
	// a new process sees the same history
	s2 := Open(path)
	if _, n := s2.Observe("instagram:l", snap(t0.AddDate(0, 3, 0), "Layla Hassan", "I now write about DFIR", "0000ffff0000ffff", "layla.example", "github.com/lhassan")); n != 3 {
		t.Errorf("earlier readings after reload: %d", n)
	}
}

func TestSameRunIsNotHistoryAndOffStoreRemembersNothing(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "h.json"))
	t0 := time.Now()
	s.Observe("k", snap(t0, "A", "x", ""))
	if ch, _ := s.Observe("k", snap(t0.Add(time.Minute), "B", "y", "")); len(ch) != 0 {
		t.Errorf("two readings a minute apart are one run: %+v", ch)
	}
	off := Open("")
	off.Observe("k", snap(t0, "A", "x", ""))
	if ch, n := off.Observe("k", snap(t0.Add(time.Hour), "B", "y", "")); len(ch) != 0 || n != 0 {
		t.Errorf("a store with no file remembers nothing: %+v %d", ch, n)
	}
	if off.Save() != nil {
		t.Error("saving nothing is not an error")
	}
}

func TestVisibilityAndDamagedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h.json")
	os.WriteFile(p, []byte("{not json"), 0o600)
	s := Open(p)
	t0 := time.Now().AddDate(0, -1, 0)
	s.Observe("k", Snapshot{At: t0, Name: "A"})
	ch, _ := s.Observe("k", Snapshot{At: time.Now(), Name: "A", Private: true})
	if len(ch) != 1 || ch[0].Field != "visibility" || ch[0].New != "private" {
		t.Errorf("%+v", ch)
	}
}

func TestBounded(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "h.json"))
	t0 := time.Now().AddDate(-1, 0, 0)
	for i := 0; i < 80; i++ {
		s.Observe("k", Snapshot{At: t0.Add(time.Duration(i) * time.Hour), Bio: string(rune('a'+i%26)) + string(rune('a'+i/26))})
	}
	if n := len(s.data["k"]); n > maxPerAccount {
		t.Errorf("history grew to %d snapshots", n)
	}
}
