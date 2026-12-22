// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package dossier

import (
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

func report() *models.Report {
	attr := 0.8
	return &models.Report{
		FinishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		Evidence:   []models.Evidence{{ID: "e1", FetchedAt: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}},
		Identities: []models.Identity{{ID: 1, Label: "Sam Lee", Score: 0.8,
			Names:   []models.Fact{{Value: "Sam Lee", Sources: []string{"GitHub", "Mastodon"}, Confirmed: true, Trust: 0.7}},
			Records: []models.RecordRef{{Platform: "GitHub", URL: "https://github.com/sam"}}}},
		Accounts: []models.Account{
			{Key: "github:sam", Platform: "GitHub", Handle: "sam", URL: "https://github.com/sam/", Name: "Sam Lee", Created: "2015-01-02", Evidence: []string{"e1"},
				Numbers: map[string]string{"followers": "12"}, Links: []models.Link{{URL: "https://sam.example", Kind: "own-site", Source: "rel=me"}},
				Claimed: []models.Claimed{{Platform: "Mastodon", Handle: "sam", Via: "bio", Confirmed: true}}},
			{Key: "reddit:sam", Platform: "Reddit", Handle: "sam", URL: "https://reddit.com/u/sam"}, // same handle, other person: not in the dossier
		},
		Findings: []models.Finding{{Module: "profiles", Source: "PyPI package sam", Status: models.StatusFound, Confidence: 0.75, URL: "https://pypi.org/project/sam", Attribution: &attr}},
	}
}

func TestDossierHasSourceDatesAndTwoConfidences(t *testing.T) {
	ds := Build(report())
	if len(ds) != 1 {
		t.Fatalf("dossiers: %d", len(ds))
	}
	var sawHandle, sawPkg, sawClaim bool
	for _, f := range ds[0].Facts {
		if f.Source == "" || f.Observed == "" {
			t.Errorf("fact without source or date: %+v", f)
		}
		if f.Kind == "handle" && f.URL == "https://github.com/sam/" {
			sawHandle = true
			if f.Observed != "2026-12-06" || f.Existence != 0.9 || f.Attribution != 0.8 {
				t.Errorf("handle fact: %+v", f)
			}
		}
		if f.Kind == "package" {
			sawPkg = true
		}
		if f.Kind == "linked" && f.Existence == 0.9 {
			sawClaim = true
		}
		if f.Kind == "handle" && f.URL == "https://reddit.com/u/sam" {
			t.Error("an account that shares only the handle was merged into the dossier")
		}
	}
	if !sawHandle || !sawPkg || !sawClaim {
		t.Errorf("missing facts: handle=%v pkg=%v claim=%v", sawHandle, sawPkg, sawClaim)
	}
}

func TestWritingStyleIsOnlyAWeakLead(t *testing.T) {
	r := report()
	r.Accounts = append(r.Accounts, models.Account{Key: "mastodon:sam", Platform: "Mastodon", Handle: "sam", URL: "https://github.com/sam"})
	r.Correlations = []models.Correlation{{A: "github:sam", B: "mastodon:sam", Signals: []models.CorrSignal{{Kind: "writing", Weight: 0.9, Reason: "similar sentence length"}}}}
	for _, f := range Build(r)[0].Facts {
		if f.Kind == "style" {
			if f.Attribution > 0.25 || f.Existence > 0.25 {
				t.Errorf("style lead too strong: %+v", f)
			}
			return
		}
	}
	t.Error("no style lead")
}

func TestWeakIdentityCapsAttribution(t *testing.T) {
	r := report()
	r.Identities[0].Weak = true
	d := Build(r)[0]
	if len(d.Caveats) == 0 {
		t.Error("no caveat")
	}
	for _, f := range d.Facts {
		if f.Kind == "handle" && f.Attribution > 0.2 {
			t.Errorf("attribution not capped: %+v", f)
		}
	}
}

func TestAvatarClustersSkipBrandPictures(t *testing.T) {
	ph := []models.Photo{{URL: "a", DHash: "00ff00ff00ff00ff"}, {URL: "b", DHash: "00ff00ff00ff00fe"}, {URL: "c", DHash: "00ff00ff00ff00ff", Brand: "logo"}}
	ac := []models.Account{{Photo: "a"}, {Photo: "b"}, {Photo: "c"}}
	g := avatarClusters(ph, ac)
	if len(g) != 1 || len(g[0]) != 2 {
		t.Errorf("%v", g)
	}
}

func TestSameNamePeopleDoNotShareRecords(t *testing.T) {
	a1, a2 := 0.31, 0.31
	rep := &models.Report{
		FinishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		Identities: []models.Identity{
			{ID: 1, Label: "Ada Moss", Score: 0.5, Records: []models.RecordRef{{Platform: "DBLP", Source: "people: DBLP", URL: "https://dblp.example/a"}}},
			{ID: 2, Label: "Ada Moss", Score: 0.5, Records: []models.RecordRef{{Platform: "ORCID", Source: "people: ORCID", URL: "https://orcid.example/b"}}},
		},
		Findings: []models.Finding{
			{Module: "people", Source: "DBLP", Status: models.StatusFound, Confidence: 0.7, URL: "https://dblp.example/a", Attribution: &a1},
			{Module: "people", Source: "ORCID", Status: models.StatusFound, Confidence: 0.7, URL: "https://orcid.example/b", Attribution: &a2},
		},
	}
	for _, d := range Build(rep) {
		n := 0
		for _, f := range d.Facts {
			if f.URL == "https://dblp.example/a" || f.URL == "https://orcid.example/b" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("person %d lists %d publication lines, want 1: %+v", d.Identity, n, d.Facts)
		}
	}
}

func TestDossierTopicsLeaveProtectedOut(t *testing.T) {
	rep := report()
	rep.Identities[0].Interests = []models.Fact{{Value: "Islamic history", Sources: []string{"GitHub"}}, {Value: "mental health", Sources: []string{"GitHub"}}, {Value: "chess", Sources: []string{"GitHub"}}}
	rep.Accounts[0].TopTags = []models.Labelled{{Label: "proudmuslim", N: 3}, {Label: "dfir", N: 2}}
	var topics []string
	for _, f := range Build(rep)[0].Facts {
		if f.Kind == "topic" {
			topics = append(topics, f.Value)
		}
	}
	if len(topics) != 2 || topics[0] != "chess" && topics[1] != "chess" {
		t.Fatalf("topics %v", topics)
	}
}
