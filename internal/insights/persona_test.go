// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// P5: weekdays are the subject's own days. At UTC-10, Saturday 00:00-09:00 UTC is Friday afternoon and evening.
func TestScheduleCountsWeekdaysInLocalTime(t *testing.T) {
	var hours [24]int
	var grid [7][24]int
	for h := 0; h < 10; h++ {
		grid[5][h] = 10 // Saturday (Mon=0) 00-09 UTC
		hours[h] += 10
	}
	for d := 0; d < 5; d++ { // plus ordinary weekday daytime activity in local time (UTC 18-23 = local 08-13 at UTC-10)
		for h := 18; h < 24; h++ {
			grid[d][h] = 10
			hours[h] += 10
		}
	}
	g := &models.GeoSummary{TZ: &models.TZEstimate{Offset: -10, Label: "UTC-10:00", Events: 400, ActiveDays: 60, SpanDays: 90, Hours: hours, Grid: grid}}
	s := schedule(g)
	if s == nil {
		t.Fatal("a schedule is expected")
	}
	if s.QuietDays != "Saturday and Sunday" || s.QuietShare != 0 {
		t.Errorf("no event falls on a local Saturday or Sunday: %q %.2f", s.QuietDays, s.QuietShare)
	}
	// and the same events without a long enough span make no weekday claim at all
	g.TZ.SpanDays = 10
	if s := schedule(g); s == nil || !strings.Contains(s.Pattern, "weekday pattern not judged") || s.QuietDays != "" || strings.Contains(s.Pattern, "silent on") {
		t.Errorf("a short span must not produce a weekend claim: %+v", s)
	}
}

// No Saturday/Sunday weekend is assumed: a person whose days off are Friday and Saturday is quiet then, and the report says so.
func TestScheduleFindsTheDaysOffFromTheData(t *testing.T) {
	var hours [24]int
	var grid [7][24]int
	for _, d := range []int{6, 0, 1, 2, 3} { // Sunday to Thursday, 08-18 UTC (UTC+0: local = UTC)
		for h := 8; h < 18; h++ {
			grid[d][h] = 10
			hours[h] += 10
		}
	}
	g := &models.GeoSummary{TZ: &models.TZEstimate{Offset: 0, Label: "UTC+00:00", Range: "UTC-03:00 to UTC+02:00", Lo: -3, Hi: 2, Events: 500, ActiveDays: 70, SpanDays: 90, Hours: hours, Grid: grid}}
	s := schedule(g)
	if s == nil || s.QuietDays != "Friday and Saturday" {
		t.Fatalf("the quiet days must be read from the data: %+v", s)
	}
	if !strings.Contains(s.Pattern, "almost silent on Friday and Saturday") || strings.Contains(strings.ToLower(s.Pattern), "weekend") {
		t.Errorf("pattern: %q", s.Pattern)
	}
	if !strings.Contains(s.Pattern, "time zone uncertain") || s.ZoneRange == "" {
		t.Errorf("a wide range must be said: %q", s.Pattern)
	}
}
