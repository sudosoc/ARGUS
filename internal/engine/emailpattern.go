// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/emailpattern"
	"github.com/sudosoc/argus/internal/models"
)

// emailPatternStage reports how a company domain writes its staff addresses when the addresses already found for it can be explained
// by names the report knows. It reads the report only; nothing is sent or tried, and an address built from the pattern is shown as a
// lead to check, never as a fact.
func (e *Engine) emailPatternStage(rep *models.Report) {
	var domains, emails, names []string
	seen := map[string]bool{}
	add := func(list *[]string, v string) {
		v = strings.TrimSpace(v)
		if k := strings.ToLower(v); v != "" && !seen[string(rune(len(*list)))+k] {
			seen[string(rune(len(*list)))+k] = true
			*list = append(*list, v)
		}
	}
	if d := strings.ToLower(rep.Target.Domain); d != "" && !strings.Contains(d, "/") {
		add(&domains, d)
	}
	for _, en := range rep.Entities {
		switch en.Type {
		case models.EntDomain:
			if en.Strong && len(domains) < 4 {
				add(&domains, strings.ToLower(en.Value))
			}
		case models.EntEmail:
			add(&emails, en.Value)
		case models.EntName:
			add(&names, en.Value)
		}
	}
	add(&names, rep.Target.FullName)
	for _, id := range rep.Identities {
		if !id.Weak {
			add(&names, id.Label)
		}
	}
	for _, a := range rep.Accounts {
		add(&names, a.Name)
	}
	for _, d := range domains {
		res, ok := emailpattern.Infer(d, emails, names)
		if !ok {
			continue
		}
		det := map[string]string{"domain": d, "pattern": res.Pattern + "@" + d, "explained": strconv.Itoa(res.Matched) + " of " + strconv.Itoa(res.Tried) + " addresses found on this domain",
			"examples": strings.Join(res.Examples, "\n"),
			"note":     "worked out from addresses already found in public sources; it is a habit of the organisation, not proof that any particular address exists"}
		if rep.Target.FullName != "" {
			if a, ok := emailpattern.Apply(res.Pattern, d, rep.Target.FullName); ok && !strings.EqualFold(a, rep.Target.Email) {
				det["address to check for "+rep.Target.FullName] = a + " (derived, not verified)"
			}
		}
		f := models.Finding{Module: "emailpattern", Source: "E-mail pattern of " + d, Category: "company", Status: models.StatusUncertain, Confidence: 0.55, Details: det, Timestamp: time.Now().UTC()}
		rep.Findings = append(rep.Findings, f)
		if e.OnFinding != nil {
			e.OnFinding(f)
		}
	}
}
