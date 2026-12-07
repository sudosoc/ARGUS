// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// A GitHub account with no display name: the profile finding has no name, the fallback finding supplies one for the same account.
func TestNameFallbackFindingJoinsTheSameAccount(t *testing.T) {
	prof := models.Finding{Module: "profiles", Category: "profile", Status: models.StatusFound, Source: "GitHub profile", URL: "https://github.com/sam", Confidence: 0.95,
		Details: map[string]string{"followers": "1"}}
	fb := models.Finding{Module: "profiles", Category: "profile", Status: models.StatusFound, Source: "GitHub name (profile README)", URL: "https://github.com/sam", Confidence: 0.6,
		Details: map[string]string{"name": "Sam Lee", "name source": "profile README"}}
	res := ResolveFindings([]models.Finding{prof, fb}, models.Target{Username: "sam"}, nil)
	if len(res.Identities) != 1 {
		t.Fatalf("identities: %d", len(res.Identities))
	}
	id := res.Identities[0]
	if len(id.Names) == 0 || id.Names[0].Value != "Sam Lee" || id.Label == "Unnamed profile" {
		t.Errorf("label %q names %+v", id.Label, id.Names)
	}
}

func TestSamePlatformMergeReasonIsNotDuplicated(t *testing.T) {
	if got := pairWhy("GitHub", "GitHub", "share the github account sam", "agree"); got == "GitHub and GitHub share the github account sam" {
		t.Errorf("duplicated platform name: %q", got)
	}
	if got := pairWhy("GitHub", "Keybase", "share the github account sam", "agree"); got != "GitHub and Keybase share the github account sam" {
		t.Errorf("%q", got)
	}
}

func loadRun(t *testing.T, file string) []models.Finding {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var fs []models.Finding
	if err := json.Unmarshal(b, &fs); err != nil {
		t.Fatal(err)
	}
	return fs
}

// The real run `-u sudosoc`: GitHub (no display name, commits signed with the handle), a PayPal.Me page titled "Pay Seif Alsayed using
// PayPal.Me" and a Linktree card named "Seif". The best match must carry the self-reported full name, say where it came from, and the
// accounts must stay separate (a shared handle alone never merges them).
func TestSudosocRunBestMatchIsNamed(t *testing.T) {
	res := ResolveFindings(loadRun(t, "sudosoc_run.json"), models.Target{Username: "sudosoc"}, nil)
	var named *models.Identity
	for i := range res.Identities {
		if res.Identities[i].Records[0].Platform == "GitHub" {
			named = &res.Identities[i]
		}
	}
	if named == nil {
		t.Fatalf("no GitHub identity: %+v", res.Identities)
	}
	if !strings.HasPrefix(named.Label, "Seif Alsayed") {
		t.Fatalf("label %q names %+v", named.Label, named.Names)
	}
	n := named.Names[0]
	if n.Kind != "title" || !n.Self || !strings.Contains(n.Note, "PayPal.Me") || !strings.Contains(n.Note, "not merged") {
		t.Errorf("name fact %+v", n)
	}
	if len(res.Identities) < 3 {
		t.Errorf("accounts were merged on the handle: %d identities", len(res.Identities))
	}
	for _, id := range res.Identities {
		if len(id.Names) > 0 && id.Names[0].Value == "sudosoc" {
			t.Errorf("a handle led as a name: %+v", id.Names)
		}
	}
}

func TestNameOrderProfileThenTitleThenCommit(t *testing.T) {
	fs := []models.Finding{
		{Module: "footprint", Source: "Git commits authored by x", Status: models.StatusFound, URL: "https://github.com/sam", Details: map[string]string{"GitHub logins": "sam", "author names used": "Alex Kim"}},
		{Module: "profilecard", Source: "Site profile card", Status: models.StatusFound, URL: "https://github.com/sam",
			Record: &models.Record{Platform: "GitHub", URL: "https://github.com/sam", Name: "Pat Roe", NameKind: "title", Self: true, Usernames: []string{"github:sam"}}},
		{Module: "profiles", Source: "GitHub profile", Category: "profile", Status: models.StatusFound, URL: "https://github.com/sam", Confidence: 0.9, Details: map[string]string{"handle": "sam", "name": "Sam Lee"}},
	}
	res := ResolveFindings(fs, models.Target{Username: "sam"}, nil)
	if len(res.Identities) == 0 || res.Identities[0].Names[0].Value != "Sam Lee" {
		t.Fatalf("%+v", res.Identities)
	}
}

// A handle that a source shows as a name never leads and never becomes the label.
func TestHandleNeverLeadsAsAName(t *testing.T) {
	fs := []models.Finding{{Module: "profiles", Source: "GitHub profile", Category: "profile", Status: models.StatusFound, URL: "https://github.com/sudosoc",
		Details: map[string]string{"handle": "sudosoc", "name": "sudosoc"}}}
	res := ResolveFindings(fs, models.Target{Username: "sudosoc"}, nil)
	if res.Identities[0].Label != "Unnamed profile" {
		t.Errorf("label %q", res.Identities[0].Label)
	}
}

// A society's Facebook page is not a person; a student whose bio names the same university is.
func TestOrganisationPageIsNoPersonButAStudentIs(t *testing.T) {
	res := ResolveFindings(loadRun(t, "org_page.json"), models.Target{Username: "sudosoc"}, nil)
	for _, id := range res.Identities {
		for _, r := range id.Records {
			if r.Platform == "Facebook" {
				t.Errorf("the society page became a person: %+v", id)
			}
		}
	}
	found := false
	for _, id := range res.Identities {
		if len(id.Names) > 0 && id.Names[0].Value == "Seif Alsayed" {
			found = true
		}
	}
	if !found {
		t.Errorf("a person whose bio mentions a university was dropped: %+v", res.Identities)
	}
}
