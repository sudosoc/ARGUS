// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

const inferCaveat = "A reading of public evidence, not proof of identity: similarity and shared words are never a verdict. Check the evidence before relying on it."

// inferStage draws the conclusions the collected evidence supports and lists each with its evidence ids and a confidence. It adds no
// collection and never merges anything: the resolver and correlator own that. Protected topics are scrubbed from the text.
func (e *Engine) inferStage(rep *models.Report) {
	var out []models.Inference
	add := func(kind, stmt string, conf float64, ev, basis []string) {
		sort.Strings(basis)
		out = append(out, models.Inference{ID: fmt.Sprintf("i%d", len(out)+1), Kind: kind, Statement: stmt, Confidence: minF64(conf, 0.95),
			Evidence: dedupeStrings(ev), Basis: dedupeStrings(basis), Caveat: inferCaveat})
	}
	acc := map[string]models.Account{}
	for _, a := range rep.Accounts {
		acc[a.Key] = a
	}
	// accounts that state each other are one owner's, by the owners' own statements
	for _, c := range rep.Correlations {
		if c.Verdict != "same" && c.Verdict != "likely" {
			continue
		}
		var why []string
		for _, s := range c.Signals {
			if (s.Kind == "cross-reference" || s.Kind == "identifier") && s.Weight >= 0.8 {
				why = append(why, s.Reason)
			}
		}
		if len(why) == 0 {
			continue
		}
		a, b := acc[c.A], acc[c.B]
		add("same-owner", fmt.Sprintf("%s and %s are very probably run by the same owner: %s", c.A, c.B, strings.Join(why, "; ")), c.Score,
			append(append([]string{}, a.Evidence...), b.Evidence...), why)
	}
	res := identity.ResolveFindingsWith(rep.Findings, rep.Target, nil, identity.Options{Never: rep.Splits})
	if len(res.Identities) > 0 && !res.Ambiguous {
		id := res.Identities[0]
		// the evidence of a statement is the pages that state it: the records of the platforms that do, found or uncertain, by address
		src := func(refs []models.RecordRef, platforms []string) (ev []string) {
			want := map[string]bool{}
			for _, r := range refs {
				if slices.Contains(platforms, r.Platform) {
					want[r.Source+"|"+r.URL] = true
				}
			}
			for _, f := range rep.Findings {
				if f.Status != models.StatusFound && f.Status != models.StatusUncertain {
					continue
				}
				u := f.URL
				if f.Record != nil {
					u = f.Record.URL
				}
				if want[f.Module+": "+f.Source+"|"+u] || want[f.Module+": "+f.Source+"|"] {
					ev = append(ev, f.EvidenceIDs...)
				}
			}
			return
		}
		for _, n := range id.Names {
			if len(n.Sources) >= 2 {
				conf := 0.3 + 0.15*float64(len(n.Sources))
				if common, _ := intel.CommonName(n.Value); common {
					conf -= 0.2
				}
				add("name-on-platforms", fmt.Sprintf("The name “%s” appears on %d platforms (%s) in the profiles resolved as one person.", n.Value, len(n.Sources), strings.Join(n.Sources, ", ")),
					conf, src(id.Records, n.Sources), n.Sources)
			}
		}
		for _, em := range id.Emails {
			_, d, ok := strings.Cut(strings.ToLower(em.Value), "@")
			if !ok || intel.IsFreeMail(d) || intel.IsDisposable(d) {
				continue
			}
			label := strings.Split(d, ".")[0]
			for _, emp := range id.Employers {
				if len(label) >= 4 && strings.Contains(strings.Map(lowerAlnum, emp.Value), label) {
					conf := 0.5
					if emp.Confirmed || emp.Self {
						conf = 0.65
					}
					add("employer-domain", fmt.Sprintf("The e-mail domain %s probably belongs to the employer “%s”, which the same profile states.", d, emp.Value), conf, src(id.Records, append(append([]string{}, em.Sources...), emp.Sources...)), append(append([]string{}, em.Sources...), emp.Sources...))
					break
				}
			}
		}
	}
	if len(out) == 0 {
		return
	}
	var own []string // the person's own names and handles are not protected topics when they happen to be words like Islam or Christian
	own = append(own, rep.Target.FullName, rep.Target.Username, rep.Target.Alias)
	if len(res.Identities) > 0 {
		for _, n := range res.Identities[0].Names {
			own = append(own, n.Value)
		}
	}
	sensitive.Scrub(&out, own...)
	rep.Inferences = out
}

func lowerAlnum(r rune) rune {
	switch {
	case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		return r
	case r >= 'A' && r <= 'Z':
		return r + 32
	}
	return -1
}

func minF64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
