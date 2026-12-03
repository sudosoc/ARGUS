// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package demo builds a small, entirely fictional case for training and screenshots. Nothing in it describes a real person: the names,
// handles and pages are made up and use reserved example domains.
package demo

import (
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Report returns the demo case.
func Report() *models.Report {
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	r := &models.Report{
		Tool: "SUDOSOC ARGUS", Version: "demo", StartedAt: at, FinishedAt: at.Add(42 * time.Second),
		Target: models.Target{FullName: "Demo Person (fictional)", Username: "demo_person"},
		Notes:  map[string]string{"identity": "DEMO CASE: every name, account and page here is invented for training. Delete it from the case list when you no longer need it."},
		Findings: []models.Finding{
			{Module: "social", Source: "Example Code", Category: "social", URL: "https://code.example/demo_person", Status: models.StatusFound, Confidence: 0.9},
			{Module: "social", Source: "Example Blog", Category: "social", URL: "https://blog.example/@demo_person", Status: models.StatusFound, Confidence: 0.85},
			{Module: "profilecard", Source: "Example Code profile", Category: "profile", URL: "https://code.example/demo_person", Status: models.StatusFound, Confidence: 0.9},
		},
		Timeline: []models.TimelineEvent{
			{Date: "2021-05-03", Event: "Example Code account created", Source: "Example Code profile", URL: "https://code.example/demo_person"},
			{Date: "2023-09-12", Event: "Example Blog account created", Source: "Example Blog", URL: "https://blog.example/@demo_person"},
		},
		Accounts: []models.Account{
			{Key: "example code:demo_person", Platform: "Example Code", Handle: "demo_person", URL: "https://code.example/demo_person", Name: "Demo Person",
				Bio: "Writes about detection engineering. Blog: https://blog.example/@demo_person", Created: "2021-05-03",
				Links: []models.Link{{URL: "https://blog.example/@demo_person", Kind: "personal-site"}}},
			{Key: "example blog:demo_person", Platform: "Example Blog", Handle: "demo_person", URL: "https://blog.example/@demo_person", Name: "Demo Person",
				Bio: "Detection engineering notes. Code: https://code.example/demo_person", Created: "2023-09-12",
				Links: []models.Link{{URL: "https://code.example/demo_person", Kind: "personal-site"}}},
		},
		Correlations: []models.Correlation{{A: "example code:demo_person", B: "example blog:demo_person", Score: 0.95, Verdict: "likely",
			Signals: []models.CorrSignal{{Kind: "cross-reference", Weight: 0.95, Source: "each profile links to the other", Reason: "both profiles name the other, so the owner says they are one person"}}}},
		Posts: []models.Post{{Platform: "Example Blog", Handle: "demo_person", ID: "1", Kind: "post", Time: "2026-02-20T09:00:00Z", Text: "Notes on writing detections that survive log changes.", URL: "https://blog.example/@demo_person/1"}},
		Insights: &models.Insights{Brief: models.Brief{Headline: "Demo: two accounts that name each other", Level: "moderate",
			Paragraphs: []string{"This is a fictional case. Two accounts link to each other, which is the strongest kind of evidence that they belong to one person."},
			Strengths:  []string{"Both profiles link to each other"}, Concerns: []string{"Only two accounts; nothing independent confirms the name"}},
			Actions: []models.Action{{Priority: 70, Kind: "verify", Title: "Look for a third, independent source", Why: "two accounts that point at each other can both be run by one person pretending to be someone", How: "search a news or registry source for the name", Gain: "independent confirmation"}}},
	}
	return r
}
