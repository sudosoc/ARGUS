// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package history

import (
	"testing"
	"time"
)

func TestThinReadingIsNotAChange(t *testing.T) {
	s := Open(t.TempDir() + "/h.json")
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	full := Snapshot{At: t0, Name: "Rana Adel", Bio: "engineer in Cairo", Links: []string{"rana.example"}, Private: true}
	s.Observe("k", full)
	thin := Snapshot{At: t0.Add(time.Hour), Name: "Rana Adel"}
	if ch, _ := s.Observe("k", thin); len(ch) != 0 {
		t.Fatalf("thin reading reported %+v", ch)
	}
	full.At = t0.Add(2 * time.Hour)
	if ch, _ := s.Observe("k", full); len(ch) != 0 {
		t.Fatalf("full reading after a thin one reported %+v", ch)
	}
	edit := full
	edit.At = t0.Add(3 * time.Hour)
	edit.Bio = "engineer in Giza"
	if ch, _ := s.Observe("k", edit); len(ch) != 1 || ch[0].Field != "bio" {
		t.Fatalf("a real edit: %+v", ch)
	}
	pub := Snapshot{At: t0.Add(4 * time.Hour), Name: "Rana Adel"}
	pub2 := pub
	pub2.At = t0.Add(5 * time.Hour)
	pub2.Private = true
	s.Observe("p", pub)
	if ch, _ := s.Observe("p", pub2); len(ch) != 1 || ch[0].Field != "visibility" {
		t.Fatalf("went private: %+v", ch)
	}
}
