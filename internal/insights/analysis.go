// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"github.com/sudosoc/argus/internal/correlate"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// BuildAnalysis derives what the report cannot say about itself: the pairs of accounts that were not linked and what would link them,
// the contradictions between pieces of evidence, and how complete the case is. It reads the report only; it fetches nothing.
func BuildAnalysis(rep *models.Report) *models.Analysis {
	c := &ctx{rep: rep, hits: rep.Hits()}
	for i := range rep.Identities {
		if !rep.Identities[i].Weak && (rep.Identities[i].Primary || c.primary == nil) {
			c.primary = &rep.Identities[i]
			if rep.Identities[i].Primary {
				break
			}
		}
	}
	return analysisOf(c)
}

func analysisOf(c *ctx) *models.Analysis {
	a := &models.Analysis{
		NearMisses:     correlate.NearMisses(c.rep),
		Contradictions: contradictions(c),
		Health:         healthOf(c),
	}
	sensitive.Scrub(a, c.own()...)
	if len(a.NearMisses) == 0 && len(a.Contradictions) == 0 && a.Health == nil {
		return nil
	}
	return a
}
