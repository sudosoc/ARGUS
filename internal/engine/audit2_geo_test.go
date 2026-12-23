// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestClockGapWrapsAroundTheDateLineAndAllowsSummerTime(t *testing.T) {
	if g := clockGap(13, -11); g != 0 {
		t.Errorf("UTC+13 and UTC-11 are one clock, got %v", g)
	}
	// Madrid in summer: longitude -3.7 -> -0.25 h; commit offset +2 -> gap 2.25, inside the 3 h tolerance
	if clockGap(2, -3.7/15) > 3 {
		t.Error("Madrid summer time must fit Madrid")
	}
}

func TestServerOfAFoundDomainIsNotThePersonsLocation(t *testing.T) {
	ipf := func(via string) models.Finding {
		return models.Finding{Module: "ip", Category: "geo", Source: "Geolocation", Status: models.StatusFound, Via: via,
			Details: map[string]string{"city": "Ashburn", "country": "United States", "coordinates": "39.04, -77.49"}}
	}
	rep := &models.Report{Target: models.Target{FullName: "A B"}, Findings: []models.Finding{ipf("ip:192.0.2.1")}}
	(&Engine{}).locationStage(context.Background(), rep)
	if rep.Geo != nil {
		t.Fatalf("a data centre became a location: %+v", rep.Geo)
	}
	rep = &models.Report{Target: models.Target{IP: "192.0.2.1"}, Findings: []models.Finding{ipf("")}}
	(&Engine{}).locationStage(context.Background(), rep)
	if rep.Geo == nil || len(rep.Geo.Points) == 0 {
		t.Fatal("a typed IP still gives a point")
	}
}

// Insights are built after Coverage, ManualLeads and FinishedAt are set.
func TestInsightsSeeCoverageAndRunDate(t *testing.T) {
	e, a, _ := newEngine(t, Config{Workers: 2})
	a.run = func(_ models.Target, emit func(models.Finding)) {
		for i := 0; i < 10; i++ {
			emit(models.Finding{Source: fmt.Sprintf("s%d", i), Status: models.StatusError, Details: map[string]string{"error": "HTTP 403 forbidden"}})
		}
		emit(models.Finding{Source: "ok", Status: models.StatusFound})
	}
	rep, err := e.Run(context.Background(), models.Target{Username: "somebodyunusual"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Coverage == nil || rep.Coverage.Real != 0 {
		t.Fatalf("coverage %+v", rep.Coverage)
	}
	if rep.Insights != nil {
		for _, ac := range rep.Insights.Actions {
			if strings.HasPrefix(ac.Title, "Re-run") {
				t.Errorf("403 walls are by design, no re-run advice: %+v", ac)
			}
		}
	}
}
