// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import "testing"

func TestStatsFromDetails(t *testing.T) {
	d := map[string]string{"followers": "1,234", "public repos": "21", "long videos": "3", "posts": "n/a", "audience": "56 members, 3 online", "numeric id": "99"}
	s := StatsFromDetails(d)
	if s["followers"] != "1,234" || s["repos"] != "21" || s["long_videos"] != "3" || s["audience"] != "56 members, 3 online" {
		t.Errorf("%v", s)
	}
	if _, ok := s["posts"]; ok {
		t.Error("a value that is not a count is not a stat")
	}
	if len(s) != 4 {
		t.Errorf("only account numbers: %v", s)
	}
	if StatKeyOf("Stars received") != "stars" || StatKeyOf("items copied") != "" {
		t.Error("StatKeyOf")
	}
}

func TestMergeStatsPrefersExact(t *testing.T) {
	m := MergeStats(nil, map[string]string{"followers": "1.2K", "posts": "3"})
	m = MergeStats(m, map[string]string{"followers": "1234", "posts": "4", "following": "x"})
	if m["followers"] != "1234" || m["posts"] != "3" || m["following"] != "" {
		t.Errorf("%v", m)
	}
}
