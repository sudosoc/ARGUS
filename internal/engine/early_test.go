// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// earlyEngine: a fast collector (profiles) states an e-mail on the person's own page; a slow one (profilecard) is still running. The slow one
// waits until it sees the e-mail followed (or gives up after a second), so the test shows whether the lead started during the first pass.
func earlyEngine(t *testing.T, early bool, ent models.Entity, slowEmits ...models.Finding) (*Engine, *fake, *atomic.Bool) {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(Config{Pivot: true, EarlyPivots: early, PivotDepth: 2, MaxPivots: 10}, c)
	started := make(chan struct{}, 4)
	sawEarly := &atomic.Bool{} // the slow collector of the first pass saw the e-mail followed before it finished
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }, run: func(t models.Target, emit func(models.Finding)) {
		started <- struct{}{}
		emit(models.Finding{Source: "breach list", Status: models.StatusFound, Confidence: 0.8, Details: map[string]string{"email": t.Email},
			Entities: []models.Entity{{Type: models.EntUsername, Value: "otherhandle", Strong: true}}})
	}}
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" && t.Email == "" }, run: func(_ models.Target, emit func(models.Finding)) {
		emit(models.Finding{Source: "GitHub profile", Category: "profile", Status: models.StatusFound, Confidence: 0.9,
			Details: map[string]string{"handle": "earlyuserx", "name": "Early User", "location": "Cairo, Egypt", "public email": ent.Value}, Entities: []models.Entity{ent}})
	}})
	e.Register(&fake{name: "profilecard", can: func(t models.Target) bool { return t.Username == "earlyuserx" }, run: func(_ models.Target, emit func(models.Finding)) {
		select {
		case <-started:
			sawEarly.Store(true)
		case <-time.After(time.Second):
		}
		for _, f := range slowEmits {
			emit(f)
		}
	}})
	e.Register(&fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }})
	e.Register(foot)
	return e, foot, sawEarly
}

func TestStatedEmailIsFollowedWhileTheFirstPassRuns(t *testing.T) {
	ent := models.Entity{Type: models.EntEmail, Value: "early.user@corp.example", Strong: true}
	e, foot, sawEarly := earlyEngine(t, true, ent)
	rep, err := e.Run(context.Background(), models.Target{Username: "earlyuserx", FullName: "Early User", Location: "Cairo"})
	if err != nil {
		t.Fatal(err)
	}
	if !sawEarly.Load() {
		t.Fatal("the slow collector waited its full second: the e-mail was not followed during the first pass")
	}
	if len(foot.seen) != 1 || foot.seen[0].Email != ent.Value {
		t.Fatalf("the e-mail must be followed exactly once: %+v", foot.seen)
	}
	d := rep.Discovery
	if d == nil || d.Early != 1 || d.Retracted != 0 {
		t.Fatalf("discovery: %+v", d)
	}
	var step *models.DiscoveryStep
	for i := range d.Steps {
		if d.Steps[i].Value == ent.Value {
			step = &d.Steps[i]
		}
	}
	if step == nil || !step.Early || step.Round != 0 || step.Action != "followed" || step.Findings != 1 || !strings.HasPrefix(step.Reason, "followed during the first pass") {
		t.Fatalf("early step: %+v", step)
	}
	var merged bool
	for _, f := range rep.Findings {
		merged = merged || (f.Via == "email:"+ent.Value && f.Source == "breach list")
	}
	if !merged {
		t.Fatal("what the early run found must be in the case")
	}
	if d.Followed < 2 { // the username the e-mail led to is still followed by the rounds
		t.Fatalf("the rounds must go on from the early results: %+v", d)
	}
}

func TestWithoutEarlyFollowingTheLeadWaits(t *testing.T) {
	ent := models.Entity{Type: models.EntEmail, Value: "early.user@corp.example", Strong: true}
	e, foot, sawEarly := earlyEngine(t, false, ent)
	rep, err := e.Run(context.Background(), models.Target{Username: "earlyuserx", FullName: "Early User", Location: "Cairo"})
	if err != nil {
		t.Fatal(err)
	}
	if sawEarly.Load() {
		t.Fatal("without early following nothing may be followed before the first pass ends")
	}
	if len(foot.seen) != 1 || rep.Discovery.Early != 0 {
		t.Fatalf("followed %+v, discovery %+v", foot.seen, rep.Discovery)
	}
}

// A lead that rests on one collector's word is not decided early: the rest of the first pass could change it.
func TestSingleSourceLeadIsNotFollowedEarly(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Pivot: true, EarlyPivots: true}, c)
	started := make(chan struct{}, 2)
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }, run: func(models.Target, func(models.Finding)) { started <- struct{}{} }}
	e.Register(&fake{name: "dorks", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, emit func(models.Finding)) {
		emit(models.Finding{Source: "search", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{{Type: models.EntEmail, Value: "one@word.example", Strong: true}}})
	}})
	early := false
	e.Register(&fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }, run: func(models.Target, func(models.Finding)) {
		select {
		case <-started:
			early = true
		case <-time.After(300 * time.Millisecond):
		}
	}})
	e.Register(foot)
	rep, err := e.Run(context.Background(), models.Target{Username: "singleuserx"})
	if err != nil {
		t.Fatal(err)
	}
	if early || rep.Discovery.Early != 0 {
		t.Fatalf("a single-source lead was followed during the first pass: %+v", rep.Discovery)
	}
	if len(foot.seen) != 1 {
		t.Fatal("the rounds still follow it, as before")
	}
}

// A username lead runs the slow username collectors: it waits for the rounds.
func TestUsernameLeadIsNotFollowedEarly(t *testing.T) {
	ent := models.Entity{Type: models.EntUsername, Value: "statedhandlex", Strong: true, Basis: "linked from the person's own profile"}
	e, _, _ := earlyEngine(t, true, ent)
	rep, err := e.Run(context.Background(), models.Target{Username: "earlyuserx", FullName: "Early User", Location: "Cairo"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Discovery.Early != 0 {
		t.Fatalf("a username was followed early: %+v", rep.Discovery)
	}
}

// The e-mail looked like the only candidate's when it was followed; the rest of the first pass found a second person with the same
// handle. What the early run found is kept apart, and the lead is offered, as it would have been without early following.
func TestEarlyLeadIsRetractedWhenTheFullPassIsAmbiguous(t *testing.T) {
	ent := models.Entity{Type: models.EntEmail, Value: "linus@real.example", Strong: true}
	stranger := models.Finding{Source: "npm maintainer", Category: "profile", Status: models.StatusFound, Confidence: 0.9,
		Record:   &models.Record{Platform: "npm", Name: "Early User", NameKind: "profile", Location: "Lisbon, Portugal", Usernames: []string{"npm:earlyuserx"}, Emails: []string{"stranger@gmail.com"}, Self: true},
		Entities: []models.Entity{{Type: models.EntEmail, Value: "stranger@gmail.com", Strong: true}}}
	e, foot, _ := earlyEngine(t, true, ent, stranger)
	rep, err := e.Run(context.Background(), models.Target{Username: "earlyuserx", FullName: "Early User", Location: "Cairo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 1 || foot.seen[0].Email != ent.Value {
		t.Fatalf("only the early run may have reached the e-mail collector: %+v", foot.seen)
	}
	d := rep.Discovery
	if d.Early != 1 || d.Retracted != 1 {
		t.Fatalf("discovery: %+v", d)
	}
	var kept bool
	for _, f := range rep.Findings {
		if f.Via == "email:"+ent.Value {
			kept = strings.Contains(f.Details["found by"], "another candidate")
			for _, x := range f.Entities {
				if x.Strong {
					t.Errorf("a retracted lead's finding keeps a strong identifier: %+v", x)
				}
			}
		}
	}
	if !kept {
		t.Error("the early findings must say they are kept apart")
	}
	var offered bool
	for _, o := range rep.Offers {
		offered = offered || o.Value == ent.Value
	}
	if !offered {
		t.Errorf("the retracted lead must be offered: %+v", rep.Offers)
	}
	for _, s := range d.Steps {
		if s.Action == "followed" && s.Value == "otherhandle" {
			t.Error("a lead from a retracted run must not be followed")
		}
	}
}

func TestNoEarlyFollowingForAWeakSeed(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Pivot: true, EarlyPivots: true}, c)
	if e.newEarlyFollower(context.Background(), models.Target{Username: "admin"}) != nil {
		t.Fatal("a short or common username alone follows nothing, early or not")
	}
	e = New(Config{Pivot: false, EarlyPivots: true}, c)
	if e.newEarlyFollower(context.Background(), models.Target{Username: "earlyuserx", FullName: "Early User", Location: "Cairo"}) != nil {
		t.Fatal("early following needs following switched on")
	}
}
