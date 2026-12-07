// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// EvidenceSchema names the layout of the evidence package so a reader can check what it is holding.
const EvidenceSchema = "argus.evidence/1"

// evidencePackage is the structured evidence export: every account with its fields and the evidence ids they came from, every
// piece of evidence with its hash, the correlations with weighted signals, the relations, and the public posts. Each field can be
// traced to a page: account.evidence -> evidence[].url, sha256, fetched_at.
type evidencePackage struct {
	Schema       string               `json:"schema"`
	Tool         string               `json:"tool"`
	Version      string               `json:"version"`
	GeneratedAt  time.Time            `json:"generated_at"`
	Target       models.Target        `json:"target"`
	Integrity    *models.Integrity    `json:"integrity,omitempty"` // the report's own digest: if it differs from the report, something was edited
	Notes        []string             `json:"notes"`
	Evidence     []models.Evidence    `json:"evidence"`
	Accounts     []models.Account     `json:"accounts"`
	Correlations []models.Correlation `json:"correlations"`
	Relations    []models.Relation    `json:"relations"`
	Posts        []models.Post        `json:"posts"`
	PostSources  []models.PostSource  `json:"post_sources"`
}

func writeEvidence(w io.Writer, r *models.Report) error {
	nz := func(v []string) []string {
		if v == nil {
			return []string{}
		}
		return v
	}
	p := evidencePackage{Schema: EvidenceSchema, Tool: r.Tool, Version: r.Version, GeneratedAt: time.Now().UTC(), Target: r.Target, Integrity: r.Integrity,
		Notes: nz([]string{
			"Everything here was read from public pages without signing in. Each evidence item records the address, the time, the HTTP status, the access result and a SHA-256 of the body that was read.",
			"An access result other than ok (sign-in page, rate limit, block…) means the page could not be read; it does not show that an account does not exist.",
			"Correlations are leads: similarity is not proof of identity. Each signal says how much it weighs, where it came from and why.",
		}),
		Evidence: r.Evidence, Accounts: r.Accounts, Correlations: r.Correlations, Relations: r.Relations, Posts: r.Posts, PostSources: r.PostSources}
	if p.Evidence == nil {
		p.Evidence = []models.Evidence{}
	}
	if p.Accounts == nil {
		p.Accounts = []models.Account{}
	}
	if p.Correlations == nil {
		p.Correlations = []models.Correlation{}
	}
	if p.Relations == nil {
		p.Relations = []models.Relation{}
	}
	if p.Posts == nil {
		p.Posts = []models.Post{}
	}
	if p.PostSources == nil {
		p.PostSources = []models.PostSource{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(p)
}

// writeAccountsCSV lists the accounts, one per row.
func writeAccountsCSV(w io.Writer, r *models.Report) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"key", "platform", "handle", "url", "name", "bio", "photo", "created", "verified", "private", "followers", "following", "posts_read", "first_post", "last_post",
		"engagement_rate", "claimed_accounts", "links", "changes", "correlated_with", "evidence_ids"})
	corr := map[string][]string{}
	for _, c := range r.Correlations {
		corr[c.A] = append(corr[c.A], fmt.Sprintf("%s (%s %.0f%%)", c.B, c.Verdict, c.Score*100))
		corr[c.B] = append(corr[c.B], fmt.Sprintf("%s (%s %.0f%%)", c.A, c.Verdict, c.Score*100))
	}
	for _, a := range r.Accounts {
		var claimed, links, changes []string
		for _, c := range a.Claimed {
			claimed = append(claimed, c.Platform+":"+c.Handle)
		}
		for _, l := range a.Links {
			links = append(links, l.URL)
		}
		for _, c := range a.Changes {
			changes = append(changes, c.Field+" ("+c.From+" → "+c.To+")")
		}
		var posts, first, last, rate string
		if a.Activity != nil {
			posts, first, last = fmt.Sprint(a.Activity.Posts), a.Activity.First, a.Activity.Last
			if a.Activity.EngagementRate > 0 {
				rate = fmt.Sprintf("%.4f", a.Activity.EngagementRate)
			}
		}
		sort.Strings(corr[a.Key])
		row := []string{a.Key, a.Platform, a.Handle, a.URL, a.Name, strings.ReplaceAll(a.Bio, "\n", " "), a.Photo, a.Created, fmt.Sprint(a.Verified), fmt.Sprint(a.Private),
			a.Numbers["followers"], a.Numbers["following"], posts, first, last, rate, strings.Join(claimed, "; "), strings.Join(links, "; "), strings.Join(changes, "; "),
			strings.Join(corr[a.Key], "; "), strings.Join(a.Evidence, " ")}
		for i := range row {
			row[i] = csvSafe(row[i]) // scraped text is attacker-controlled
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	return cw.Error()
}
