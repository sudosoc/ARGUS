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
			f(models.Finding{Source: "hop", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{{Type: typ, Value: val, Strong: true, Basis: "stated on the person's own page"}}})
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

func checkRounds(t *testing.T, d *models.Discovery) {
	t.Helper()
	for _, s := range d.Steps {
		if s.Round > d.Rounds {
			t.Errorf("step %+v is in round %d but only %d round(s) followed anything", s, s.Round, d.Rounds)
		}
	}
	followedIn := map[int]bool{}
	for _, s := range d.Steps {
		if s.Action == "followed" {
			followedIn[s.Round] = true
		}
	}
	for r := 1; r <= d.Rounds; r++ {
		if !followedIn[r] {
			t.Errorf("round %d is counted but followed nothing", r)
		}
	}
}

// The shape of the real `-u sudosoc -discover` run: the e-mail of a commit leads to Gravatar, whose auto slug must not be a confirmed username;
// a search hit for sudosoc.com and a profile's website field are only hints and must be listed, not dropped and not followed.
func sudosocEngine(t *testing.T, cfg Config) (*Engine, *fake, *fake) {
	t.Helper()
	c, _ := httpx.New(httpx.Options{})
	e := New(cfg, c)
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" }})
	dom := &fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" }}
	social := &fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }}
	e.Register(dom)
	e.Register(social)
	e.Register(&fake{name: "devtrace", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, f func(models.Finding)) {
		f(models.Finding{Source: "GitHub commit authors", Status: models.StatusFound, Confidence: .7, Entities: []models.Entity{
			{Type: models.EntEmail, Value: "ceo@sudosoc.com", Strong: true, Basis: "an address the account's own commits were authored with"}}})
	}})
	e.Register(&fake{name: "dorks", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, f func(models.Finding)) {
		f(models.Finding{Source: `"sudosoc"`, Status: models.StatusFound, Confidence: .4, URL: "https://sudosoc.com/about",
			Details: map[string]string{"host": "sudosoc.com", "rank": "1", "engine": "brave", "title": "SUDOSOC"}})
		f(models.Finding{Source: `"sudosoc" site:github.com`, Status: models.StatusFound, Confidence: .4, URL: "https://github.com/sudosoc",
			Details: map[string]string{"host": "github.com", "rank": "1", "engine": "brave"}})
	}})
	e.Register(&fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }, run: func(_ models.Target, f func(models.Finding)) {
		f(models.Finding{Source: "Gravatar profile", Status: models.StatusFound, Confidence: .95,
			Details: map[string]string{"full name": "Seif Alsayed Ali", "website": "https://sudosoc.org/me"},
			Entities: []models.Entity{{Type: models.EntName, Value: "Seif Alsayed Ali"},
				{Type: models.EntUsername, Value: "successfulsupernaturally6b1c3cdcc2", Strong: true},
				{Type: models.EntUsername, Value: "seifdev77", Strong: true}}})
	}})
	return e, dom, social
}

func TestDiscoveryLogSaysWhereEachStepCameFromAndWhyItWasTrusted(t *testing.T) {
	e, _, social := sudosocEngine(t, Config{Pivot: true, Adaptive: true})
	rep, err := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if err != nil {
		t.Fatal(err)
	}
	d := rep.Discovery
	checkRounds(t, d)
	generic := "a confirmed identifier found by an earlier step"
	for _, s := range d.Steps {
		if s.Action != "followed" {
			continue
		}
		if s.Source == "" || s.Reason == "" || s.Reason == generic {
			t.Errorf("a followed step needs its source and a specific reason: %+v", s)
		}
	}
	var mail *models.DiscoveryStep
	for i, s := range d.Steps {
		if s.Action == "followed" && s.Type == "email" {
			mail = &d.Steps[i]
		}
	}
	if mail == nil || mail.Trust != "confirmed" || !strings.Contains(mail.Source, "GitHub commit authors") || !strings.Contains(mail.Reason, "chosen by the person") {
		t.Fatalf("the commit e-mail: %+v", mail)
	}
	// the slug is skipped; the one-source handle is followed but is NOT called confirmed
	for _, s := range d.Steps {
		if strings.Contains(s.Value, "successful") && s.Action != "skipped" {
			t.Errorf("the generated slug was %s: %+v", s.Action, s)
		}
		if s.Action == "followed" && s.Value == "seifdev77" {
			if s.Trust != "single source" || !strings.Contains(s.Source, "Gravatar profile") || !strings.Contains(s.Source, "via email:ceo@sudosoc.com") {
				t.Errorf("a handle only one collector reported is not confirmed: %+v", s)
			}
		}
	}
	for _, u := range social.seen {
		if strings.Contains(u.Username, "successful") {
			t.Fatal("the generated slug was searched")
		}
	}
}

func TestOneSourceHandleWaitsForApprovalInDiscoveryMode(t *testing.T) {
	e, _, social := sudosocEngine(t, Config{Pivot: true, Adaptive: true, ApproveLeads: true})
	rep, _ := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	for _, u := range social.seen {
		if u.Username == "seifdev77" {
			t.Fatal("a one-source handle was followed without approval")
		}
	}
	found := false
	for _, o := range rep.Offers {
		found = found || (o.Value == "seifdev77" && o.Source != "")
	}
	if !found {
		t.Errorf("the handle must be offered with its source: %+v", rep.Offers)
	}
	checkRounds(t, rep.Discovery)
}

func TestWeakDomainHintsAreListedWithTheirSourceAndNeverDropped(t *testing.T) {
	e, dom, _ := sudosocEngine(t, Config{Pivot: true, Adaptive: true})
	rep, _ := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	d := rep.Discovery
	for _, s := range dom.seen {
		if s.Domain == "sudosoc.org" {
			t.Fatal("a weak lead was followed on its own")
		}
	}
	offer := func(v string) *models.Offer {
		for i := range rep.Offers {
			if rep.Offers[i].Value == v {
				return &rep.Offers[i]
			}
		}
		return nil
	}
	o := offer("sudosoc.org")
	if o == nil || !strings.Contains(o.Source, "Gravatar profile") || !strings.Contains(o.Why, "weak lead") {
		t.Errorf("the profile's website field must be listed: %+v", rep.Offers)
	}
	if offer("github.com") != nil {
		t.Error("a platform host is not a lead")
	}
	held := 0
	for _, s := range d.Steps {
		if s.Action == "held" && s.Trust == "weak" {
			held++
			if s.Source == "" || s.Value == "" {
				t.Errorf("a held weak lead needs its source: %+v", s)
			}
		}
	}
	if held == 0 || d.Held < held {
		t.Errorf("held %d, summary %d", held, d.Held)
	}
	checkRounds(t, d)
}

func TestDorkHitForTheOwnDomainIsAHeldWeakLead(t *testing.T) {
	// the dork found sudosoc.com (rank 1, 40%); with e-mail ceo@sudosoc.com the domain itself is also strong, so run without that e-mail
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Pivot: true}, c)
	e.Register(&fake{name: "dorks", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, f func(models.Finding)) {
		f(models.Finding{Source: `"sudosoc"`, Status: models.StatusFound, Confidence: .4, URL: "https://sudosoc.com/", Details: map[string]string{"host": "sudosoc.com", "rank": "1", "engine": "brave"}})
	}})
	dom := &fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" }}
	e.Register(dom)
	rep, _ := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if len(dom.seen) != 0 {
		t.Fatal("a search hit alone must not start a domain scan")
	}
	if len(rep.Offers) != 1 || rep.Offers[0].Value != "sudosoc.com" || !strings.Contains(rep.Offers[0].Source, "rank 1") || !strings.Contains(rep.Offers[0].Source, "40%") {
		t.Fatalf("offers: %+v", rep.Offers)
	}
	if rep.Discovery == nil || rep.Discovery.Held != 1 || rep.Discovery.Rounds != 0 {
		t.Fatalf("discovery: %+v", rep.Discovery)
	}
	checkRounds(t, rep.Discovery)
}
