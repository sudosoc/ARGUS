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
	if s.WeekendShare != 0 {
		t.Errorf("no event falls on a local Saturday or Sunday, weekend share %.2f", s.WeekendShare)
	}
	// and the same events without a long enough span make no weekday claim at all
	g.TZ.SpanDays = 10
	if s := schedule(g); s == nil || !strings.Contains(s.Pattern, "weekday pattern not judged") || s.WeekendShare != 0 || strings.Contains(s.Pattern, "silent at weekends") {
		t.Errorf("a short span must not produce a weekend claim: %+v", s)
	}
}
