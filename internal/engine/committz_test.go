// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func commitFinding(offset, read, share string) models.Finding {
	return models.Finding{Module: "devtrace", Source: "GitHub commit time zone", Status: models.StatusFound, Details: map[string]string{
		"dominant offset": offset, "commits read": read, "dominant share": share, "commit offsets": offset + " ×9"}}
}

func TestCommitOffsetBecomesTimeZoneEvidence(t *testing.T) {
	e := &Engine{}
	rep := &models.Report{Findings: []models.Finding{commitFinding("UTC+02:00", "9", "0.90")}}
	e.locationStage(context.Background(), rep)
	if rep.Geo == nil || rep.Geo.CommitTZ == nil {
		t.Fatalf("no commit time zone in %+v", rep.Geo)
	}
	if c := rep.Geo.CommitTZ; c.Offset != 2 || c.Label != "UTC+02:00" || c.Commits != 9 {
		t.Errorf("commit tz: %+v", c)
	}
	if len(rep.Geo.Points) != 0 {
		t.Error("an offset is a clock setting, never a place")
	}
}

func TestCommitOffsetNeedsEnoughConsistentCommits(t *testing.T) {
	e := &Engine{}
	for _, f := range []models.Finding{commitFinding("UTC+02:00", "3", "1.00"), commitFinding("UTC+02:00", "20", "0.40"), commitFinding("UTC+99:00", "20", "1.00")} {
		rep := &models.Report{Findings: []models.Finding{f}}
		e.locationStage(context.Background(), rep)
		if rep.Geo != nil && rep.Geo.CommitTZ != nil {
			t.Errorf("weak evidence was used: %+v", f.Details)
		}
	}
}

func TestParseOffset(t *testing.T) {
	for in, want := range map[string]float64{"UTC+02:00": 2, "UTC-03:30": -3.5, "UTC+00:00": 0} {
		if got, ok := parseOffset(in); !ok || got != want {
			t.Errorf("%s -> %v %v", in, got, ok)
		}
	}
	if _, ok := parseOffset("+0200"); ok {
		t.Error("wrong shape accepted")
	}
}

// a place named in the bio of any account of the best-matching person is location evidence, not only the merged bio
func TestBioOfEachAccountFeedsLocation(t *testing.T) {
	rep := &models.Report{
		Target: models.Target{Username: "sudosoc"},
		Findings: []models.Finding{{Module: "profilecard", Source: "Telegram profile card", Status: models.StatusFound, URL: "https://t.me/sudosoc", Confidence: 0.9,
			Record: &models.Record{Platform: "Telegram", Name: "Seif", Bio: "Engineer, based in Lyon", Self: true, Usernames: []string{"telegram:sudosoc"}}}},
	}
	e := &Engine{}
	e.identityStage(rep)
	if len(rep.Identities) == 0 {
		t.Fatal("no identity")
	}
	var got []string
	for _, r := range bioPlaces(rep, rep.Identities[0]) {
		got = append(got, r.label)
	}
	if len(got) == 0 || got[0] != "Lyon" {
		t.Errorf("places from the bio: %v", got)
	}
}
