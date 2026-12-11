// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"strings"

	"github.com/sudosoc/argus/internal/models"
)

// notAccounts are record platforms that describe the person without being an account of theirs (a personal site is listed as a
// website, a CV as a document, a registration record or pasted text as a source).
var notAccounts = map[string]bool{"website": true, "cv": true, "whois": true, "pasted profile": true}

// platKey reduces a platform name to letters and digits: "Stack Overflow" and "stackoverflow" are one platform.
func platKey(p string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(p) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if s := b.String(); s != "x" {
		return s
	}
	return "twitter"
}

// accountHandle is the handle of the account a record was read from: the username it gives for its own platform, the LinkedIn
// slug, or the handle in its address.
func accountHandle(r models.Record) string {
	pk := platKey(r.Platform)
	for _, u := range r.Usernames {
		if p, h, ok := strings.Cut(u, ":"); ok && h != "" && platKey(p) == pk {
			return strings.TrimPrefix(h, "@")
		}
	}
	if v := r.IDs[pk]; v != "" {
		return v
	}
	if k := acctKey(r.URL); k != "" && r.URL != "" {
		if p := strings.SplitN(k, ":", 3); len(p) == 3 && platKey(p[1]) == pk {
			return p[2]
		}
	}
	return ""
}

// pageKey is an address without scheme, "www.", query and trailing slash, for telling two readings of one page apart.
func pageKey(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.TrimSuffix(strings.TrimPrefix(u, "www."), "/")
}

// richer reports whether b says more than a (a longer text).
func richer(a, b string) bool {
	return len([]rune(strings.TrimSpace(b))) > len([]rune(strings.TrimSpace(a)))
}

// summarizeAccounts merges the records of one person into one entry per account: every reader of the same account (a profile card
// and a posts reader of the same Instagram address) adds to the same entry, and the fuller value wins (a display name the owner set
// over a page title, the longer bio, the exact number over a rounded one). Records that are not accounts (a personal site, a CV,
// a registration) are left out; they stay in Records.
func summarizeAccounts(nodes []*node, members []int) []models.AccountSummary {
	var out []models.AccountSummary
	index := map[string]int{}
	nameRankOf := map[int]int{}
	for _, i := range members {
		r := nodes[i].in.Rec
		if notAccounts[strings.ToLower(r.Platform)] || (r.URL == "" && len(r.Usernames) == 0) {
			continue
		}
		h := accountHandle(r)
		key := platKey(r.Platform) + ":" + strings.ToLower(h)
		if h == "" {
			if r.URL == "" {
				continue
			}
			key = platKey(r.Platform) + "|" + pageKey(r.URL)
		}
		// the same address read under another key (a record that only knew the address) joins the entry of that address
		if r.URL != "" {
			if k, ok := index["url|"+pageKey(r.URL)]; ok {
				if _, has := index[key]; !has {
					index[key] = k
				}
			}
		}
		pos, ok := index[key]
		if !ok {
			pos = len(out)
			index[key] = pos
			out = append(out, models.AccountSummary{Platform: r.Platform, Handle: h})
			nameRankOf[pos] = 99
		}
		if r.URL != "" {
			index["url|"+pageKey(r.URL)] = pos
		}
		a := &out[pos]
		if a.Handle == "" {
			a.Handle = h
		}
		if a.URL == "" || (r.Self && !a.Self) {
			if r.URL != "" {
				a.URL = r.URL
			}
		}
		if n := strings.TrimSpace(r.Name); n != "" {
			if rk := nameRank(r.NameKind); rk < nameRankOf[pos] || (rk == nameRankOf[pos] && richer(a.Name, n)) {
				a.Name, nameRankOf[pos] = n, rk
			}
		}
		if richer(a.Bio, r.Bio) {
			a.Bio = strings.TrimSpace(r.Bio)
		}
		if richer(a.Headline, r.Headline) {
			a.Headline = strings.TrimSpace(r.Headline)
		}
		if a.Photo == "" {
			a.Photo = r.Photo
		}
		if a.Location == "" {
			a.Location = strings.TrimSpace(r.Location)
		}
		a.Employers = unionFold(a.Employers, r.Employers)
		a.Education = unionFold(a.Education, r.Education)
		a.Websites = unionSites(a.Websites, r.Websites)
		a.Stats = models.MergeStats(a.Stats, r.Stats)
		a.Verified = a.Verified || r.Verified
		a.Private = a.Private || r.Private
		a.Self = a.Self || r.Self
		a.Readers = unionFold(a.Readers, []string{nodes[i].in.Source})
	}
	for i := range out {
		if strings.EqualFold(strings.TrimPrefix(out[i].Name, "@"), out[i].Handle) {
			out[i].Name = "" // a handle shown as a name is no display name
		}
	}
	return out
}

func unionFold(a, b []string) []string {
	for _, v := range b {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		dup := false
		for _, x := range a {
			dup = dup || strings.EqualFold(x, v)
		}
		if !dup {
			a = append(a, v)
		}
	}
	return a
}

func unionSites(a, b []string) []string {
	for _, v := range b {
		v = strings.TrimSpace(v)
		if !strings.HasPrefix(v, "http") && !strings.Contains(v, ".") {
			continue
		}
		dup := false
		for _, x := range a {
			dup = dup || pageKey(x) == pageKey(v)
		}
		if !dup {
			a = append(a, v)
		}
	}
	return a
}
