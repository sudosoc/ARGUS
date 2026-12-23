// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import "testing"

func TestSameDigits(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"+20 100 123 4567", "0100-123-4567", true},
		{"+20 100 123 4567", "+20 100 123 4568", false},
		{"12345", "12345", true},
		{"12345", "012345", false},
		{"n/a", "unknown", false}, // no digit at all is not a match
		{"", "", false},
	} {
		if got := sameDigits(c.a, c.b); got != c.want {
			t.Errorf("sameDigits(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestSubset(t *testing.T) {
	if !subset(nil, []string{"a"}) || !subset([]string{"a"}, []string{"b", "a"}) || subset([]string{"a", "c"}, []string{"a", "b"}) {
		t.Fatal("subset")
	}
}
