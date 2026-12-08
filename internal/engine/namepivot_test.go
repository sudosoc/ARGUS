// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

type nameRig struct {
	e      *Engine
	people *fake
	dorks  *fake
	sanc   *fake
	social *fake
}

func newNameRig(t *testing.T, cfg Config, recs ...models.Record) *nameRig {
	t.Helper()
	c, _ := httpx.New(httpx.Options{})
	e := New(cfg, c)
	r := &nameRig{e: e}
	r.social = &fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }, run: func(tg models.Target, f func(models.Finding)) {
		if tg.Username == "sudosoc" {
			for _, rec := range recs {
				rec := rec
				f(models.Finding{Source: rec.Platform, Status: models.StatusFound, Confidence: 0.9, Record: &rec})
			}
			return
		}
		f(models.Finding{Source: "Somewhere", Status: models.StatusFound, Confidence: 0.9, URL: "https://x.example/" + tg.Username,
			Entities: []models.Entity{{Type: models.EntEmail, Value: "n@elsewhere.example", Strong: true, Basis: "stated"}}})
	}}
	r.people = &fake{name: "people", can: func(t models.Target) bool { return len(strings.Fields(t.FullName)) >= 2 }}
	r.dorks = &fake{name: "dorks", can: func(t models.Target) bool { return !t.IsEmpty() }}
	r.sanc = &fake{name: "sanctions", can: func(t models.Target) bool { return len(strings.Fields(t.FullName)) >= 2 }}
	for _, s := range []*fake{r.social, r.people, r.dorks, r.sanc} {
		e.Register(s)
	}
	return r
}

func ownProfile(name string) models.Record {
	return models.Record{Platform: "GitHub", URL: "https://github.com/sudosoc", Name: name, NameKind: "profile", Self: true,
		Usernames: []string{"github:sudosoc"}, Location: "Cairo, Egypt", Employers: []string{"Acme Labs"}, Emails: []string{"seif@acmelabs.example"}}
}

func TestNameFoundOnOwnProfileIsSearchedWithContext(t *testing.T) {
	r := newNameRig(t, Config{Pivot: true, PivotDepth: 2}, ownProfile("Seif Alsayed"))
	rep, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.people.seen) != 1 || r.people.seen[0].FullName != "Seif Alsayed" {
		t.Fatalf("people should search the found name once: %+v", r.people.seen)
	}
	got := r.people.seen[0]
	if got.Location != "Cairo, Egypt" || got.Company != "Acme Labs" || got.Username != "" || got.Email != "" {
		t.Fatalf("context: %+v", got)
	}
	ctx := strings.Join(got.Context, " ")
	if !strings.Contains(ctx, "handle:sudosoc") || !strings.Contains(ctx, "email-domain:acmelabs.example") {
		t.Fatalf("context list: %v", got.Context)
	}
	if len(r.sanc.seen) != 0 {
		t.Fatal("sanctions must not run on a found name unless chosen")
	}
	var step *models.DiscoveryStep
	for i, s := range rep.Discovery.Steps {
		if s.Action == "followed" && s.Type == models.EntName {
			step = &rep.Discovery.Steps[i]
		}
	}
	if step == nil || step.Source == "" || step.Reason == "" || step.Trust != "confirmed" || len(step.Context) == 0 {
		t.Fatalf("discovery step: %+v", rep.Discovery.Steps)
	}
}

func TestDerivedHandlesAreCheckedAndQuarantined(t *testing.T) {
	r := newNameRig(t, Config{Pivot: true, PivotDepth: 3, ApproveLeads: true}, ownProfile("Seif Alsayed"))
	rep, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if err != nil {
		t.Fatal(err)
	}
	derived := map[string]bool{}
	for _, s := range r.social.seen {
		if s.Username != "sudosoc" {
			derived[s.Username] = true
		}
	}
	if !derived["seifalsayed"] || !derived["seif.alsayed"] {
		t.Fatalf("derived handles: %v", derived)
	}
	if len(derived) > maxDerivedHandles {
		t.Fatalf("too many derived handles: %v", derived)
	}
	n := 0
	for _, f := range rep.Findings {
		if f.Via != "" && strings.HasPrefix(f.Via, "username:") && f.Details["confidence class"] == "derived" {
			n++
			if f.Confidence > derivedConfCap {
				t.Errorf("derived confidence not capped: %v", f.Confidence)
			}
			for _, en := range f.Entities {
				if en.Strong {
					t.Error("a derived result must not stay a strong lead")
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("derived results should be marked")
	}
	if len(derived) != len(r.social.seen)-1 {
		t.Fatalf("derived handles must be followed one round only, social ran %d times", len(r.social.seen))
	}
}

func TestCommonOrWeakNamesAreOfferedNotFollowed(t *testing.T) {
	weak := ownProfile("Seif Alsayed")
	weak.Self, weak.NameKind = false, "commit"
	for label, rec := range map[string]models.Record{"common": ownProfile("Mohamed Ahmed"), "weak": weak} {
		r := newNameRig(t, Config{Pivot: true}, rec)
		rep, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc"})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.people.seen) != 0 {
			t.Fatalf("%s: a held name was followed", label)
		}
		for _, d := range r.dorks.seen {
			if d.FullName != "" {
				t.Fatalf("%s: dorks searched a held name", label)
			}
		}
		found := false
		for _, o := range rep.Offers {
			found = found || o.Type == models.EntName && o.Why != "" && o.Collector != ""
		}
		if !found {
			t.Fatalf("%s: the name should be offered: %+v", label, rep.Offers)
		}
	}
}

func TestNameFollowsOnlyChosenCollectors(t *testing.T) {
	r := newNameRig(t, Config{Pivot: true, Modules: []string{"social", "people", "sanctions"}}, ownProfile("Seif Alsayed"))
	if _, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc"}); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, d := range r.dorks.seen {
		if d.FullName != "" {
			named++
		}
	}
	if len(r.people.seen) != 1 || len(r.sanc.seen) != 1 || named != 0 {
		t.Fatalf("people %d sanctions %d dorks by name %d", len(r.people.seen), len(r.sanc.seen), named)
	}
}

func TestTypedNameIsNotSearchedAgainAndNoPivotMeansNoNameSearch(t *testing.T) {
	r := newNameRig(t, Config{Pivot: true}, ownProfile("Seif Alsayed"))
	if _, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc", FullName: "Seif Alsayed"}); err != nil {
		t.Fatal(err)
	}
	for _, s := range r.people.seen {
		if s.Context != nil {
			t.Fatal("the typed name must not be followed again as a lead")
		}
	}
	r = newNameRig(t, Config{Pivot: false}, ownProfile("Seif Alsayed"))
	if _, err := r.e.Run(context.Background(), models.Target{Username: "sudosoc"}); err != nil {
		t.Fatal(err)
	}
	if len(r.people.seen) != 0 {
		t.Fatal("without pivoting nothing follows a name")
	}
}

func TestInferencesListEvidenceAndCaveat(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	mk := func(plat, name, em string, ev string) models.Finding {
		return models.Finding{Module: "profiles", Source: plat, Status: models.StatusFound, EvidenceIDs: []string{ev},
			Record: &models.Record{Platform: plat, Name: name, NameKind: "profile", Self: true, Usernames: []string{strings.ToLower(plat) + ":sudosoc"},
				Emails: []string{em}, Employers: []string{"Acme Labs"}}}
	}
	rep := &models.Report{Target: models.Target{Username: "sudosoc"},
		Findings: []models.Finding{mk("GitHub", "Seif Alsayed", "seif@acmelabs.example", "e1"), mk("GitLab", "Seif Alsayed", "seif@acmelabs.example", "e2")},
		Accounts: []models.Account{{Key: "github:sudosoc", Evidence: []string{"e1"}}, {Key: "mastodon:sudosoc", Evidence: []string{"e3"}}},
		Correlations: []models.Correlation{{A: "github:sudosoc", B: "mastodon:sudosoc", Score: 0.95, Verdict: "same",
			Signals: []models.CorrSignal{{Kind: "cross-reference", Weight: 0.95, Reason: "each profile links to the other"}}}}}
	e.inferStage(rep)
	kinds := map[string]models.Inference{}
	for _, in := range rep.Inferences {
		kinds[in.Kind] = in
		if in.Caveat == "" || in.ID == "" || in.Confidence <= 0 || in.Confidence > 0.95 {
			t.Errorf("incomplete inference: %+v", in)
		}
	}
	if so := kinds["same-owner"]; len(so.Evidence) != 2 {
		t.Errorf("same-owner: %+v", so)
	}
	if n := kinds["name-on-platforms"]; len(n.Evidence) == 0 || !strings.Contains(n.Statement, "2 platforms") {
		t.Errorf("name-on-platforms: %+v (all: %+v)", n, rep.Inferences)
	}
	if d := kinds["employer-domain"]; d.Statement == "" {
		t.Errorf("employer-domain missing: %+v", rep.Inferences)
	}
}
