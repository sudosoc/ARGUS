// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package dossier merges what the report holds about each resolved person into one list of dated, sourced facts.
// It adds no information: every line comes from an identity, an account, a finding, a picture or a correlation, and says which.
// Each line has an existence confidence (the thing was read) and a separate attribution confidence (it is this person's).
package dossier

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// maxFacts keeps a dossier readable; the full lists stay in the report.
const maxFacts = 400

// Build returns one dossier per resolved person, in the order of rep.Identities.
func Build(rep *models.Report) []models.Dossier {
	var out []models.Dossier
	observed := ""
	if !rep.FinishedAt.IsZero() {
		observed = rep.FinishedAt.UTC().Format("2006-01-02")
	}
	ev := map[string]models.Evidence{}
	for _, e := range rep.Evidence {
		ev[e.ID] = e
	}
	owner := map[string]int{} // how many people hold each record
	for _, id := range rep.Identities {
		seen := map[string]bool{}
		for _, r := range id.Records {
			if k := r.Source + "|" + r.URL; !seen[k] {
				seen[k] = true
				owner[k]++
			}
		}
	}
	for _, id := range rep.Identities {
		d := models.Dossier{Identity: id.ID, Label: id.Label, Score: id.Score, Weak: id.Weak}
		attr := id.Score
		if id.Weak {
			attr = min(attr, 0.2)
			d.Caveats = append(d.Caveats, "This person was matched only by a shared handle; most lines below may belong to someone else.")
		}
		add := func(f models.DossierFact) {
			if f.Value == "" || len(d.Facts) >= maxFacts {
				return
			}
			if f.Observed == "" {
				f.Observed = observed
			}
			d.Facts = append(d.Facts, f)
		}
		// Facts the resolver merged: their trust is the combined reliability of the platforms that state them.
		simple := func(kind string, fs []models.Fact) {
			for _, f := range fs {
				exist := 0.5
				if f.Trust > 0 {
					exist = f.Trust
				}
				if f.Confirmed {
					exist = max(exist, 0.8)
				}
				a := attr
				if f.Self {
					a = max(a, 0.5)
				}
				note := ""
				if f.Confirmed {
					note = "stated by two or more independent platforms"
				}
				add(models.DossierFact{Kind: kind, Value: f.Value, Source: strings.Join(f.Sources, ", "), Existence: round(exist), Attribution: round(a), Note: note})
			}
		}
		simple("name", id.Names)
		simple("handle", id.Usernames)
		simple("email", id.Emails)
		simple("website", id.Websites)
		simple("location", id.Locations)
		var interests []models.Fact // protected topics are not listed, as in the insights
		withheld := 0
		for _, f := range id.Interests {
			if sensitive.Is(f.Value) {
				withheld++
				continue
			}
			interests = append(interests, f)
		}
		simple("topic", interests)
		if withheld > 0 {
			d.Caveats = append(d.Caveats, fmt.Sprintf("%d stated interest(s) were left out because they concern a protected category.", withheld))
		}
		if id.Bio != "" {
			add(models.DossierFact{Kind: "bio", Value: id.Bio, Source: "resolved profile", Existence: 0.7, Attribution: round(attr)})
		}

		// Accounts of this person: matched by address, never by handle alone.
		urls := map[string]bool{}
		recs := map[string]bool{}
		for _, r := range id.Records {
			recs[r.Source+"|"+r.URL] = true
			if r.URL != "" {
				urls[norm(r.URL)] = true
			}
		}
		var mine []models.Account
		for _, a := range rep.Accounts {
			if a.URL != "" && urls[norm(a.URL)] {
				mine = append(mine, a)
			}
		}
		keys := map[string]bool{}
		for _, a := range mine {
			keys[a.Key] = true
			exist := 0.6
			if len(a.Evidence) > 0 {
				exist = 0.9
			}
			var evs []string
			evs = append(evs, a.Evidence...)
			when := observed
			for _, e := range a.Evidence {
				if x, ok := ev[e]; ok && !x.FetchedAt.IsZero() {
					when = x.FetchedAt.UTC().Format("2006-01-02")
					break
				}
			}
			base := func(kind, val, note string) {
				add(models.DossierFact{Kind: kind, Value: val, Source: a.Platform, URL: a.URL, Observed: when, Evidence: evs, Existence: exist, Attribution: round(attr), Note: note})
			}
			base("handle", "@"+a.Handle+" on "+a.Platform, "")
			if a.Name != "" {
				base("name", a.Name, "shown on the "+a.Platform+" page")
			}
			if a.Bio != "" {
				base("bio", a.Bio, "")
			}
			if a.Created != "" {
				base("created", a.Platform+" account created "+a.Created, "")
			}
			if a.Activity != nil && a.Activity.Last != "" {
				base("last_seen", a.Platform+": last public post "+a.Activity.Last, fmt.Sprintf("%d posts read", a.Activity.Posts))
			}
			for _, k := range []string{"followers", "following", "posts", "subscribers"} {
				if v := a.Numbers[k]; v != "" {
					base("followers", a.Platform+" "+k+": "+v, "")
				}
			}
			for _, e := range a.Emails {
				base("email", e, "shown on the page")
			}
			for _, t := range a.TopTags {
				if sensitive.IsTag(t.Label) {
					continue
				}
				base("topic", "#"+t.Label+" ("+strconv.Itoa(t.N)+"×)", "from copied posts; protected topics are already removed")
			}
			for _, l := range a.Links {
				note := "link on the profile (" + l.Kind + ")"
				if l.Source == "rel=me" {
					note = "rel=me link: the owner of the page claims it"
				}
				add(models.DossierFact{Kind: "website", Value: l.URL, Source: a.Platform, URL: a.URL, Observed: when, Evidence: evs, Existence: exist, Attribution: round(attr), Note: note})
			}
			for _, c := range a.Claimed {
				conf := 0.5
				note := "claimed by " + c.Via + "; the other side does not link back"
				if c.Confirmed {
					conf, note = 0.9, "claimed by "+c.Via+" and the claimed page links back"
				}
				add(models.DossierFact{Kind: "linked", Value: c.Platform + ": " + c.Handle, Source: a.Platform, URL: c.URL, Observed: when, Evidence: evs, Existence: conf, Attribution: round(min(conf, attr+0.2)), Note: note})
			}
			for _, c := range a.Changes {
				add(models.DossierFact{Kind: "change", Value: a.Platform + " " + c.Field + ": " + clip(c.Old) + " → " + clip(c.New), Source: a.Platform, URL: a.URL, Observed: c.To, Existence: 0.8, Attribution: round(attr), Note: "between readings of " + c.From + " and " + c.To})
			}
		}

		// Findings that name this person (the engine's attribution is the resolved person's score).
		for _, f := range rep.Findings {
			if f.Attribution == nil || f.Status != models.StatusFound {
				continue
			}
			if k := f.Module + ": " + f.Source + "|" + f.URL; owner[k] != 0 && !recs[k] {
				continue // another person's record
			}
			if kind := kindOfFinding(f); kind != "" {
				add(models.DossierFact{Kind: kind, Value: f.Source, Source: f.Module, URL: f.URL, Observed: observed, Evidence: f.EvidenceIDs, Existence: round(f.Confidence), Attribution: round(min(*f.Attribution, attr)), Note: f.Details["note"]})
			}
		}
		for _, t := range rep.Timeline {
			if t.URL != "" && urls[norm(t.URL)] {
				add(models.DossierFact{Kind: "event", Value: t.Event, Source: t.Source, URL: t.URL, Observed: t.Date, Existence: 0.7, Attribution: round(attr)})
			}
		}

		// Avatar clusters: pictures of this person's accounts with the same or near-same perceptual hash. Brand pictures are never grouped.
		d.Avatars = avatarClusters(rep.Photos, mine)

		// Writing style: a weak lead between two of this person's own accounts; never evidence, never a reason to merge.
		for _, c := range rep.Correlations {
			if !keys[c.A] || !keys[c.B] {
				continue
			}
			for _, s := range c.Signals {
				if s.Kind == "writing" {
					add(models.DossierFact{Kind: "style", Value: c.A + " and " + c.B + " write alike: " + s.Reason, Source: "stylometry", Observed: observed, Existence: round(min(s.Weight, 0.25)), Attribution: round(min(s.Weight, 0.25)),
						Note: "weak lead only: similar writing is common and is never proof of one author"})
				}
			}
		}
		sortFacts(d.Facts)
		out = append(out, d)
	}
	return out
}

// kindOfFinding names the dossier kind for findings that describe publications or packages authored by a person.
func kindOfFinding(f models.Finding) string {
	s := strings.ToLower(f.Source)
	switch {
	case strings.Contains(s, "dblp"), strings.Contains(s, "semantic scholar"), strings.Contains(s, "zenodo"), strings.Contains(s, "orcid"), strings.Contains(s, "openalex"), strings.Contains(s, "arxiv"):
		return "publication"
	case strings.Contains(s, "pypi"), strings.Contains(s, "crates"), strings.Contains(s, "npm"), strings.Contains(s, "rubygems"), strings.Contains(s, "nuget"), strings.Contains(s, "packagist"), strings.Contains(s, "docker hub"), strings.Contains(s, "gitlab project"):
		return "package"
	}
	return ""
}

func avatarClusters(photos []models.Photo, accts []models.Account) [][]string {
	mine := map[string]bool{}
	for _, a := range accts {
		if a.Photo != "" {
			mine[a.Photo] = true
		}
	}
	type p struct {
		url string
		h   uint64
	}
	var ps []p
	for _, ph := range photos {
		if !mine[ph.URL] || ph.Brand != "" || ph.DHash == "" {
			continue
		}
		h, err := strconv.ParseUint(ph.DHash, 16, 64)
		if err != nil {
			continue
		}
		ps = append(ps, p{ph.URL, h})
	}
	used := make([]bool, len(ps))
	var out [][]string
	for i := range ps {
		if used[i] {
			continue
		}
		grp := []string{ps[i].url}
		for j := i + 1; j < len(ps); j++ {
			if !used[j] && media.Hamming(ps[i].h, ps[j].h) <= 6 {
				used[j] = true
				grp = append(grp, ps[j].url)
			}
		}
		if len(grp) > 1 {
			out = append(out, grp)
		}
	}
	return out
}

func sortFacts(fs []models.DossierFact) {
	order := map[string]int{"name": 0, "handle": 1, "email": 2, "website": 3, "bio": 4, "location": 5, "created": 6, "last_seen": 7, "followers": 8, "topic": 9, "linked": 10, "change": 11, "package": 12, "publication": 13, "event": 14, "style": 15}
	sort.SliceStable(fs, func(i, j int) bool {
		if order[fs[i].Kind] != order[fs[j].Kind] {
			return order[fs[i].Kind] < order[fs[j].Kind]
		}
		return fs[i].Existence*fs[i].Attribution > fs[j].Existence*fs[j].Attribution
	})
}

func norm(u string) string    { return strings.TrimRight(strings.ToLower(u), "/") }
func round(x float64) float64 { return float64(int(x*100+0.5)) / 100 }
func clip(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	if s == "" {
		return "(empty)"
	}
	return s
}
