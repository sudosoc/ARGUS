// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pagecheck

import "testing"

func TestOrganisationPages(t *testing.T) {
	// the Facebook page from the run: a society, bio is a noun phrase, audience shown as a count
	ok, why := Organisation("RU SudoSoc", "Rhodes University's Computer Science and Information Systems Society", map[string]string{"followers": "920"})
	if !ok || why == "" {
		t.Fatalf("society page not recognised: %v %q", ok, why)
	}
	for _, c := range []struct{ name, bio string }{
		{"Chess Club", ""}, {"Acme Press", "Official page of Acme Press"}, {"Cape Town Devs", "Page for the Cape Town developer community"},
	} {
		if ok, _ := Organisation(c.name, c.bio, nil); !ok {
			t.Errorf("%q / %q should be an organisation", c.name, c.bio)
		}
	}
}

// A person whose bio mentions a university, a society or a company is a person.
func TestPeopleWhoMentionInstitutionsAreKept(t *testing.T) {
	for _, bio := range []string{
		"Computer science student at Rhodes University",
		"I run the chess club at my university",
		"Software engineer. Previously at Acme Inc",
		"PhD researcher, Rhodes University",
		"Seif | CS student, Rhodes University",
		"",
	} {
		if ok, why := Organisation("Seif Alsayed", bio, map[string]string{"followers": "920"}); ok {
			t.Errorf("person dropped: %q (%s)", bio, why)
		}
	}
	// a follower count alone never makes an organisation
	if ok, _ := Organisation("Sam Lee", "Photographer and traveller", map[string]string{"followers": "920"}); ok {
		t.Error("an audience count decided alone")
	}
}
