// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package activity

import (
	"strings"
	"strings"
	"testing"
	"time"
)

func stamps(n int, hour int) []time.Time {
	base := time.Date(2026, 3, 20, hour, 0, 0, 0, time.UTC)
	out := make([]time.Time, n)
	for i := range out { // newest first, as the collectors return them
		out[i] = base.AddDate(0, 0, -i)
	}
	return out
}

func TestFindingNeedsEnoughEvents(t *testing.T) {
	if _, ok := finding("GitHub", "bob", stamps(9, 10)); ok {
		t.Fatal("9 events are too few")
	}
}

func TestFindingDetails(t *testing.T) {
	f, ok := finding("GitHub", "bob", stamps(30, 10))
	if !ok {
		t.Fatal("expected a finding")
	}
	if f.Source != "GitHub activity hours" || f.Category != "activity" {
		t.Errorf("source/category: %+v", f)
	}
	d := f.Details
	if d["events"] != "30" || d["handle"] != "bob" {
		t.Errorf("details: %v", d)
	}
	if d["last event"] != "2026-03-20" || d["first event"] != "2026-02-19" {
		t.Errorf("event range: first=%s last=%s", d["first event"], d["last event"])
	}
	if len(splitCSV(d["hours_utc"])) != 24 || len(splitCSV(d["week_utc"])) != 168 {
		t.Errorf("histogram sizes: %d %d", len(splitCSV(d["hours_utc"])), len(splitCSV(d["week_utc"])))
	}
	if f.Confidence <= 0 || f.Confidence > 1 {
		t.Errorf("confidence %v", f.Confidence)
	}
}

func splitCSV(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return append(out, cur)
}

func TestFindingIsOrderIndependent(t *testing.T) {
	ts := stamps(30, 10)
	rev := make([]time.Time, len(ts))
	for i := range ts {
		rev[len(ts)-1-i] = ts[i] // oldest first, as some APIs return
	}
	a, _ := finding("X", "bob", ts)
	b, _ := finding("X", "bob", rev)
	if a.Details["first event"] != b.Details["first event"] || a.Details["last event"] != b.Details["last event"] || a.Details["last event"] != "2026-03-20" {
		t.Errorf("event range depends on input order: %v vs %v", a.Details, b.Details)
	}
}

// P5: 120 events inside one week (a dense burst of work) must not give a timezone, whatever hours they fall in.
func TestAWeekOfActivityGivesNoTimezone(t *testing.T) {
	base := time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC)
	var ts []time.Time
	for i := 0; i < 120; i++ { // newest first, 17 events a day for 7 days
		ts = append(ts, base.Add(-time.Duration(i/17)*24*time.Hour).Add(-time.Duration(i%17)*45*time.Minute))
	}
	f, ok := finding("GitHub", "bob", ts)
	if !ok {
		t.Fatal("a finding is still produced: the events are real")
	}
	if got := f.Details["estimated offset"]; !strings.HasPrefix(got, "not enough data") || !strings.Contains(got, "120 public events") {
		t.Errorf("a short window must say so, got %q", got)
	}
	if f.Details["offset confidence"] != "" || f.Confidence > 0.3 {
		t.Errorf("no confidence is claimed: %v %.2f", f.Details["offset confidence"], f.Confidence)
	}
	if f.Details["span days"] != "8" || f.Details["active days"] != "8" { // seven full days and the part of the eighth they spill into
		t.Errorf("the sample is reported: %v", f.Details)
	}
}

func TestTwoMonthsOfActivityGivesAnEstimateWithItsSample(t *testing.T) {
	base := time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC)
	var ts []time.Time
	for day := 0; day < 60; day++ {
		for _, h := range []int{7, 9, 11, 13, 15, 17, 19} { // awake 09:00-21:00 local, UTC+2
			ts = append(ts, time.Date(base.Year(), base.Month(), base.Day()-day, h, 5, 0, 0, time.UTC))
		}
	}
	f, _ := finding("GitHub", "bob", ts)
	if !strings.HasPrefix(f.Details["estimated offset"], "UTC+02:00 if asleep around 03:30 local; range ") {
		t.Errorf("UTC+2 expected, got %q", f.Details["estimated offset"])
	}
	if f.Details["span days"] == "" || f.Details["active days"] != "60" {
		t.Errorf("sample details: %v", f.Details)
	}
}
