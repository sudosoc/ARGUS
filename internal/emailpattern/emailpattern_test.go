// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package emailpattern

import "testing"

func TestInferFindsThePatternAndAppliesIt(t *testing.T) {
	emails := []string{"layla.hassan@acme.example", "omar.said@acme.example", "info@acme.example", "x@other.example"}
	names := []string{"Layla Amr Hassan", "Omar Said", "Someone Else"}
	r, ok := Infer("Acme.example", emails, names)
	if !ok || r.Pattern != "first.last" || r.Matched != 2 || r.Tried != 3 || len(r.Examples) != 2 {
		t.Fatalf("%+v %v", r, ok)
	}
	if a, ok := Apply(r.Pattern, "acme.example", "Nour Élie Khaled"); !ok || a != "nour.khaled@acme.example" {
		t.Fatalf("%q %v", a, ok)
	}
}

func TestAmbiguousShortNamesPreferTheCommonerPattern(t *testing.T) {
	// "ann.lee" matches first.last only; "annlee" matches firstlast only; the larger group wins.
	r, ok := Infer("a.example", []string{"ann.lee@a.example", "bob.ray@a.example", "cy.fox@a.example", "dee.kim@a.example"}, []string{"Ann Lee", "Bob Ray", "Cy Fox"})
	if !ok || r.Pattern != "first.last" || r.Matched != 3 {
		t.Fatalf("%+v", r)
	}
	if _, ok := Infer("a.example", []string{"info@a.example"}, []string{"Ann Lee"}); ok {
		t.Fatal("no name matches: nothing to say")
	}
	if _, _, ok := Split("Madonna"); ok {
		t.Fatal("a single word has no first and last name")
	}
}

func TestAddressCountsOnceAndBestPatternWins(t *testing.T) {
	emails := []string{"lhassan@acme.example", "omar.said@acme.example", "mona.adel@acme.example"}
	names := []string{"Layla Hassan", "Lina Hassan", "L. Hassan", "Omar Said", "Mona Adel"}
	for i := 0; i < 20; i++ { // map order must not matter
		r, ok := Infer("acme.example", emails, names)
		if !ok || r.Pattern != "first.last" || r.Matched != 2 || r.Tried != 3 {
			t.Fatalf("%+v %v", r, ok)
		}
	}
	if a, ok := Apply("first.last", "acme.example", "Nour Khaled"); !ok || a != "nour.khaled@acme.example" {
		t.Errorf("apply: %q", a)
	}
}

func TestNonLatinNameBuildsNoAddress(t *testing.T) {
	if a, ok := Apply("flast", "acme.example", "سيف السيد"); ok {
		t.Errorf("built %q from an Arabic name", a)
	}
}
