// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// chain: username -> e-mail -> domain -> IP. Each hop is a strong, confirmed identifier.
func chainEngine(t *testing.T, cfg Config) (*Engine, *fake) {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(cfg, c)
	emit := func(typ, val string) func(models.Target, func(models.Finding)) {
		return func(_ models.Target, f func(models.Finding)) {
			f(models.Finding{Source: "hop", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{{Type: typ, Value: val, Strong: true}}})
		}
	}
	e.Register(&fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }, run: emit(models.EntEmail, "who.hop@gmail.com")})
	e.Register(&fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }, run: emit(models.EntDomain, "hop2.example")})
	e.Register(&fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" }, run: emit(models.EntIP, "203.0.113.9")})
	ip := &fake{name: "ip", can: func(t models.Target) bool { return t.IP != "" }}
	e.Register(ip)
	return e, ip
}

func TestFixedDepthStopsAndLogsWhy(t *testing.T) {
	e, ip := chainEngine(t, Config{Pivot: true, PivotDepth: 2})
	rep, err := e.Run(context.Background(), models.Target{Username: "chainuserx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ip.seen) != 0 {
		t.Fatal("the third hop must not run with a fixed depth of 2")
	}
	d := rep.Discovery
	if d == nil || d.Mode != "fixed" || d.Followed != 2 || d.Rounds != 2 || !strings.Contains(d.Stopped, "maximum depth") {
		t.Fatalf("discovery log: %+v", d)
	}
}

func TestAdaptiveDepthContinuesWhileRoundsProduceNewEntities(t *testing.T) {
	e, ip := chainEngine(t, Config{Pivot: true, PivotDepth: 2, Adaptive: true, MaxDepth: 5})
	rep, err := e.Run(context.Background(), models.Target{Username: "chainuserx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ip.seen) != 1 {
		t.Fatalf("adaptive depth should reach the IP hop, ip ran %d times", len(ip.seen))
	}
	d := rep.Discovery
	if d.Mode != "adaptive" || d.Followed != 3 || d.NewEntity < 2 || d.Stopped == "" {
		t.Fatalf("discovery log: %+v", d)
	}
	for _, s := range d.Steps {
		if s.Action == "followed" && (s.Reason == "" || s.Trust != "confirmed") {
			t.Errorf("a followed step lacks its evidence: %+v", s)
		}
	}
}

func TestUnconfirmedLeadWaitsForApproval(t *testing.T) {
	build := func(approve bool) (*models.Report, *fake) {
		c, _ := httpx.New(httpx.Options{})
		e := New(Config{Pivot: true, ApproveLeads: approve}, c)
		e.Register(&fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, f func(models.Finding)) {
			f(models.Finding{Source: "p", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{{Type: models.EntEmail, Value: "me@acmecorpx.example", Strong: false}}})
		}})
		dom := &fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" }}
		e.Register(dom)
		rep, err := e.Run(context.Background(), models.Target{Username: "acmecorpx"})
		if err != nil {
			t.Fatal(err)
		}
		return rep, dom
	}
	rep, dom := build(true)
	if len(dom.seen) != 0 {
		t.Fatal("an unconfirmed lead was followed without approval")
	}
	if len(rep.Offers) != 1 || rep.Discovery.Held != 1 || !strings.Contains(rep.Discovery.Steps[0].Reason, "approval") {
		t.Fatalf("offers %+v discovery %+v", rep.Offers, rep.Discovery)
	}
	if _, dom = build(false); len(dom.seen) != 1 {
		t.Fatal("without the approval switch the lead is followed, as before")
	}
}

func TestTimeBudgetEndsFollowingNotTheFirstPass(t *testing.T) {
	e, ip := chainEngine(t, Config{Pivot: true, Adaptive: true, TimeBudget: time.Nanosecond})
	rep, err := e.Run(context.Background(), models.Target{Username: "chainuserx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ip.seen) != 0 || rep.Discovery.Followed != 0 || !strings.Contains(rep.Discovery.Stopped, "time budget") {
		t.Fatalf("discovery: %+v", rep.Discovery)
	}
	if len(rep.Findings) == 0 {
		t.Fatal("the first pass must be kept")
	}
}

// A platform's auto-made profile slug is logged as skipped and never searched; a chosen handle next to it still is.
func TestGeneratedHandleIsNotFollowedAndIsLogged(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Pivot: true}, c)
	e.Register(&fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }, run: func(_ models.Target, f func(models.Finding)) {
		f(models.Finding{Source: "Gravatar profile", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{
			{Type: models.EntUsername, Value: "successfulsupernaturally6b1c3cdcc2", Strong: true},
			{Type: models.EntUsername, Value: "sudosoc", Strong: true}}})
	}})
	social := &fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }}
	e.Register(social)
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" }})
	rep, err := e.Run(context.Background(), models.Target{Email: "ceo@sudosoc.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range social.seen {
		if strings.Contains(s.Username, "successful") {
			t.Fatalf("the generated slug was searched: %+v", social.seen)
		}
	}
	if len(social.seen) != 1 || social.seen[0].Username != "sudosoc" {
		t.Fatalf("the chosen handle should be followed once: %+v", social.seen)
	}
	d := rep.Discovery
	found := false
	for _, s := range d.Steps {
		if s.Action == "skipped" && strings.Contains(s.Value, "successful") && strings.Contains(s.Reason, "generated handle") {
			found = true
		}
	}
	if !found || d.Skipped != 1 {
		t.Errorf("the log lacks the skipped slug: %+v", d)
	}
}

func TestWrappedSummaryCountsVerifiedAndSensitiveHits(t *testing.T) {
	mk := func(v, kind string) models.Finding {
		d := map[string]string{"verification": v}
		if kind != "" {
			d["sensitive category"] = kind
		}
		return models.Finding{Category: "social", Details: d}
	}
	rep := &models.Report{Findings: []models.Finding{mk("verified by ARGUS: x", ""), mk("tool claim, not verified by ARGUS: y", ""), mk("tool claim, not verified by ARGUS: z", "adult"), {Category: "social"}}}
	w := wrappedSummary(rep)
	if w == nil || w.Hits != 3 || w.Verified != 1 || w.Unverified != 2 || w.Sensitive != 1 {
		t.Errorf("%+v", w)
	}
	if wrappedSummary(&models.Report{}) != nil {
		t.Error("no wrapped hits, no summary")
	}
}
