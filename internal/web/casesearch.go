// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/models"
)

// caseHit is one place a search text appears in a saved case.
type caseHit struct {
	Case    string `json:"case"`
	Title   string `json:"title"`
	At      string `json:"at"`
	Where   string `json:"where"` // target | entity | account | person | post | note | finding
	Snippet string `json:"snippet"`
}

const (
	minSearch   = 3
	maxSearch   = 120
	maxHits     = 200
	maxPerCase  = 8
	maxPostScan = 2000
)

func snippet(s, q string) (string, bool) {
	// Lower-casing can change a character's length (U+023A), so offsets from the lower-cased copy are mapped back to the original.
	var low strings.Builder
	var back []int // for each byte of low, the byte offset of its character in s
	for off, r := range s {
		l := strings.ToLower(string(r))
		for range l {
			back = append(back, off)
		}
		low.WriteString(l)
	}
	j := strings.Index(low.String(), q)
	if j < 0 {
		return "", false
	}
	i := back[j]
	start := i - 40
	if start < 0 {
		start = 0
	}
	end := i + len(q) + 60
	if end > len(s) {
		end = len(s)
	}
	for start > 0 && !utf8.RuneStart(s[start]) {
		start--
	}
	for end < len(s) && !utf8.RuneStart(s[end]) {
		end++
	}
	out := strings.Join(strings.Fields(s[start:end]), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(s) {
		out += "…"
	}
	return out, true
}

// searchReport lists where q (already lower-case) appears in one case, a few places at most.
func searchReport(rep *models.Report, q string) []caseHit {
	var out []caseHit
	add := func(where, text string) {
		if len(out) >= maxPerCase {
			return
		}
		if sn, ok := snippet(text, q); ok {
			out = append(out, caseHit{Where: where, Snippet: sn})
		}
	}
	t := rep.Target
	for _, v := range []string{t.FullName, t.Username, t.Email, t.Phone, t.Domain, t.IP, t.Company, t.Alias, t.ASN, t.Wallet} {
		add("target", v)
	}
	for _, e := range rep.Entities {
		add("entity", e.Type+": "+e.Value)
	}
	for _, a := range rep.Accounts {
		add("account", a.Platform+" "+a.Handle+" "+a.Name+" "+a.URL)
		add("account", a.Bio)
		for _, e := range a.Emails {
			add("account", e)
		}
	}
	for _, id := range rep.Identities {
		add("person", id.Label)
	}
	for i, p := range rep.Posts {
		if i >= maxPostScan {
			break
		}
		add("post", p.Text)
	}
	for _, n := range rep.Notes {
		add("note", n)
	}
	for _, f := range rep.Findings {
		if f.Status == models.StatusFound {
			add("finding", f.Source+" "+f.URL)
		}
	}
	return out
}

// search looks through every saved case. It is local: nothing leaves this machine.
func (c *caseStore) search(q string) []caseHit {
	q = strings.ToLower(strings.TrimSpace(q))
	out := []caseHit{}
	if len(q) < minSearch || len(q) > maxSearch {
		return out
	}
	for _, info := range c.list() {
		rep, err := c.load(info.ID)
		if err != nil {
			continue
		}
		for _, h := range searchReport(rep, q) {
			h.Case, h.Title, h.At = info.ID, info.Title, info.At
			out = append(out, h)
			if len(out) >= maxHits {
				return out
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

func (s *Server) handleCaseSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len(strings.TrimSpace(q)) < minSearch {
		writeErr(w, http.StatusBadRequest, "type at least 3 characters")
		return
	}
	writeJSON(w, http.StatusOK, s.cases.search(q))
}
