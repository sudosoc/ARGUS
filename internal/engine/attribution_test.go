// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// A page that exists is not thereby the subject's: a person-implying finding gets the score of the resolved person that contains
// its record, and no attribution at all when none does.
func TestAttributionIsSeparateFromExistence(t *testing.T) {
	rep := &models.Report{
		Target: models.Target{Username: "sudosoc", FullName: "Seif Alsayed"},
		Findings: []models.Finding{
			{Module: "profilecard", Source: "GitHub profile card", Status: models.StatusFound, Confidence: 0.95, URL: "https://github.com/sudosoc",
				Record: &models.Record{Platform: "GitHub", Name: "Seif Alsayed", Self: true, Usernames: []string{"github:sudosoc"}}},
			{Module: "social", Source: "Pikabu", Category: "forum", Status: models.StatusFound, Confidence: 0.95, URL: "https://pikabu.ru/@sudosoc"},
			{Module: "domain", Source: "DNS", Status: models.StatusFound, Confidence: 0.99, URL: "https://example.org"},
		},
	}
	e := &Engine{}
	e.identityStage(rep)
	e.attributionStage(rep)
	gh, pik, dns := rep.Findings[0], rep.Findings[1], rep.Findings[2]
	if gh.Attribution == nil || *gh.Attribution <= 0 || *gh.Attribution > 1 {
		t.Errorf("a resolved person's own account lost its attribution: %v", gh.Attribution)
	}
	if gh.Confidence != 0.95 {
		t.Errorf("existence confidence must be untouched: %v", gh.Confidence)
	}
	if pik.Attribution != nil {
		t.Errorf("a bare hit on another site is not attributed to the subject: %v", *pik.Attribution)
	}
	if dns.Attribution != nil {
		t.Errorf("an infrastructure finding implies no person: %v", *dns.Attribution)
	}
}
