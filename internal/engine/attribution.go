// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"github.com/sudosoc/argus/internal/models"
)

// impliesPerson reports whether a finding says "this account belongs to someone": its confidence then only says the page exists,
// not whose it is.
func impliesPerson(f models.Finding) bool {
	if f.Status != models.StatusFound && f.Status != models.StatusUncertain {
		return false
	}
	if f.Record != nil {
		return true
	}
	switch f.Module {
	case "social", "profiles", "profilecard", "people":
		return f.URL != "" && f.Category != "toolrun"
	}
	return false
}

// attributionStage separates "this exists" (Finding.Confidence) from "this belongs to the subject" (Finding.Attribution): a finding
// that implies a person gets the score of the resolved person that contains its record, and none when no resolved person does.
func (e *Engine) attributionStage(rep *models.Report) {
	score := map[string]float64{}
	for _, id := range rep.Identities {
		for _, r := range id.Records {
			for _, k := range []string{r.Source + "|" + r.URL, r.Source + "|"} {
				if id.Score > score[k] {
					score[k] = id.Score
				}
			}
		}
	}
	for i := range rep.Findings {
		f := &rep.Findings[i]
		if !impliesPerson(*f) {
			continue
		}
		src := f.Module + ": " + f.Source
		v, ok := score[src+"|"+f.URL]
		if !ok && f.URL == "" { // a finding with its own address never borrows the score of another account of the same source
			v, ok = score[src+"|"]
		}
		if ok {
			a := v
			f.Attribution = &a
		}
	}
}
