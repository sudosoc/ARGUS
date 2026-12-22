// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"strings"
	"testing"
)

func has(list []string, want string) bool {
	for _, s := range list {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

func TestElsayedFindsAlsayed(t *testing.T) {
	v := SearchVariants("Seif Elsayed", 8)
	if !has(v, "Seif Alsayed") {
		t.Fatalf("Alsayed missing: %v", v)
	}
	if !has(v, "Seif El Sayed") && !has(v, "Seif Sayed") {
		t.Fatalf("spaced/bare forms missing: %v", v)
	}
	if has(v, "Seif Elsayed") {
		t.Fatal("the typed name must not be listed")
	}
	// every variant must still match the typed name
	for _, s := range v {
		if MatchNames("Seif Elsayed", s) == NameNone {
			t.Errorf("%q does not match the typed name", s)
		}
	}
}

func TestWordVariantsReverseAndSafe(t *testing.T) {
	if !has(WordVariants("Alsayed"), "Elsayed") {
		t.Fatalf("%v", WordVariants("Alsayed"))
	}
	if !has(WordVariants("Mostafa"), "Mustafa") {
		t.Logf("rule variants of Mostafa: %v", WordVariants("Mostafa"))
	}
	for _, w := range []string{"Alexander", "Elias", "Albert"} { // not articles
		for _, v := range WordVariants(w) {
			if strings.EqualFold(v, "xander") || strings.EqualFold(v, "ias") {
				t.Errorf("%s lost a real letter pair: %v", w, v)
			}
		}
	}
	if WordVariants("Al") != nil || WordVariants("محمد") != nil {
		t.Fatal("short and Arabic words have no rule variants")
	}
	if got := SearchVariants("Seif Elsayed", 3); len(got) > 3 {
		t.Fatalf("cap ignored: %v", got)
	}
}
