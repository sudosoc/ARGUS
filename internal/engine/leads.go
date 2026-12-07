// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/siteid"
)

// Trust levels of a lead in the discovery log.
const (
	trustConfirmed = "confirmed"     // chosen by the person, stated on their own pages, or repeated by two independent collectors
	trustSingle    = "single source" // one collector's word: followed only without the approval switch
	trustLead      = "lead"          // plausible, not established (a domain named like the typed handle)
	trustWeak      = "weak"          // a search result or a link field: listed, never followed on its own
	trustGenerated = "generated"     // an address a platform made up
)

// statedByOwner are the collectors whose Strong entities come from the person's own pages or registrations: a profile's own fields, a bio
// site that links back, a company filing, a domain registration, a published key.
var statedByOwner = map[string]bool{"profiles": true, "profilecard": true, "company": true, "domain": true, "keys": true}

// leadFacts is everything the first pass and the followed leads said about one entity.
type leadFacts struct {
	modules map[string]bool // independent collectors that mention it
	sources []string        // "Source (module)" of each distinct mention, in order
	first   string          // where it was first read, with the lead it came through
	basis   string          // why a collector calls it the person's own, if it does
	owner   string          // a mention by a collector that reads the person's own pages
	strong  bool
	conf    float64 // best confidence of a weak mention (a search hit is 0.4)
}

func srcText(f models.Finding) string {
	s := f.Source
	if f.Module != "" {
		s += " (" + f.Module + ")"
	}
	if f.Via != "" {
		s += " via " + f.Via
	}
	return s
}

func (lf *leadFacts) note(f models.Finding, strong bool, basis string) {
	if lf.modules == nil {
		lf.modules = map[string]bool{}
	}
	lf.modules[f.Module] = true
	t := srcText(f)
	dup := false
	for _, s := range lf.sources {
		dup = dup || s == t
	}
	if !dup {
		lf.sources = append(lf.sources, t)
	}
	if lf.first == "" {
		lf.first = t
	}
	if strong {
		lf.strong = true
		if basis != "" && lf.basis == "" {
			lf.basis = basis
		}
		if statedByOwner[f.Module] && lf.owner == "" {
			lf.owner = t
		}
	}
	if f.Confidence > lf.conf {
		lf.conf = f.Confidence
	}
}

// leadIndex collects, for every entity of the report, who said it and how. It also adds the hosts that are only hinted at (a search
// result, a "website" field of a profile) as weak domain leads, so they are listed instead of silently dropped.
func leadIndex(rep *models.Report) map[string]*leadFacts {
	idx := map[string]*leadFacts{}
	get := func(typ, val string) *leadFacts {
		k := typ + ":" + strings.ToLower(val)
		if idx[k] == nil {
			idx[k] = &leadFacts{}
		}
		return idx[k]
	}
	for _, f := range rep.Findings {
		if f.Status != models.StatusFound && f.Status != models.StatusUncertain {
			continue
		}
		for _, ent := range f.Entities {
			get(ent.Type, ent.Value).note(f, ent.Strong, ent.Basis)
		}
		if f.Module == "dorks" && f.Details["host"] != "" {
			if d, ok := leadDomain(f.Details["host"]); ok {
				lf := get(models.EntDomain, d)
				lf.note(models.Finding{Module: f.Module, Source: "search `" + f.Source + "` via " + f.Details["engine"] + ", rank " + f.Details["rank"] + ", " + strconv.Itoa(int(f.Confidence*100+0.5)) + "%", Confidence: f.Confidence}, false, "")
			}
		}
		var sites []string
		if f.Record != nil {
			sites = append(sites, f.Record.Websites...)
		}
		for _, k := range []string{"website", "websites", "blog", "bio link", "bio links", "links"} {
			for _, v := range strings.FieldsFunc(f.Details[k], func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' }) {
				sites = append(sites, v)
			}
		}
		for _, s := range sites {
			if d, ok := leadDomain(s); ok {
				get(models.EntDomain, d).note(models.Finding{Module: f.Module, Source: "website or link field of " + f.Source, Confidence: f.Confidence}, false, "")
			}
		}
	}
	return idx
}

// leadDomain turns a host or link into the registrable domain, or false when it is a platform, a search engine or not a host.
func leadDomain(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, " \t") {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	if u, err := url.Parse(raw); err != nil || u.Hostname() == "" {
		return "", false
	}
	d, ok := intel.NormalizeDomain(siteid.RegistrableHost(raw))
	if !ok || genericHost(d) {
		return "", false
	}
	return d, true
}

var genericHosts = []string{
	"twitter.com", "x.com", "github.com", "gitlab.com", "linkedin.com", "facebook.com", "instagram.com", "youtube.com", "youtu.be", "t.me", "reddit.com",
	"medium.com", "keybase.io", "tiktok.com", "pinterest.com", "orcid.org", "wikipedia.org", "wikidata.org", "stackoverflow.com", "bsky.app",
	"google.com", "bing.com", "duckduckgo.com", "brave.com", "archive.org", "gravatar.com", "linktr.ee", "paypal.me", "paypal.com", "ko-fi.com",
	"buymeacoffee.com", "patreon.com", "discord.com", "discord.gg", "wordpress.com", "blogspot.com", "substack.com", "npmjs.com", "pypi.org",
}

func genericHost(d string) bool {
	for _, g := range genericHosts {
		if d == g || strings.HasSuffix(d, "."+g) {
			return true
		}
	}
	return false
}

// classify says how far a Strong entity can be trusted and why, in words the log can show.
func classify(typ string, lf *leadFacts) (trust, why string) {
	switch {
	case lf == nil:
		return trustSingle, "no record of where it was read"
	case lf.basis != "":
		return trustConfirmed, "chosen by the person: " + lf.basis + " (" + lf.first + ")"
	case lf.owner != "":
		return trustConfirmed, "stated on the person's own page or registration: " + lf.owner
	case len(lf.modules) >= 2:
		return trustConfirmed, fmt.Sprintf("repeated by %d independent collectors: %s", len(lf.modules), strings.Join(lf.sources, "; "))
	case typ == models.EntIP:
		return trustConfirmed, "an address in a DNS record: " + lf.first
	}
	return trustSingle, "reported by one collector only (" + lf.first + "); not chosen by the person and not repeated by a second one"
}

// weakLead is a host the run only hinted at; it is listed for approval, never followed on its own.
type weakLead struct {
	ent models.Entity
	why string
}
