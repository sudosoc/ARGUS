// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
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
