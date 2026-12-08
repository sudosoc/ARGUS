// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
)

// Limits of the name and handle pivots. A name is searched by a handful of light collectors; a derived handle runs the username
// collectors, which are heavy, so far fewer of those are allowed.
const (
	maxNamePivots     = 2 // names followed in one run
	maxDerivedHandles = 4 // derived handles checked in one run
	derivedConfCap    = 0.45
	trustDerived      = "derived" // a guess built from a confirmed name or address: checked, never trusted, followed one round only
	trustCorroborated = "confirmed"
)

// nameCandidate is a name the run found, judged for following.
type nameCandidate struct {
	name    string
	ctx     models.Target
	source  string
	why     string // why it is followed, or why it is held
	holdWhy string // non-empty = not followed
	handles []string
	emails  []string
}

func normName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func nameKey(s string) string { return models.EntName + ":" + normName(s) }

// nameLeads reads the people resolved so far and returns the names worth searching: a name the person wrote on a profile that ties to
// what was typed, or that two independent platforms state. It never returns a name the operator typed, and never a name of someone
// the resolver cannot tell apart from other candidates. A name that is common, short, or has only one weak source comes back with
// holdWhy set: it is offered for approval, never followed. Candidates are ordered best first and not yet marked seen.
func (e *Engine) nameLeads(rep *models.Report, seen map[string]bool) []nameCandidate {
	res := identity.ResolveFindingsWith(rep.Findings, rep.Target, nil, identity.Options{Never: rep.Splits})
	if len(res.Identities) == 0 {
		return nil
	}
	id := res.Identities[0]
	if id.Weak {
		return nil
	}
	tied := len(id.Matched) > 0
	var out []nameCandidate
	taken := map[string]bool{}
	for _, f := range id.Names {
		name := strings.Join(strings.Fields(f.Value), " ")
		if name == "" || seen[nameKey(name)] || taken[normName(name)] {
			continue
		}
		if rep.Target.FullName != "" && identity.MatchNames(rep.Target.FullName, name) != identity.NameNone {
			continue // the name the operator typed is already searched
		}
		if looksLikeHandle(name, id) {
			continue
		}
		taken[normName(name)] = true
		c := nameCandidate{name: name, source: nameSource(f, id)}
		own := f.Self && (f.Kind == "profile" || f.Kind == "title")
		switch {
		case res.Ambiguous:
			c.holdWhy = "several people plausibly match what you entered, so it is not known whose name this is"
		case !tied:
			c.holdWhy = "the profile that states it is not tied to anything you entered (no matching handle, address or link)"
		case !f.Confirmed && !own:
			c.holdWhy = "stated by one source only and not by the owner themself (" + strings.Join(f.Sources, ", ") + ")"
		}
		if common, why := intel.CommonName(name); common && c.holdWhy == "" {
			c.holdWhy = "too common to search on its own: " + why
		}
		switch {
		case c.holdWhy != "":
		case f.Confirmed:
			c.why = fmt.Sprintf("a name stated by %d independent platforms (%s) on a profile tied to what you entered; searched with its place, employer and handles as context. Similarity is not proof of identity", len(f.Sources), strings.Join(f.Sources, ", "))
		default:
			c.why = fmt.Sprintf("the name the owner wrote on their own %s profile, which is tied to what you entered; searched with its place, employer and handles as context. Similarity is not proof of identity", strings.Join(f.Sources, ", "))
		}
		c.ctx = models.Target{FullName: name, Location: rep.Target.Location, Company: rep.Target.Company}
		var ctx []string
		trusted := func(fs []models.Fact) string {
			for _, x := range fs {
				if x.Self || x.Confirmed {
					return x.Value
				}
			}
			return ""
		}
		if c.ctx.Location == "" {
			c.ctx.Location = trusted(id.Locations)
		}
		if c.ctx.Company == "" {
			c.ctx.Company = trusted(id.Employers)
		}
		if c.ctx.Location != "" {
			ctx = append(ctx, "location:"+c.ctx.Location)
		}
		if c.ctx.Company != "" {
			ctx = append(ctx, "employer:"+c.ctx.Company)
		}
		for _, em := range id.Emails {
			if _, d, ok := strings.Cut(strings.ToLower(em.Value), "@"); ok && (em.Self || em.Confirmed) {
				c.emails = append(c.emails, strings.ToLower(em.Value))
				if !intel.IsFreeMail(d) && !intel.IsDisposable(d) {
					ctx = append(ctx, "email-domain:"+d)
				}
			}
		}
		for _, u := range id.Usernames {
			if _, h, ok := strings.Cut(u.Value, ":"); ok && len(c.handles) < 4 {
				c.handles = append(c.handles, strings.TrimPrefix(h, "@"))
				ctx = append(ctx, "handle:"+strings.TrimPrefix(h, "@"))
			}
		}
		c.ctx.Context = dedupeStrings(ctx)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return (out[i].holdWhy == "") && (out[j].holdWhy != "") })
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	return out
}

func looksLikeHandle(name string, id models.Identity) bool {
	if strings.ContainsAny(name, " \t") {
		return false
	}
	for _, u := range id.Usernames {
		_, h, _ := strings.Cut(u.Value, ":")
		if strings.EqualFold(strings.TrimPrefix(h, "@"), name) {
			return true
		}
	}
	return false
}

func nameSource(f models.Fact, id models.Identity) string {
	kind := f.Kind
	if kind == "" {
		kind = "profile"
	}
	return fmt.Sprintf("name “%s” (%s name on %s, person #%d)", f.Value, kind, strings.Join(f.Sources, ", "), id.ID)
}

// derivedHandles builds the few handles a person who chose this name or address may also use elsewhere (firstlast, first.last,
// flast, the e-mail's own name) and returns the ones not yet searched. They are guesses: the caller runs them through the username
// collectors (which reject pages that do not name the handle) and marks every result derived and low confidence.
func derivedHandles(c nameCandidate, t models.Target, seen map[string]bool) []string {
	var cands []string
	for _, em := range c.emails {
		local, _, _ := strings.Cut(em, "@")
		if plus := strings.IndexByte(local, '+'); plus > 0 {
			local = local[:plus]
		}
		cands = append(cands, localVariants(local)...)
	}
	var parts []string
	for _, p := range strings.Fields(c.name) {
		if s := asciiLower(p); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) >= 2 {
		f, l := parts[0], parts[len(parts)-1]
		cands = append(cands, f+l, f+"."+l, f[:1]+l, f+"_"+l)
	}
	known := map[string]bool{}
	for _, h := range t.Usernames() {
		known[strings.ToLower(h)] = true
	}
	for _, h := range c.handles {
		known[strings.ToLower(h)] = true
	}
	var out []string
	for _, h := range cands {
		h = strings.ToLower(strings.TrimSpace(h))
		k := models.EntUsername + ":" + h
		if len([]rune(h)) < 6 || known[h] || seen[k] || len(plan.UsernameWarnings(h)) > 0 {
			continue
		}
		if gen, _ := intel.GeneratedHandle(h); gen {
			continue
		}
		known[h] = true
		out = append(out, h)
	}
	return out
}

// quarantine marks the findings a lead produced as lower grade: nothing they mention is followed further, and a derived handle's
// results carry a capped confidence. It is applied to findings from index `from` that came through via.
func quarantine(rep *models.Report, from int, via, note string, capConf float64) {
	for i := from; i < len(rep.Findings); i++ {
		f := &rep.Findings[i]
		if f.Via != via {
			continue
		}
		if f.Details == nil {
			f.Details = map[string]string{}
		}
		f.Details["found by"] = note
		if capConf > 0 && f.Confidence > capConf {
			f.Confidence = capConf
		}
		if len(f.Entities) > 0 {
			es := make([]models.Entity, len(f.Entities))
			copy(es, f.Entities)
			for j := range es {
				es[j].Strong = false
			}
			f.Entities = es
		}
	}
}
