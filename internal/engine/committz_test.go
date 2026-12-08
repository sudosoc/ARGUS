// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"github.com/sudosoc/argus/internal/geo"
	"strings"
	"testing"
	"time"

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

func tzRange(lo, hi float64) *models.TZEstimate {
	return &models.TZEstimate{Lo: lo, Hi: hi, Range: geo.OffsetLabel(lo) + " to " + geo.OffsetLabel(hi), Wide: hi-lo > models.MaxPointRange}
}

func commitDetails(read string, offsets string) map[string]string {
	return map[string]string{"commits read": read, "commit offsets": offsets}
}

// Run `-u sudosoc`: activity allows UTC-04:00..UTC+03:00, commits say UTC-05:00 x10 and UTC-08:00 x10, both outside.
func TestCommitOffsetsOutsideTheActivityRangeGiveNoPointEstimate(t *testing.T) {
	c := commitClock(commitDetails("20", "UTC-05:00 ×10; UTC-08:00 ×10"), tzRange(-4, 3))
	if c == nil {
		t.Fatal("no summary")
	}
	if c.Point || c.Confidence > 0.15 || c.Distinct != 2 {
		t.Errorf("point=%v conf=%v distinct=%d", c.Point, c.Confidence, c.Distinct)
	}
	for _, want := range []string{"UTC-05:00 (10 commits, 50%)", "UTC-08:00 (10 commits, 50%)", "another machine", "CI or cloud", "fixed time zone", "not a verdict"} {
		if !strings.Contains(c.Conflict, want) {
			t.Errorf("conflict note lacks %q:\n%s", want, c.Conflict)
		}
	}
	if !strings.Contains(c.Fit, "outside") || len(c.Offsets) != 2 || c.Offsets[0].Share != 0.5 {
		t.Errorf("fit/offsets: %q %+v", c.Fit, c.Offsets)
	}
}

func TestCommitOffsetInsideTheRangeIsChosenWithRaisedConfidence(t *testing.T) {
	in := commitClock(commitDetails("12", "UTC+02:00 ×12"), tzRange(-4, 3))
	if in == nil || !in.Point || in.Offset != 2 || in.Conflict != "" {
		t.Fatalf("%+v", in)
	}
	alone := commitClock(commitDetails("12", "UTC+02:00 ×12"), nil)
	if alone == nil || in.Confidence <= alone.Confidence || in.Confidence > 0.7 {
		t.Errorf("agreement must raise confidence: inside %v, no range %v", in.Confidence, alone)
	}
	// a mix: the inside offset is chosen, the outside ones are listed as a note and lower the confidence
	mix := commitClock(commitDetails("20", "UTC+02:00 ×15; UTC-08:00 ×5"), tzRange(-4, 3))
	if mix == nil || !mix.Point || mix.Offset != 2 || !strings.Contains(mix.Conflict, "UTC-08:00 (25%)") || mix.Confidence >= in.Confidence {
		t.Errorf("%+v", mix)
	}
}

// A wide range is never turned into one offset in the Location finding, the headline text or the evidence map.
func TestWideActivityRangeIsShownAsARangeOnly(t *testing.T) {
	last := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	var hrs []int
	for h := 6; h <= 20; h++ {
		hrs = append(hrs, h)
	}
	rep := &models.Report{Target: models.Target{Username: "bob"}, Findings: []models.Finding{
		activityFinding(70, hrs, last),
		{Module: "devtrace", Source: "GitHub commit time zone", Status: models.StatusFound, Details: commitDetails("20", "UTC-05:00 ×10; UTC-08:00 ×10")},
	}}
	rep.Findings[1].Details["dominant offset"] = "UTC-05:00"
	(&Engine{}).locationStage(context.Background(), rep)
	g := rep.Geo
	if g == nil || g.TZ == nil || !g.TZ.Wide || g.TZ.Narrow == "" {
		t.Fatalf("expected a wide estimate: %+v", g)
	}
	if g.TZ.Shown() != g.TZ.Range || strings.Contains(g.TZ.Shown(), "to") == false {
		t.Errorf("shown %q", g.TZ.Shown())
	}
	for _, p := range g.Points {
		if p.Kind == "activity" {
			t.Errorf("a wide range fed a point into the evidence map: %+v", p)
		}
	}
	var loc *models.Finding
	for i := range rep.Findings {
		if rep.Findings[i].Source == "Location analysis" {
			loc = &rep.Findings[i]
		}
	}
	if loc == nil {
		t.Fatal("no location finding")
	}
	if loc.Details["timezone"] != "" || loc.Details["timezone range"] != g.TZ.Range || !strings.Contains(loc.Details["timezone note"], "What would narrow it") {
		t.Errorf("location finding: %v", loc.Details)
	}
	if g.CommitTZ == nil || g.CommitTZ.Point || g.CommitTZ.Conflict == "" {
		t.Errorf("commit conflict not reported: %+v", g.CommitTZ)
	}
}
