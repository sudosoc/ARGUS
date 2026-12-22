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

func TestSearchVariantsCoverTheSpacedAndJoinedForms(t *testing.T) {
	for _, typed := range []string{"Seif El Sayed", "Seif El-Sayed", "Seif Elsayed", "Seif Alsayed"} {
		v := SearchVariants(typed, 3)
		if !(has(v, "Seif Elsayed") || has(v, "Seif Alsayed")) || !has(v, "Seif Alsayed") && !has(v, "Seif Elsayed") {
			t.Errorf("%q: %v", typed, v)
		}
	}
	if v := SearchVariants("Seif Elsayed", 1); len(v) != 1 || v[0] != "Seif Alsayed" {
		t.Errorf("first variant of Seif Elsayed: %v", v)
	}
	if v := SearchVariants("Mohamed Elsayed", 1); len(v) != 1 || v[0] != "Mohamed Alsayed" {
		t.Errorf("first variant of Mohamed Elsayed: %v", v)
	}
	for _, name := range []string{"سيف السيد", "أحمد المصري", "عبد الرحمن محمد", "كريم خليل", "Mohamed Salah", "Omar Al Harbi"} {
		for _, v := range SearchVariants(name, 6) {
			if isArabic(v) && strings.IndexFunc(v, func(r rune) bool { return r < 0x600 && r > 0x40 }) >= 0 {
				t.Errorf("%q gives the mixed-script spelling %q", name, v)
			}
		}
	}
	if v := SearchVariants("Dr. Seif Elsayed", 2); has(v, "Dr. Seif Alsayed") || !has(v, "Seif Alsayed") {
		t.Errorf("titles are not part of the name: %v", v)
	}
}

func TestMatchNamesSpellingTable(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want NameMatch
	}{
		{"Seif Elsayed", "Seif Alsayed", NameStrong}, {"Seif El Sayed", "Seif Elsayed", NameStrong}, {"Seif El-Sayed", "Seif Alsayed", NameStrong},
		{"Mahmoud Abd El Rahman", "Mahmoud Abdelrahman", NameStrong}, {"Abd El-Rahman Ali", "Abdulrahman Ali", NameStrong},
		{"Abd El-Rahman Ali", "عبد الرحمن علي", NameStrong}, {"Ali Abou Zeid", "Ali Abu Zeid", NameStrong},
		{"Khalid bin Fahd Alharbi", "Khalid Fahd Alharbi", NameStrong}, {"Ahmed Salah El Din", "Ahmed Salaheldin", NameStrong},
		{"Ahmed Noureldin", "احمد نور الدين", NameStrong}, {"Dr. Ahmed Samir", "Ahmed Samir", NameStrong},
		{"Youssef Khaled", "Yusuf Khalid", NameStrong}, {"سيف السيد", "Seif Elsayed", NameStrong}, {"كريم خليل", "Karim Khalil", NameStrong},
		{"أحمد العتيبي", "Ahmed Alotaibi", NameStrong}, {"محمد الحربي", "Mohamed Alharbi", NameStrong},
		{"Omar K. Elsayed", "Omar Khaled Elsayed", NameStrong}, {"Alexandra White", "Alex White", NameStrong},
		// different people must not be called the same name (a weak match is only a hint)
		{"Joan Smith", "Jean Smith", NameNone}, {"Mary Lane", "Mario Luna", NameNone}, {"Dana Reed", "Dean Rudy", NameNone},
		{"Rashad Hamed", "Rashid Hamid", NamePartial}, {"Nada Hassan", "Nadia Hassan", NameNone},
		{"Mark Aldridge", "Mark Eldridge", NamePartial}, {"John Alford", "John Ford", NameNone}, {"Albert Stone", "Elbert Stone", NamePartial},
		{"Khaled Elsayed", "Omar Khaled Mahmoud Elsayed", NamePartial}, {"Omar K. Elsayed", "Omar Mahmoud Elsayed", NameNone},
		{"Dr. Ahmed", "Dr. Mona Ahmed", NamePartial}, {"Al Gore", "Al Gore", NameStrong},
	} {
		got, rev := MatchNames(c.a, c.b), MatchNames(c.b, c.a)
		if got != c.want || rev != c.want {
			t.Errorf("MatchNames(%q,%q) = %v / reversed %v, want %v", c.a, c.b, got, rev, c.want)
		}
	}
}

func TestHandlePartsAndNameWords(t *testing.T) {
	for in, want := range map[string]string{
		"Abdel Rahman Ali": "abdelrahman ali", "Ahmed Abdel Rahman": "ahmed abdelrahman", "Omar El Sayed": "omar elsayed", "Ali Abu Zeid": "ali abuzeid",
		"Ahmed Salah El Din": "ahmed salaheldin", "Omar Elsayed, PhD": "omar elsayed", "José García": "jose garcia", "Dr. Seif Alsayed": "seif alsayed",
		"Łukasz Żak": "lukasz zak", "وليد حازم": "waleed hazem",
	} {
		if got := strings.Join(HandleParts(in), " "); got != want {
			t.Errorf("HandleParts(%q) = %q want %q", in, got, want)
		}
	}
	if HandleParts("سيف السيد") == nil {
		t.Error("seif / elsayed are in the dictionary now")
	}
	if NameWords("El Sayed") != 1 || NameWords("Omar El Sayed") != 2 || NameWords("Dr. Seif") != 1 {
		t.Error("NameWords")
	}
}
