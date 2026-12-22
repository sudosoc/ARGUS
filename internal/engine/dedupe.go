// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"slices"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/siteid"
)

func familyOf(f models.Finding) string {
	if f.Module != "social" || f.Category == "toolrun" || (f.Status != models.StatusFound && f.Status != models.StatusUncertain) {
		return ""
	}
	if f.Details["username"] == "" || f.URL == "" {
		return ""
	}
	return siteid.Family(f.Source, f.URL, f.Details["username"])
}

// dedupeSiteFamilies keeps one finding per account per site. A site can have several definitions (Peoople: Star, Unicorn,
// Influencer, Creator) that all answer for the same profile; every later view, count, picture and correlation must see it once.
// The best finding stays (found over uncertain, then the higher confidence); the others are named on it.
func dedupeSiteFamilies(rep *models.Report) {
	winner := map[string]int{}
	for i, f := range rep.Findings {
		k := familyOf(f)
		if k == "" {
			continue
		}
		j, seen := winner[k]
		if !seen {
			winner[k] = i
			continue
		}
		cur := rep.Findings[j]
		if (f.Status == models.StatusFound && cur.Status != models.StatusFound) || (f.Status == cur.Status && f.Confidence > cur.Confidence) {
			winner[k] = i
		}
	}
	others := map[string][]string{}
	kept := make([]models.Finding, 0, len(rep.Findings))
	for i, f := range rep.Findings {
		k := familyOf(f)
		if k == "" || winner[k] == i {
			continue
		}
		others[k] = append(others[k], f.Source)
		rep.Findings[i].Category = "\x00dup"
	}
	if len(others) == 0 {
		return
	}
	for i, f := range rep.Findings {
		if f.Category == "\x00dup" {
			continue
		}
		if k := familyOf(f); k != "" && winner[k] == i && len(others[k]) > 0 {
			names := others[k]
			sort.Strings(names)
			d := map[string]string{}
			for a, b := range f.Details {
				d[a] = b
			}
			d["same profile as"] = strings.Join(names, ", ")
			f.Details = d
		}
		kept = append(kept, f)
	}
	rep.Findings = kept
}

// addOffer records a lead that was not followed, once.
func addOffer(rep *models.Report, o models.Offer) {
	for _, x := range rep.Offers {
		if x.Type == o.Type && strings.EqualFold(x.Value, o.Value) {
			return
		}
	}
	rep.Offers = append(rep.Offers, o)
}

// dropOffer removes a lead from the offers once it has been followed after all.
func dropOffer(rep *models.Report, typ, val string) {
	rep.Offers = slices.DeleteFunc(rep.Offers, func(o models.Offer) bool { return o.Type == typ && strings.EqualFold(o.Value, val) })
}
