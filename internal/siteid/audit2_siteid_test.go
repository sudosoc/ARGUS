// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package siteid

import "testing"

func TestBaseName(t *testing.T) {
	for in, want := range map[string]string{
		"Peoople (Star)": "Peoople", "Peoople (Creator)": "Peoople", "GitHub": "GitHub", "A (b) (c)": "A",
	} {
		if got := BaseName(in); got != want {
			t.Errorf("BaseName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestRegistrableHost(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.Example.com/x":      "example.com",
		"https://a.b.example.com":        "example.com",
		"https://shop.example.co.uk/u/1": "example.co.uk",
		"https://alice.carrd.co/":        "carrd.co",
		"https://alice.dev.to/":          "dev.to", // dev.to is an ordinary two-label site
		"https://user.fly.dev/":          "fly.dev",
	} {
		if got := RegistrableHost(in); got != want {
			t.Errorf("RegistrableHost(%q)=%q want %q", in, got, want)
		}
	}
}

func TestFamilySameAccountDifferentDefinitions(t *testing.T) {
	a := Family("Peoople (Star)", "https://www.peoople.app/Bob", "Bob")
	b := Family("Peoople (Creator)", "https://peoople.app/bob", "bob")
	if a != b {
		t.Fatalf("%q != %q", a, b)
	}
	if Family("Peoople", "https://peoople.app/bob", "alice") == a {
		t.Fatal("a different user must differ")
	}
}
