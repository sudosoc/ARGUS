// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// timed is a collector that reports two site checks through Deps.Timing, out of order.
type timed struct{ fake }

func (f *timed) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	if d.Timing != nil {
		d.Timing(models.SiteTime{Site: "B", StartMS: 20, MS: 5, Outcome: models.OutcomeBlocked})
		d.Timing(models.SiteTime{Site: "A", StartMS: 3, MS: 9, Outcome: models.OutcomeOK, Hit: true})
	}
	return f.fake.Scan(ctx, t, d, emit)
}

// The report says when each collector started and, for a collector that times its site checks, each check; the stages of the
// run (first pass, rounds, enrichers, analysis) are recorded in order, and followed leads say when they were followed.
func TestRunRecordsTheTimeline(t *testing.T) {
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(Config{Pivot: true, PivotDepth: 1, MaxPivots: 5}, c)
	social := &timed{fake{name: "social", can: func(t models.Target) bool { return t.Username != "" },
		run: func(_ models.Target, emit func(models.Finding)) {
			emit(models.Finding{Source: "profile", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{{Type: models.EntEmail, Value: "lead@corp.example", Strong: true}}})
		}}}
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }}
	e.Register(social)
	e.Register(foot)
	before := time.Now().UTC()
	rep, err := e.Run(context.Background(), models.Target{Username: "someone"})
	if err != nil {
		t.Fatal(err)
	}

	var soc, ft *models.ModuleRun
	for i := range rep.Modules {
		switch rep.Modules[i].Name {
		case "social":
			soc = &rep.Modules[i]
		case "footprint":
			ft = &rep.Modules[i]
		}
	}
	if soc == nil || ft == nil {
		t.Fatalf("modules: %+v", rep.Modules)
	}
	if soc.StartedAt.Before(before) || soc.StartedAt.After(rep.FinishedAt) {
		t.Errorf("social started at %v, run %v..%v", soc.StartedAt, before, rep.FinishedAt)
	}
	if len(soc.Sites) != 2 || soc.Sites[0].Site != "A" || soc.Sites[1].Site != "B" || !soc.Sites[0].Hit || soc.Sites[1].Outcome != models.OutcomeBlocked {
		t.Errorf("site checks must be kept, sorted by start: %+v", soc.Sites)
	}
	if ft.Via == "" || ft.StartedAt.Before(soc.StartedAt) || len(ft.Sites) != 0 {
		t.Errorf("the followed lead's collector: %+v", ft)
	}

	var names []string
	for _, p := range rep.Phases {
		names = append(names, p.Name)
		if p.End.Before(p.Start) {
			t.Errorf("phase %s ends before it starts: %+v", p.Name, p)
		}
	}
	want := []string{PhaseFirstPass, PhaseRound, PhaseEnrich, PhaseAnalysis}
	if len(names) != len(want) {
		t.Fatalf("phases = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("phases = %v, want %v", names, want)
		}
	}
	if rep.Phases[1].Round != 1 || rep.Phases[1].Start.Before(rep.Phases[0].End) {
		t.Errorf("round phase: %+v after %+v", rep.Phases[1], rep.Phases[0])
	}
	if !rep.Phases[0].Start.Equal(rep.StartedAt) || !rep.Phases[3].End.Equal(rep.FinishedAt) {
		t.Errorf("the phases must span the run: %+v", rep.Phases)
	}
	var followed *models.DiscoveryStep
	for i, s := range rep.Discovery.Steps {
		if s.Action == "followed" {
			followed = &rep.Discovery.Steps[i]
		}
	}
	if followed == nil || followed.At.IsZero() || followed.At.Before(rep.Phases[0].End) {
		t.Errorf("a followed lead says when it was followed: %+v", rep.Discovery.Steps)
	}
}
