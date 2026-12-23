// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
)

// slotDef is one thing a case can know about its best-matching person. The weights add up to 100.
type slotDef struct {
	id, label string
	weight    int
	// modules that can fill it, in the order they are tried; the first one that has not run yet is proposed
	modules []string
	how     string
}

var healthSlots = []slotDef{
	{"name", "A name the owner stated", 14, []string{"profilecard", "people"}, "read the profile pages of the accounts found, which carry the name the owner wrote"},
	{"photo", "A picture that belongs to a person (not site artwork)", 10, []string{"images"}, "fetch the public pictures of the accounts and fingerprint them"},
	{"platforms", "A second independent platform", 12, []string{"social", "profiles"}, "check the username on other sites"},
	{"link", "An owner-stated link between two accounts", 14, []string{"profilecard"}, "read the bios and link pages of the accounts, where owners list their other accounts"},
	{"contact", "An e-mail address or phone number tied to the person", 10, []string{"footprint", "keys"}, "check the address or number for a public footprint and published keys"},
	{"location", "A place the person states", 8, []string{"people", "profilecard"}, "read the places stated on the public profiles"},
	{"timezone", "A time zone range of three hours or less", 8, []string{"activity", "devtrace"}, "read the public activity hours; a narrow range needs about 80 events over three weeks"},
	{"employer", "An employer or organisation", 8, []string{"people"}, "search public profiles and records for the name"},
	{"history", "A dated history of a year or more", 8, []string{"webhistory", "profilecard"}, "read the dates of accounts and the archived copies of the profiles"},
	{"posts", "Public posts read", 8, nil, "copy the public posts of one of the accounts found (opt-in: this copies content)"},
}

// postsModuleFor maps a platform to the opt-in posts collector that can read it.
var postsModuleFor = map[string]string{"github": "postsgithub", "mastodon": "postsmastodon", "bluesky": "postsbluesky", "reddit": "postsreddit",
	"telegram": "poststelegram", "instagram": "postsinstagram", "hackernews": "postshackernews", "stackoverflow": "poststackoverflow",
	"youtube": "postsyoutube", "medium": "postsmedium", "devto": "postsdevto", "gitlab": "postsgitlab"}

func costValue(w string) float64 {
	switch w {
	case "light":
		return 1
	case "medium":
		return 2
	case "heavy":
		return 4
	}
	return 3
}

// healthOf says how much the case knows about its best-matching person, slot by slot, and the cheapest way to know more. It reads
// only what is already in the report; the steps it names are for the operator to choose (the plan step still shows what each reads
// and where it sends it), and an opt-in step stays opt-in.
func healthOf(c *ctx) *models.Health {
	rep, p := c.rep, c.primary
	if p == nil {
		return nil
	}
	h := &models.Health{}
	ran := map[string]bool{}
	for _, m := range rep.Modules {
		ran[m.Name] = true
	}
	own := map[string]bool{}
	for _, a := range p.Accounts {
		own[account.Key(a.Platform, a.Handle)] = true
	}
	st := map[string]models.HealthSlot{}
	set := func(id, state string, sources int, note string) {
		for _, d := range healthSlots {
			if d.id == id {
				st[id] = models.HealthSlot{ID: id, Label: d.label, State: state, Weight: d.weight, Sources: sources, Note: note}
			}
		}
	}
	fact := func(id string, fs []models.Fact, strong func(models.Fact) bool) {
		state, src := "unknown", 0
		for _, f := range fs {
			if len(f.Sources) > src {
				src = len(f.Sources)
			}
			if strong(f) {
				state = "known"
			} else if state == "unknown" {
				state = "weak"
			}
		}
		set(id, state, src, "")
	}
	ownerOrTwo := func(f models.Fact) bool { return f.Self || f.Confirmed }
	fact("name", p.Names, func(f models.Fact) bool { return f.Self || f.Confirmed || f.Kind == "profile" })
	fact("contact", append(append([]models.Fact{}, p.Emails...), p.Phones...), ownerOrTwo)
	fact("location", p.Locations, ownerOrTwo)
	fact("employer", p.Employers, ownerOrTwo)

	// picture: at least one fingerprinted, non-brand picture
	good, any := 0, len(p.Photos)
	byURL := map[string]models.Photo{}
	for _, ph := range rep.Photos {
		byURL[ph.URL] = ph
	}
	for _, u := range p.Photos {
		if ph, ok := byURL[u]; ok && ph.DHash != "" && ph.Brand == "" && ph.Error == "" {
			good++
		}
	}
	switch {
	case good > 0:
		set("photo", "known", good, "")
	case any > 0:
		set("photo", "weak", any, "pictures exist but none is a fingerprinted personal picture")
	default:
		set("photo", "unknown", 0, "")
	}

	// platforms
	plat := map[string]bool{}
	for _, a := range p.Accounts {
		plat[account.Platform(a.Platform)] = true
	}
	for _, r := range p.Records {
		plat[account.Platform(r.Platform)] = true
	}
	switch {
	case len(plat) >= 2:
		set("platforms", "known", len(plat), "")
	case len(plat) == 1:
		set("platforms", "weak", 1, "")
	default:
		set("platforms", "unknown", 0, "")
	}

	// owner-stated link: a correlation between two of the person's accounts that rests on the owners' own statement
	linkState, linkSrc := "unknown", 0
	for _, cr := range rep.Correlations {
		if !own[cr.A] && !own[cr.B] {
			continue
		}
		for _, s := range cr.Signals {
			if s.Kind == "cross-reference" || s.Kind == "identifier" {
				if cr.Verdict == "same" || cr.Verdict == "likely" {
					linkState = "known"
				} else if linkState == "unknown" {
					linkState = "weak"
				}
				linkSrc++
			}
		}
	}
	for _, m := range p.Merges {
		if m.Kind == "identifier" && linkState == "unknown" {
			linkState, linkSrc = "known", 1
		}
	}
	set("link", linkState, linkSrc, "")

	// time zone
	switch tz := (*models.TZEstimate)(nil); {
	case rep.Geo != nil && rep.Geo.TZ != nil && !rep.Geo.TZ.Wide:
		tz = rep.Geo.TZ
		set("timezone", "known", len(tz.Sources), "")
	case rep.Geo != nil && rep.Geo.TZ != nil:
		set("timezone", "weak", len(rep.Geo.TZ.Sources), "the range is wider than three hours")
	default:
		set("timezone", "unknown", 0, "")
	}

	// history: the span between the earliest and latest dated trace of the person's accounts, or an account created over a year ago
	var first, last time.Time
	dated := 0
	for _, a := range rep.Accounts {
		if !own[a.Key] {
			continue
		}
		for _, s := range []string{a.Created, activityFirst(a), activityLast(a)} {
			if t, ok := parseDate(s); ok {
				dated++
				if first.IsZero() || t.Before(first) {
					first = t
				}
				if t.After(last) {
					last = t
				}
			}
		}
	}
	switch {
	case dated >= 2 && last.Sub(first) >= 365*24*time.Hour:
		set("history", "known", dated, "")
	case dated > 0:
		set("history", "weak", dated, "less than a year of dated history")
	default:
		set("history", "unknown", 0, "")
	}

	// posts
	posts := 0
	for _, po := range rep.Posts {
		if own[account.Key(po.Platform, po.Handle)] || len(own) == 0 {
			posts++
		}
	}
	switch {
	case posts >= 20:
		set("posts", "known", posts, "")
	case posts > 0:
		set("posts", "weak", posts, "")
	default:
		set("posts", "unknown", 0, "")
	}

	// score and trust
	var got, known, trusted float64
	for _, d := range healthSlots {
		s := st[d.id]
		h.Slots = append(h.Slots, s)
		switch s.State {
		case "known":
			got += float64(d.weight)
			known += float64(d.weight)
			if s.Sources >= 2 {
				trusted += float64(d.weight)
			}
		case "weak":
			got += float64(d.weight) / 2
		}
	}
	h.Score = int(got + 0.5)
	if known > 0 {
		h.Trust = int(100*trusted/known + 0.5)
	}

	// cheapest next steps
	offered := map[string]bool{}
	for _, o := range rep.Offers {
		offered[o.Collector] = true
	}
	for _, d := range healthSlots {
		s := st[d.id]
		if s.State == "known" {
			continue
		}
		step, ok := nextStep(c, d, s, ran, offered, plat)
		if ok {
			h.Next = append(h.Next, step)
		}
	}
	sort.SliceStable(h.Next, func(i, j int) bool {
		if h.Next[i].Value != h.Next[j].Value {
			return h.Next[i].Value > h.Next[j].Value
		}
		return h.Next[i].Slot < h.Next[j].Slot
	})
	if len(h.Next) > 5 {
		h.Next = h.Next[:5]
	}
	return h
}

func activityFirst(a models.Account) string {
	if a.Activity != nil {
		return a.Activity.First
	}
	return ""
}

func activityLast(a models.Account) string {
	if a.Activity != nil {
		return a.Activity.Last
	}
	return ""
}

// nextStep proposes the cheapest collector that has not run and can fill a slot. When every such collector has already run the
// slot is left alone: asking again would not help. A wall that the page puts up (sign-in) is said, never worked around.
func nextStep(c *ctx, d slotDef, s models.HealthSlot, ran, offered map[string]bool, plat map[string]bool) (models.HealthStep, bool) {
	weight := float64(d.weight)
	if s.State == "weak" {
		weight /= 2
	}
	mods := d.modules
	if d.id == "posts" {
		mods = nil
		keys := make([]string, 0, len(plat))
		for p := range plat {
			keys = append(keys, p)
		}
		sort.Strings(keys)
		for _, p := range keys {
			if m, ok := postsModuleFor[p]; ok {
				mods = append(mods, m)
			}
		}
	}
	for _, m := range mods {
		if ran[m] {
			continue
		}
		meta := plan.Of(m)
		cost := meta.Weight
		step := models.HealthStep{Slot: d.id, Module: m, Cost: cost, OptIn: plan.IsOptional(m), Offered: offered[m], Value: weight / costValue(cost)}
		step.Text = fmt.Sprintf("%s: %s (%s, %s)", plan.CatalogOf(m).Label, d.how, cost, whereSent(meta))
		if step.OptIn {
			step.Text += "; opt-in, only if you tick it"
		}
		if d.id == "employer" || d.id == "location" {
			if blocked := signInWall(c.rep, "linkedin"); blocked != "" {
				step.Blocked = blocked
			}
		}
		return step, true
	}
	if len(mods) > 0 || d.id == "posts" {
		return models.HealthStep{}, false
	}
	return models.HealthStep{}, false
}

func whereSent(m plan.Meta) string {
	if m.SendsTo == "" {
		return "nothing leaves this machine"
	}
	return "sends to " + m.SendsTo
}

// signInWall returns a sentence when a check on the named site ended at a sign-in wall; such a slot is not obtainable without an
// account, and ARGUS does not sign in.
func signInWall(rep *models.Report, host string) string {
	for _, f := range rep.Failures {
		if (f.Cause == "sign_in" || f.Cause == "challenge") && (strings.Contains(strings.ToLower(f.URL), host) || strings.Contains(strings.ToLower(f.Source), host)) {
			return "the site shows a sign-in wall to visitors: not obtainable without signing in, which ARGUS never does"
		}
	}
	return ""
}
