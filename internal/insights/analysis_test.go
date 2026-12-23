// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
)

// person builds a report with one resolved person who owns the given accounts.
func person(accts ...models.Account) *models.Report {
	id := models.Identity{ID: 1, Label: "Layla Hassan", Primary: true, Score: 0.9, Names: []models.Fact{{Value: "Layla Hassan", Sources: []string{"x"}}}}
	for _, a := range accts {
		id.Accounts = append(id.Accounts, models.AccountSummary{Platform: a.Platform, Handle: a.Handle})
	}
	return &models.Report{Accounts: accts, Identities: []models.Identity{id}}
}

func acc(plat, handle string, mut func(*models.Account)) models.Account {
	a := models.Account{Key: strings.ToLower(plat) + ":" + strings.ToLower(handle), Platform: plat, Handle: handle, Evidence: []string{"e1"}}
	if mut != nil {
		mut(&a)
	}
	return a
}

func codes(a *models.Analysis) []string {
	var out []string
	if a == nil {
		return nil
	}
	for _, c := range a.Contradictions {
		out = append(out, c.Code)
	}
	return out
}

func has(a *models.Analysis, code string) *models.Contradiction {
	if a == nil {
		return nil
	}
	for i := range a.Contradictions {
		if a.Contradictions[i].Code == code {
			return &a.Contradictions[i]
		}
	}
	return nil
}

func hoursAround(peakUTC int) [24]int {
	var h [24]int
	for i := range h {
		h[i] = 10
	}
	for k := 0; k < 8; k++ { // eight silent hours starting at peakUTC+12 (the night of a person whose day centres on peakUTC)
		h[(peakUTC+8+k)%24] = 0
	}
	return h
}

func TestContradictionCreationVersusClaim(t *testing.T) {
	rep := person(acc("GitHub", "layla", func(a *models.Account) { a.Created = "2019-03-02"; a.Bio = "Security engineer, writing since 2015" }))
	got := BuildAnalysis(rep)
	c := has(got, "contra-creation-after-claim")
	if c == nil || c.Severity != "low" || c.Innocent == "" || c.Check == "" || len(c.Args) != 3 || c.Args[1] != "2019" || c.Args[2] != "2015" {
		t.Fatalf("%+v", got)
	}
	rep = person(acc("GitHub", "layla", func(a *models.Account) {
		a.Created = "2019-03-02"
		a.Activity = &models.Activity{Posts: 3, First: "2017-06-01", Last: "2020-01-01"}
	}))
	if c := has(BuildAnalysis(rep), "contra-post-before-creation"); c == nil || c.Severity != "medium" {
		t.Errorf("a post dated before the account existed: %+v", c)
	}
}

func TestContradictionTimeZoneClash(t *testing.T) {
	rep := person(
		acc("GitHub", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 300, Hours: hoursAround(12)} }),
		acc("Mastodon", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 300, Hours: hoursAround(0)} }))
	c := has(BuildAnalysis(rep), "contra-timezone-clash")
	if c == nil || c.A == "" || c.B == "" || !strings.Contains(c.Innocent, "shift work") {
		t.Fatalf("%v", BuildAnalysis(rep))
	}
	// the same rhythm on both: nothing
	rep = person(
		acc("GitHub", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 300, Hours: hoursAround(12)} }),
		acc("Mastodon", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 300, Hours: hoursAround(13)} }))
	if c := has(BuildAnalysis(rep), "contra-timezone-clash"); c != nil {
		t.Errorf("neighbouring rhythms are not a clash: %+v", c)
	}
	// too few events: never judged
	few := hoursAround(0)
	for i := range few {
		few[i] /= 10
	}
	rep = person(
		acc("GitHub", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 300, Hours: hoursAround(12)} }),
		acc("Mastodon", "layla", func(a *models.Account) { a.Activity = &models.Activity{Posts: 16, Hours: few} }))
	if c := has(BuildAnalysis(rep), "contra-timezone-clash"); c != nil {
		t.Errorf("a small sample is not judged: %+v", c)
	}
}

func TestContradictionScriptClashIsAboutWritingOnly(t *testing.T) {
	long := strings.Repeat("this is a long line written entirely in the latin script for the test ", 6)
	arabic := strings.Repeat("هذا نص طويل مكتوب بالكامل بالحروف العربية للاختبار ", 8)
	rep := person(acc("GitHub", "layla", func(a *models.Account) { a.Bio = long }), acc("Mastodon", "layla", func(a *models.Account) { a.Bio = arabic }))
	c := has(BuildAnalysis(rep), "contra-script-clash")
	if c == nil || c.Severity != "low" || strings.Contains(strings.ToLower(c.Why+c.Innocent+c.Check), "relig") {
		t.Fatalf("%+v", c)
	}
	rep = person(acc("GitHub", "layla", func(a *models.Account) { a.Bio = long }), acc("Mastodon", "layla", func(a *models.Account) { a.Bio = long }))
	if c := has(BuildAnalysis(rep), "contra-script-clash"); c != nil {
		t.Errorf("same script: %+v", c)
	}
}

func TestContradictionImpossibleCoPresence(t *testing.T) {
	mk := func(taken2 string) *models.Report {
		rep := person()
		rep.Identities[0].Photos = []string{"p1", "p2"}
		rep.Photos = []models.Photo{
			{URL: "p1", GPS: "30.0444,31.2357", Taken: "2022:05:01 10:00:00"}, // Cairo
			{URL: "p2", GPS: "40.7128,-74.0060", Taken: taken2},               // New York
		}
		return rep
	}
	// Cairo 10:00 local and New York 11:00 local the same day: about 7 hours apart in real time, the trip needs ~10 hours
	if c := has(BuildAnalysis(mk("2022:05:01 11:00:00")), "contra-copresence"); c == nil || len(c.Evidence) != 2 || c.Innocent == "" {
		t.Errorf("Cairo and New York within hours of each other: %+v", c)
	}
	// the next day: possible
	if c := has(BuildAnalysis(mk("2022:05:02 18:00:00")), "contra-copresence"); c != nil {
		t.Errorf("a flight is possible: %+v", c)
	}
	// 300 km apart in a day: possible
	rep := person()
	rep.Identities[0].Photos = []string{"p1", "p2"}
	rep.Photos = []models.Photo{{URL: "p1", GPS: "30.0444,31.2357", Taken: "2022:05:01 10:00:00"}, {URL: "p2", GPS: "31.2001,29.9187", Taken: "2022:05:01 18:00:00"}}
	if c := has(BuildAnalysis(rep), "contra-copresence"); c != nil {
		t.Errorf("Cairo to Alexandria: %+v", c)
	}
}

func TestInnocentTwinGivesNoContradiction(t *testing.T) {
	rep := person(
		acc("GitHub", "layla", func(a *models.Account) {
			a.Created = "2015-03-02"
			a.Bio = "Security engineer since 2016"
			a.Activity = &models.Activity{Posts: 300, First: "2015-04-01", Last: "2026-01-01", Hours: hoursAround(12)}
		}),
		acc("Mastodon", "layla", func(a *models.Account) {
			a.Created = "2017-01-01"
			a.Activity = &models.Activity{Posts: 300, First: "2017-02-01", Last: "2026-01-01", Hours: hoursAround(11)}
		}))
	rep.Identities[0].Emails = []models.Fact{{Value: "layla@mail.invalid"}}
	rep.Identities[0].Usernames = []models.Fact{{Value: "GitHub:layla"}}
	if got := BuildAnalysis(rep); len(codes(got)) != 0 {
		t.Errorf("an ordinary person has none: %v", codes(got))
	}
}

func TestNameHandleEmailIsOnlyLow(t *testing.T) {
	rep := person(acc("GitHub", "x", nil))
	rep.Identities[0].Emails = []models.Fact{{Value: "zorro77@mail.invalid"}}
	rep.Identities[0].Usernames = []models.Fact{{Value: "GitHub:bluefox"}}
	c := has(BuildAnalysis(rep), "contra-name-handle-email")
	if c == nil || c.Severity != "low" {
		t.Errorf("%+v", c)
	}
}

func loadFindings(t *testing.T, file string) []models.Finding {
	t.Helper()
	b, err := os.ReadFile("../identity/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var fs []models.Finding
	if err := json.Unmarshal(b, &fs); err != nil {
		t.Fatal(err)
	}
	return fs
}

// Golden health scores of the two fixtures: a real person with two accounts and a name, and an organisation page.
func TestHealthOfTheFixtures(t *testing.T) {
	res := identity.ResolveFindings(loadFindings(t, "sudosoc_run.json"), models.Target{Username: "sudosoc"}, nil)
	rep := &models.Report{Findings: loadFindings(t, "sudosoc_run.json"), Identities: res.Identities}
	if len(rep.Identities) > 0 {
		rep.Identities[0].Primary = true
	}
	h := BuildAnalysis(rep)
	if h == nil || h.Health == nil {
		t.Fatalf("a resolved person has a health score: %+v", h)
	}
	rich := h.Health
	if rich.Score != 34 || rich.Trust != 0 {
		t.Errorf("golden: the sudosoc run (a named GitHub person, no second platform, no stated link) scores 34 with trust 0, got %d / %d", rich.Score, rich.Trust)
	}

	empty := BuildAnalysis(&models.Report{})
	if empty != nil {
		t.Errorf("no person, no health: %+v", empty)
	}

	// a case that knows everything scores more than one that knows a name only, and trust follows the number of sources
	poor := &models.Report{Identities: []models.Identity{{ID: 1, Label: "A B", Primary: true, Names: []models.Fact{{Value: "A B", Sources: []string{"x"}}}}}}
	pa := BuildAnalysis(poor).Health
	if pa.Score >= rich.Score {
		t.Errorf("a bare name (%d) must score under the real run (%d)", pa.Score, rich.Score)
	}
	if pa.Score > 20 {
		t.Errorf("a bare name is worth little: %d", pa.Score)
	}
	var sum int
	for _, s := range pa.Slots {
		sum += s.Weight
	}
	if sum != 100 {
		t.Errorf("slot weights add up to 100, not %d", sum)
	}
}

func TestHealthNextStepsAreCheapestFirstAndOptInStaysOptIn(t *testing.T) {
	rep := person(acc("GitHub", "layla", nil), acc("Mastodon", "layla", nil))
	rep.Modules = []models.ModuleRun{{Name: "social"}, {Name: "profiles"}}
	rep.Offers = []models.Offer{{Type: "domain", Value: "layla.example", Collector: "webhistory", Why: "x"}}
	h := BuildAnalysis(rep).Health
	if len(h.Next) == 0 {
		t.Fatalf("%+v", h)
	}
	for i := 1; i < len(h.Next); i++ {
		if h.Next[i].Value > h.Next[i-1].Value {
			t.Errorf("not ordered by value: %+v", h.Next)
		}
	}
	for _, n := range h.Next {
		if n.Module == "social" || n.Module == "profiles" {
			t.Errorf("proposing a collector that already ran: %+v", n)
		}
		if strings.HasPrefix(n.Module, "posts") && !n.OptIn {
			t.Errorf("a posts collector is always opt-in: %+v", n)
		}
		if n.Module == "webhistory" && !n.Offered {
			t.Errorf("webhistory is waiting among the offers: %+v", n)
		}
		if n.Text == "" || n.Cost == "" {
			t.Errorf("a step says what it does and what it costs: %+v", n)
		}
	}
}

func TestHealthSignInWallIsSaidNotWorkedAround(t *testing.T) {
	rep := person(acc("GitHub", "layla", nil))
	rep.Failures = []models.Failure{{Module: "people", Source: "LinkedIn", URL: "https://www.linkedin.com/in/x", Cause: "sign_in"}}
	h := BuildAnalysis(rep).Health
	found := false
	for _, n := range h.Next {
		if n.Slot == "employer" || n.Slot == "location" {
			found = true
			if !strings.Contains(n.Blocked, "sign-in") {
				t.Errorf("%+v", n)
			}
		}
	}
	if !found {
		t.Errorf("an employer or location step should be proposed, with the wall named: %+v", h.Next)
	}
}

func TestHealthOfTheOrganisationFixtureIsPoorer(t *testing.T) {
	fs := loadFindings(t, "org_page.json")
	res := identity.ResolveFindings(fs, models.Target{Username: "acme"}, nil)
	rep := &models.Report{Findings: fs, Identities: res.Identities}
	if len(rep.Identities) == 0 {
		return // an organisation page may resolve to no person at all: then there is no health to score
	}
	rep.Identities[0].Primary = true
	h := BuildAnalysis(rep)
	if h == nil || h.Health == nil || h.Health.Score >= 34 {
		t.Errorf("an organisation page knows less than the real run: %+v", h)
	}
}
