// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package history keeps, on this machine only, what each public profile looked like the last times ARGUS read it, so a
// later reading can say what changed: a new name, a rewritten bio, a different picture, a link added or removed, a profile
// that went private. It is a small JSON file; it can be switched off (ARGUS_NO_HISTORY=1) or deleted at any time.
package history

import (
	"encoding/json"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Snapshot is one reading of one profile.
type Snapshot struct {
	At        time.Time         `json:"at"`
	Name      string            `json:"name,omitempty"`
	Bio       string            `json:"bio,omitempty"`
	PhotoHash string            `json:"photo_hash,omitempty"` // perceptual hash (hex) of the profile picture, when it was downloaded
	Links     []string          `json:"links,omitempty"`      // normalised, sorted
	Numbers   map[string]string `json:"numbers,omitempty"`
	Private   bool              `json:"private,omitempty"`
}

const (
	maxPerAccount = 30
	maxAccounts   = 5000
	// minGap stops two readings in the same run (or a quick re-run) from counting as history.
	minGap = 5 * time.Minute
)

// Store is the file of snapshots.
type Store struct {
	mu   sync.Mutex
	path string
	data map[string][]Snapshot
}

// DefaultPath is where the file lives unless ARGUS_HISTORY names another: <user config>/argus/profile-history.json.
func DefaultPath() string {
	if os.Getenv("ARGUS_NO_HISTORY") == "1" {
		return ""
	}
	if p := os.Getenv("ARGUS_HISTORY"); p != "" {
		return p
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "argus", "profile-history.json")
	}
	return ""
}

// Open loads the file (a missing or damaged file is an empty history). An empty path gives a store that remembers nothing.
func Open(path string) *Store {
	s := &Store{path: path, data: map[string][]Snapshot{}}
	if path == "" {
		return s
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.data)
	}
	if s.data == nil {
		s.data = map[string][]Snapshot{}
	}
	return s
}

// Observe compares snap with the latest earlier reading of key, records snap, and returns what changed and how many
// earlier readings there are.
func (s *Store) Observe(key string, snap Snapshot) (changes []models.Change, earlier int) {
	if s == nil {
		return nil, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.data[key]
	var prev *Snapshot
	for i := len(list) - 1; i >= 0; i-- {
		if snap.At.Sub(list[i].At) >= minGap {
			prev = &list[i]
			break
		}
	}
	earlier = len(list)
	if prev != nil {
		changes = Diff(*prev, snap)
	}
	if prev != nil {
		snap = carry(*prev, snap)
	}
	if s.path == "" {
		return changes, earlier
	}
	// keep the reading when it differs from the last one, or when the last one is older than a day
	if len(list) == 0 || len(changes) > 0 || snap.At.Sub(list[len(list)-1].At) > 24*time.Hour {
		list = append(list, snap)
		if len(list) > maxPerAccount {
			list = list[len(list)-maxPerAccount:]
		}
		s.data[key] = list
		if len(s.data) > maxAccounts { // forget the oldest accounts
			type kv struct {
				k string
				t time.Time
			}
			var all []kv
			for k, v := range s.data {
				all = append(all, kv{k, v[len(v)-1].At})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].t.Before(all[j].t) })
			for _, x := range all[:len(all)-maxAccounts] {
				delete(s.data, x.k)
			}
		}
	}
	return changes, earlier
}

// carry fills what the new reading did not return with the value of the earlier one, so a thin reading does not become the
// baseline against which the next full reading looks like a change.
func carry(prev, snap Snapshot) Snapshot {
	if snap.Name == "" {
		snap.Name = prev.Name
	}
	if snap.Bio == "" {
		snap.Bio = prev.Bio
	}
	if snap.PhotoHash == "" {
		snap.PhotoHash = prev.PhotoHash
	}
	if len(snap.Links) == 0 {
		snap.Links = prev.Links
	}
	if len(snap.Numbers) == 0 {
		snap.Numbers = prev.Numbers
	}
	return snap
}

// Save writes the file (mode 0600, atomically).
func (s *Store) Save() error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Diff lists what differs between two readings.
func Diff(old, now Snapshot) []models.Change {
	from, to := old.At.UTC().Format("2006-01-02"), now.At.UTC().Format("2006-01-02")
	var out []models.Change
	add := func(field, o, n string) {
		out = append(out, models.Change{Field: field, Old: clip(o), New: clip(n), From: from, To: to})
	}
	if old.Name != "" && now.Name != "" && old.Name != now.Name {
		add("name", old.Name, now.Name)
	}
	// Absence is not a fact: a reading from a collector that did not return the bio or the links (or from a walled page) says
	// nothing about whether they were removed, so only a changed, non-empty value counts.
	if old.Bio != now.Bio && old.Bio != "" && now.Bio != "" && squash(old.Bio) != squash(now.Bio) {
		add("bio", old.Bio, now.Bio)
	}
	if old.PhotoHash != "" && now.PhotoHash != "" {
		a, e1 := strconv.ParseUint(old.PhotoHash, 16, 64)
		b, e2 := strconv.ParseUint(now.PhotoHash, 16, 64)
		if e1 == nil && e2 == nil && bits.OnesCount64(a^b) > 10 { // a re-encoded copy of the same picture differs by only a few bits
			add("photo", "the earlier picture", "a different picture")
		}
	}
	added, removed := setDiff(old.Links, now.Links)
	if len(old.Links) == 0 || len(now.Links) == 0 { // an empty list is "not read", not "all removed" (or "all added")
		added, removed = nil, nil
	}
	if len(added) > 0 || len(removed) > 0 {
		add("links", "removed: "+strings.Join(removed, ", "), "added: "+strings.Join(added, ", "))
	}
	// Private=false is also what a reading that did not state visibility looks like, so only public -> private is reported.
	if !old.Private && now.Private {
		add("visibility", "public", "private")
	}
	return out
}

func setDiff(old, now []string) (added, removed []string) {
	o, n := map[string]bool{}, map[string]bool{}
	for _, x := range old {
		o[x] = true
	}
	for _, x := range now {
		n[x] = true
		if !o[x] {
			added = append(added, x)
		}
	}
	for _, x := range old {
		if !n[x] {
			removed = append(removed, x)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return
}

func squash(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func clip(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
