// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sensitive

import "testing"

func TestMatchProtected(t *testing.T) {
	for _, s := range []string{
		"Proud Muslim and father of two", "Devout Christian, pastor at heart", "Jewish heritage", "praise the Lord",
		"Living with cancer, sharing my journey", "mental health advocate", "type 1 diabetic", "diagnosed with ADHD",
		"r/atheism", "r/lgbt", "Gay rights", "proud lesbian", "LGBTQ+ ally", "non-binary writer", "she/her",
		"Democrat, vote for change", "Conservative party member", "left-wing activist", "trade union rep", "MAGA",
		"مسلم وأفتخر", "في المسجد كل جمعة", "حزب الوفد", "ناشط سياسي", "مصاب بالسرطان", "الكنيسة", "مثلي",
	} {
		if !Is(s) {
			t.Errorf("should be withheld: %q", s)
		}
	}
}

func TestMatchHarmless(t *testing.T) {
	for _, s := range []string{
		"Go, Python, security", "Security engineer at Hassan Labs", "Cairo, Egypt", "Liberal arts college",
		"keystroke dynamics", "Chronicle of events", "Digital forensics and incident response", "open source maintainer",
		"Godot game engine", "Christchurch", "Labor market economics", "PhD candidate", "progressive web apps", "نائب مدير الشركة",
		"عمل في البنك القومي", "مهندس أمن معلومات", "Trumpet player",
	} {
		if Is(s) {
			t.Errorf("should be kept: %q (%v)", s, Match(s))
		}
	}
}

func TestKeepAndScrub(t *testing.T) {
	kept, n := Keep([]string{"Go", "Islamic studies", "Python", "politics"})
	if len(kept) != 2 || n != 2 {
		t.Fatalf("kept=%v n=%d", kept, n)
	}
	type inner struct{ Note string }
	v := struct {
		A string
		B []string
		C *inner
		D map[string]string
		e string
	}{A: "fine", B: []string{"Go", "queer rights"}, C: &inner{Note: "prays daily"}, D: map[string]string{"k": "voted for the party", "j": "ok"}, e: "private"}
	if got := Scrub(&v); got != 3 {
		t.Fatalf("scrubbed %d, want 3: %+v", got, v)
	}
	if v.B[1] != Withheld || v.C.Note != Withheld || v.D["k"] != Withheld || v.A != "fine" || v.D["j"] != "ok" || v.B[0] != "Go" {
		t.Fatalf("unexpected %+v", v)
	}
}

func TestScrubMapOfInterfaceAndStruct(t *testing.T) {
	type inner struct{ Text string }
	probe := "he is a devout muslim"
	if !Is(probe) {
		t.Skip("probe not in word list")
	}
	v := struct {
		A map[string]any
		B map[string]inner
	}{A: map[string]any{"x": probe}, B: map[string]inner{"y": {Text: probe}}}
	if n := Scrub(&v); n != 2 || v.A["x"] == probe || v.B["y"].Text == probe {
		t.Fatalf("not scrubbed: n=%d %+v", n, v)
	}
}

func TestArabicPluralsArticlesAndPhrases(t *testing.T) {
	for _, s := range []string{"مسلمون", "مسلمين", "المسلمين", "للمسلمين", "مسلمات", "مسيحيين", "مساجد", "كنائس", "يهود", "ملحدين", "شيعة", "إسلامية",
		"مرضى", "سرطانات", "مدمنين", "الصحة النفسية", "الحالة الصحية", "مثليون", "متحول جنسيا", "الميول الجنسية", "سياسيين", "نشطاء", "ثوار", "كرسي متحرك",
		"Jews", "the churches", "hijabi", "trans woman", "liberalism", "conservatism", "protesting", "shi'a"} {
		if !Is(s) {
			t.Errorf("should be withheld: %q", s)
		}
	}
}

func TestHarmlessPlacesAndWords(t *testing.T) {
	for _, s := range []string{"Islamabad, Pakistan", "Christiansand", "Prayagraj", "Christiansen", "Baptista", "Jean-Baptiste", "Hindustan Times", "Activision",
		"حامل شهادة هندسة", "فورم التسجيل", "مرشح لوظيفة", "living with my family", "my new book came out"} {
		if Is(s) {
			t.Errorf("should be kept: %q (%v)", s, Match(s))
		}
	}
	for _, s := range []string{"أنا حامل", "مرشح للانتخابات", "living with cancer", "she came out as gay"} {
		if !Is(s) {
			t.Errorf("should be withheld: %q", s)
		}
	}
}

func TestIsTagJoinedWords(t *testing.T) {
	for _, s := range []string{"proudmuslim", "mentalhealth", "gaypride", "مسلمون", "grindr.com", "ProudChristian", "trans"} {
		if !IsTag(s) {
			t.Errorf("tag should be withheld: %q", s)
		}
	}
	for _, s := range []string{"dfir", "osint", "golang", "islamabad", "essexdev", "github.com"} {
		if IsTag(s) {
			t.Errorf("tag should be kept: %q", s)
		}
	}
}

func TestScrubKeepsOwnNames(t *testing.T) {
	v := struct{ Head, Other string }{Head: "Islam Ahmed, security engineer", Other: "Islam Ahmed is a devout Muslim"}
	if n := Scrub(&v, "Islam Ahmed"); n != 1 || v.Head != "Islam Ahmed, security engineer" || v.Other != Withheld {
		t.Fatalf("n=%d %+v", n, v)
	}
	w := struct{ H string }{H: "Labour party activist"}
	Scrub(&w, "Islam Ahmed")
	if w.H != Withheld {
		t.Fatal("text around the name must still be judged")
	}
}

func TestSiteKindIgnoresInsideOfWords(t *testing.T) {
	for _, s := range []string{"nowhere.example", "essexdev", "partyboy", "healthy_sam", "camsmith"} {
		if k := SiteKind(s); k != "" {
			t.Errorf("%q: kind %q", s, k)
		}
	}
	for s, want := range map[string]string{"sex.example": "adult", "Truth Social": "political", "ChristianForums": "religion", "PlanetRomeo": "orientation", "grindr.com": "dating"} {
		if k := SiteKind(s); k != want {
			t.Errorf("%q: %q want %q", s, k, want)
		}
	}
}
