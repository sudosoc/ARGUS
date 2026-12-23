// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pagecheck

import "testing"

func TestBioWordsDoNotRejectAPersonsPage(t *testing.T) {
	for _, d := range []string{"Singer. New album coming soon", "I help you grow your business"} {
		doc := `<title>Layla Hassan (@lhassan) • Instagram photos and videos</title><meta name="description" content="` + d + `">`
		if r := Page(doc, "Instagram"); r != OK {
			t.Errorf("%q rejected as %v", d, r)
		}
	}
	if r := Page(`<title>Welcome</title><meta name="description" content="Coming soon">`, "Example"); r == OK {
		t.Error("a real parked page must stay rejected")
	}
}

func TestNameForTitles(t *testing.T) {
	cases := map[string]string{
		"Kicki Berg - Photographer | Kick": "Kicki Berg - Photographer",
		"Page Turner":                      "Page Turner",
		"Best Amoah":                       "Best Amoah",
		"About - Linktree":                 "",
		"Sign Up":                          "",
		"Layla Hassan (lhassan) - Profile | Pinterest": "Layla Hassan",
	}
	for in, want := range cases {
		site := "Kick"
		if want == "Layla Hassan" {
			site = "Pinterest"
		} else if in == "About - Linktree" {
			site = "Linktree"
		}
		got := NameFor(in, site, "lhassan")
		if in == "Kicki Berg - Photographer | Kick" {
			if got == "Photographer" || got == "" {
				t.Errorf("%q -> %q", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

func TestAffiliationBioIsNotAnOrganisation(t *testing.T) {
	for _, b := range []string{"Nurse at Cairo University", "Product Manager at Acme Inc", "Head of growth @ Acme Inc", "Accountant at Smith Ltd", "Physics, Cairo University", "Journalist, Daily Press", "Assistant coach, Leeds Football Club"} {
		if ok, _ := Organisation("Jane Roe", b, nil); ok {
			t.Errorf("%q taken for an organisation", b)
		}
	}
	if ok, _ := Organisation("Chess Club", "Rhodes University's Computer Science and Information Systems Society", nil); !ok {
		t.Error("a society page must stay an organisation")
	}
}
