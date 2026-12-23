// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestCopiedProfileNeverReachesSame(t *testing.T) {
	// name, picture, handle, bio and the personal site, all duplicated: nothing here is something only the owner can set up
	site := []models.Link{{URL: "https://layla.example/", Kind: "own-site"}}
	rep := &models.Report{
		Photos: []models.Photo{{URL: "pa", DHash: "ffff0000ffff0000"}, {URL: "pb", DHash: "ffff0000ffff0001"}},
		Accounts: []models.Account{
			acct("Medium", "layla_hassan_eg", func(a *models.Account) { a.Name = "Layla Hassan"; a.Photo = "pa"; a.Links = site }),
			acct("Twitch", "layla_hassan_eg", func(a *models.Account) { a.Name = "Layla Hassan"; a.Photo = "pb"; a.Links = site }),
		}}
	cs, _ := Run(rep)
	c := find(cs, "medium:layla_hassan_eg", "twitch:layla_hassan_eg")
	if c == nil {
		t.Fatalf("still a lead worth showing: %+v", cs)
	}
	if c.Score > 0.55 || c.Verdict != "possible" {
		t.Errorf("a copied profile is at most possible (0.55): %+v", c)
	}
	if len(c.Caps) != 1 || c.Caps[0].Code != "copy-cap" || c.Caps[0].Raw <= 0.55 || len(c.Caps[0].Args) != 3 || !strings.Contains(c.Caps[0].English, "copied") {
		t.Errorf("the ceiling is reported with a code, its values and a sentence: %+v", c.Caps)
	}
	for _, s := range c.Signals {
		if s.Class != models.ClassCopyable {
			t.Errorf("every signal here is copyable: %+v", s)
		}
	}
}

func TestOwnerStatementIsNotCappedByCopyableLikeness(t *testing.T) {
	// the same four likenesses, plus each account naming the other: the ceiling is for likeness only
	site := []models.Link{{URL: "https://layla.example/", Kind: "own-site"}}
	rep := &models.Report{
		Photos: []models.Photo{{URL: "pa", DHash: "ffff0000ffff0000"}, {URL: "pb", DHash: "ffff0000ffff0001"}},
		Accounts: []models.Account{
			acct("Medium", "layla_hassan_eg", func(a *models.Account) {
				a.Name = "Layla Hassan"
				a.Photo = "pa"
				a.Links = site
				a.Claimed = []models.Claimed{{Platform: "twitch", Handle: "layla_hassan_eg", Via: "bio"}}
			}),
			acct("Twitch", "layla_hassan_eg", func(a *models.Account) {
				a.Name = "Layla Hassan"
				a.Photo = "pb"
				a.Links = site
				a.Claimed = []models.Claimed{{Platform: "medium", Handle: "layla_hassan_eg", Via: "bio"}}
			}),
		}}
	cs, _ := Run(rep)
	c := find(cs, "medium:layla_hassan_eg", "twitch:layla_hassan_eg")
	if c == nil || c.Verdict != "same" || c.Score < 0.95 {
		t.Fatalf("both-ways cross-reference + likeness stays the same person: %+v", c)
	}
	if len(c.Caps) != 1 {
		t.Errorf("the likeness group is still capped, the owner's statement is not: %+v", c.Caps)
	}
}

func TestCombineGroupsAndCaps(t *testing.T) {
	mk := func(kind string, w float64) models.CorrSignal {
		return models.CorrSignal{Kind: kind, Weight: w, Class: models.SignalClass(kind)}
	}
	if s, caps := combine([]models.CorrSignal{mk("username", 0.3), mk("name", 0.3)}); s != 0.51 || len(caps) != 0 {
		t.Errorf("under the ceiling nothing changes: %v %v", s, caps)
	}
	if s, caps := combine([]models.CorrSignal{mk("cross-post", 0.45), mk("writing", 0.25), mk("cross-post", 0.35)}); s != 0.5 || len(caps) != 1 || caps[0].Code != "behaviour-cap" {
		t.Errorf("behaviour is held at 0.5: %v %+v", s, caps)
	}
	if s, _ := combine([]models.CorrSignal{mk("identifier", 0.9), mk("name", 0.3)}); s < 0.92 {
		t.Errorf("an identifier plus a name: %v", s)
	}
	if s, _ := combine([]models.CorrSignal{mk("identifier", 0.9), {Kind: "against", Weight: 0.2}}); s != 0.72 {
		t.Errorf("against lowers the result: %v", s)
	}
}

func TestNearMissesExplainWhatIsMissing(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		// a six-letter handle on two sites, nothing else: dropped as handle-only
		acct("GitHub", "seif12", nil), acct("Reddit", "seif12", nil),
		// two different full names that share a handle: an "against" signal, nothing is missing
		acct("Medium", "omarsaleh", func(a *models.Account) { a.Name = "Omar Saleh" }),
		acct("Twitch", "omarsaleh", func(a *models.Account) { a.Name = "Nadia Zaki" }),
		// a short handle: noise
		acct("Vimeo", "bob", nil), acct("Tumblr", "bob", nil),
	}}
	if cs, _ := Run(rep); len(cs) != 0 {
		t.Fatalf("none of these is listed: %+v", cs)
	}
	nm := NearMisses(rep)
	if len(nm) != 1 {
		t.Fatalf("one near miss (handle-only; the pair with a name against it and the 3-letter handle are not): %+v", nm)
	}
	m := nm[0]
	if m.Dropped != "handle-only" || !strings.Contains(m.Why, "username") || len(m.Needs) == 0 {
		t.Fatalf("%+v", m)
	}
	first := m.Needs[0]
	if first.Kind != "image" || first.Module != "images" || first.Reaches != "possible" || first.Gain <= 0 || first.Code != "need-image" {
		t.Errorf("a picture is the cheapest thing that changes the verdict: %+v", m.Needs)
	}
	var xref *models.Need
	for i := range m.Needs {
		if m.Needs[i].Kind == "cross-reference" {
			xref = &m.Needs[i]
		}
	}
	if xref == nil || xref.Reaches != "likely" {
		t.Errorf("one profile naming the other makes it likely, by the real scoring: %+v", m.Needs)
	}
}

func TestNearMissGainIsTheRealScoringRule(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		acct("GitHub", "seif12", func(a *models.Account) { a.Name = "Seif Hassan" }),
		acct("Reddit", "seif12", func(a *models.Account) { a.Name = "Seif Hassan" }),
	}}
	nm := NearMisses(rep)
	if len(nm) != 1 {
		t.Fatalf("%+v", nm)
	}
	// the same pair with a real one-way claim added must score exactly what the near miss promised
	with := &models.Report{Accounts: []models.Account{rep.Accounts[0], rep.Accounts[1]}}
	with.Accounts[0].Claimed = []models.Claimed{{Platform: "reddit", Handle: "seif12", Via: "bio"}}
	cs, _ := Run(with)
	c := find(cs, "github:seif12", "reddit:seif12")
	var want *models.Need
	for i := range nm[0].Needs {
		if nm[0].Needs[i].Kind == "cross-reference" {
			want = &nm[0].Needs[i]
		}
	}
	if c == nil || want == nil || c.Score != want.Score || c.Verdict != want.Reaches {
		t.Errorf("promised %+v, real %+v", want, c)
	}
}

func TestNameWeightFallsInANamesakeStorm(t *testing.T) {
	rare := &models.Report{Accounts: []models.Account{
		acct("GitHub", "sa1", func(a *models.Account) { a.Name = "Seif Alsayed" }),
		acct("Medium", "sa2", func(a *models.Account) { a.Name = "Seif Alsayed" }),
	}}
	cs, _ := Run(rare)
	c := find(cs, "github:sa1", "medium:sa2")
	if c == nil || c.Signals[0].Kind != "name" || c.Signals[0].Weight != 0.3 {
		t.Fatalf("a rare name keeps its weight: %+v", cs)
	}
	storm := &models.Report{}
	for i := 0; i < 7; i++ {
		storm.Accounts = append(storm.Accounts, acct(fmt.Sprintf("Site%d", i), fmt.Sprintf("u%d", i), func(a *models.Account) { a.Name = "Seif Alsayed" }))
	}
	cs, _ = Run(storm)
	if len(cs) != 0 {
		t.Errorf("one name on seven accounts links none of them: %+v", cs[0])
	}
	ix := newIndex(storm)
	if w, note := ix.nameWeight(storm.Accounts[0], storm.Accounts[1]); w != 0.1 || !strings.Contains(note, "7 accounts") {
		t.Errorf("%v %q", w, note)
	}
}
