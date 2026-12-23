// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"fmt"
	"sort"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
)

const maxNearMisses = 60

// verdictLevel orders the verdicts.
func verdictLevel(v string) int {
	switch v {
	case "same":
		return 4
	case "likely":
		return 3
	case "possible":
		return 2
	case "weak":
		return 1
	}
	return 0
}

// hypothesis is a piece of evidence that is not there yet, with the collector that could look for it.
type hypothesis struct {
	kind, module, code string
	effort             int // how hard it is to find, whatever the collector costs: a picture is already there, a shared key is rare
	sig                models.CorrSignal
	how                func(a, b models.Account) (string, []string)
	applies            func(ix *index, a, b models.Account, sigs []models.CorrSignal) bool
}

func hasSignal(sigs []models.CorrSignal, kind string) bool {
	for _, s := range sigs {
		if s.Kind == kind {
			return true
		}
	}
	return false
}

// hypotheses are the pieces of evidence that would make a lead stronger. Their weights are the ones pair() uses for the real thing
// (a picture 0.5, a one-way cross-reference 0.55, a shared personal site 0.5, a shared identifier 0.85), so the gain is what the
// real scoring would give.
var hypotheses = []hypothesis{
	{kind: "image", module: "images", code: "need-image", effort: 1,
		sig: models.CorrSignal{Kind: "image", Weight: 0.5, Class: models.ClassCopyable},
		applies: func(ix *index, a, b models.Account, sigs []models.CorrSignal) bool {
			_, ha := ix.hash[a.Photo]
			_, hb := ix.hash[b.Photo]
			return !hasSignal(sigs, "image") && !(ha && hb) // both pictures already compared: they differ
		},
		how: func(a, b models.Account) (string, []string) {
			return fmt.Sprintf("a profile picture on both that matches (fetch the pictures of @%s on %s and @%s on %s)", a.Handle, a.Platform, b.Handle, b.Platform), []string{a.Key, b.Key}
		}},
	{kind: "cross-reference", module: "profilecard", code: "need-cross-reference", effort: 2,
		sig: models.CorrSignal{Kind: "cross-reference", Weight: 0.55, Class: models.ClassOwner},
		applies: func(ix *index, a, b models.Account, sigs []models.CorrSignal) bool {
			return !hasSignal(sigs, "cross-reference")
		},
		how: func(a, b models.Account) (string, []string) {
			return fmt.Sprintf("either profile linking to the other (read the bio and links of @%s on %s and @%s on %s; no link was found)", a.Handle, a.Platform, b.Handle, b.Platform), []string{a.Key, b.Key}
		}},
	{kind: "link", module: "profilecard", code: "need-link", effort: 3,
		sig: models.CorrSignal{Kind: "link", Weight: 0.5, Class: models.ClassCopyable},
		applies: func(ix *index, a, b models.Account, sigs []models.CorrSignal) bool {
			return !hasSignal(sigs, "link")
		},
		how: func(a, b models.Account) (string, []string) {
			return "the same personal site or link page listed on both profiles", []string{a.Key, b.Key}
		}},
	{kind: "identifier", module: "footprint", code: "need-identifier", effort: 4,
		sig: models.CorrSignal{Kind: "identifier", Weight: 0.85, Class: models.ClassOwner},
		applies: func(ix *index, a, b models.Account, sigs []models.CorrSignal) bool {
			return !hasSignal(sigs, "identifier")
		},
		how: func(a, b models.Account) (string, []string) {
			return "the same public e-mail address, phone number or key on both accounts", []string{a.Key, b.Key}
		}},
}

// needsFor works out which missing piece of evidence would move a pair furthest for the least effort. The gain of each is a re-run of
// combine and verdictFor with the signal added, so it follows the real rules.
func needsFor(ix *index, a, b models.Account, sigs []models.CorrSignal, score float64) []models.Need {
	cur := verdictFor(score, sigs)
	var out []models.Need
	efforts := map[string]int{}
	for _, h := range hypotheses {
		if !h.applies(ix, a, b, sigs) {
			continue
		}
		with := append(append([]models.CorrSignal{}, sigs...), h.sig)
		ns, _ := combine(with)
		reaches := verdictFor(ns, with)
		if ns-score < 0.05 {
			continue
		}
		cost := "manual"
		if h.module != "" {
			cost = plan.Of(h.module).Weight
		}
		how, args := h.how(a, b)
		efforts[h.kind] = h.effort
		out = append(out, models.Need{Kind: h.kind, Gain: round2(ns - score), Score: ns, Reaches: reaches, Module: h.module, Cost: cost, Code: h.code, Args: args, How: how})
	}
	sort.SliceStable(out, func(i, j int) bool {
		fi, fj := verdictLevel(out[i].Reaches) > verdictLevel(cur), verdictLevel(out[j].Reaches) > verdictLevel(cur)
		if fi != fj {
			return fi // evidence that changes the verdict first
		}
		if ei, ej := efforts[out[i].Kind], efforts[out[j].Kind]; ei != ej {
			return ei < ej // then the easiest to find
		}
		if out[i].Gain != out[j].Gain {
			return out[i].Gain > out[j].Gain
		}
		return out[i].Kind < out[j].Kind
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// NearMisses lists the pairs of accounts that Run did not list although they share something, each with what was found, why it was
// left out and the cheapest evidence that would change that. A pair with a signal against it is not listed here (nothing is missing).
// At most 60, closest to a verdict first.
func NearMisses(rep *models.Report) []models.NearMiss {
	acc := rep.Accounts
	if len(acc) < 2 {
		return nil
	}
	ix := newIndex(rep)
	var out []models.NearMiss
	for i := 0; i < len(acc); i++ {
		for j := i + 1; j < len(acc); j++ {
			if acc[i].Org != "" || acc[j].Org != "" || !ix.related(i, j) {
				continue
			}
			c, d := evaluate(ix, acc[i], acc[j])
			if d != dropBelow && d != dropHandle {
				continue
			}
			if hasSignal(c.Signals, "against") {
				continue
			}
			if top := c.Signals[0]; len(c.Signals) == 1 && top.Weight < 0.15 {
				continue // a three-letter handle is noise, not a near miss
			}
			nm := models.NearMiss{A: c.A, B: c.B, Score: c.Score, Signals: c.Signals}
			switch d {
			case dropHandle:
				nm.Dropped = "handle-only"
				nm.Why = fmt.Sprintf("only a shared username or a similar one stands behind it (%.2f): the same handle belongs to different people on many sites", c.Score)
			default:
				nm.Dropped = "below-listing"
				nm.Why = fmt.Sprintf("the evidence found is worth %.2f, under the %.2f a pair needs to be listed", c.Score, minListed)
			}
			nm.Needs = needsFor(ix, acc[i], acc[j], c.Signals, c.Score)
			out = append(out, nm)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].A+out[i].B < out[j].A+out[j].B
	})
	if len(out) > maxNearMisses {
		out = out[:maxNearMisses]
	}
	return out
}
