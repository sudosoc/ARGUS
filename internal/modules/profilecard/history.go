// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// WaybackBase is the Internet Archive's address; tests point it at a local server.
var WaybackBase = "https://web.archive.org"

const (
	maxHistoryPages     = 6 // profile pages of the best-matching person whose history is read
	maxHistorySnapshots = 3 // oldest, one in the middle, newest
)

// HistoryEnricher reads old copies of the best-matching person's own profile pages from the Internet Archive and records
// the display name, bio, numbers and links each copy showed, with its date. It runs after the people are resolved, only
// when profilecard ran; the caller adds it only when Wayback reads are allowed. Old values are dated history, never the
// person's current details, so the findings carry no Record.
func HistoryEnricher() engine.Enricher {
	return engine.Enricher{Module: "profilecard", Late: true, Run: history}
}

// historyPages picks the own profile pages (Self records with a web address) of the best-matching person.
func historyPages(rep *models.Report) []models.RecordRef {
	if len(rep.Identities) == 0 {
		return nil
	}
	ids := append([]models.Identity(nil), rep.Identities...)
	sort.SliceStable(ids, func(i, j int) bool {
		if ids[i].Primary != ids[j].Primary {
			return ids[i].Primary
		}
		return ids[i].Score > ids[j].Score
	})
	best := ids[0]
	if best.Weak {
		return nil
	}
	seen := map[string]bool{}
	var out []models.RecordRef
	for _, r := range best.Records {
		u, err := url.Parse(r.URL)
		if !r.Self || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		if strings.Contains(u.Host, "web.archive.org") {
			continue
		}
		k := norm(r.URL)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
		if len(out) >= maxHistoryPages {
			break
		}
	}
	return out
}

// snapshots lists the dates (14-digit timestamps) the archive holds a good copy of the page for, one per month.
func snapshots(ctx context.Context, c *httpx.Client, page string) []string {
	q := url.Values{"url": {page}, "output": {"json"}, "fl": {"timestamp"}, "filter": {"statuscode:200"}, "collapse": {"timestamp:6"}, "limit": {"500"}}
	resp, err := c.Do(ctx, httpx.Request{URL: WaybackBase + "/cdx/search/cdx?" + q.Encode(), Timeout: 30 * time.Second})
	if err != nil || resp.StatusCode != 200 {
		return nil
	}
	var rows [][]string
	if json.Unmarshal(resp.Body, &rows) != nil || len(rows) < 2 {
		return nil
	}
	var ts []string
	for _, r := range rows[1:] {
		if len(r) > 0 && len(r[0]) >= 8 {
			ts = append(ts, r[0])
		}
	}
	return pickSnapshots(ts)
}

// pickSnapshots keeps the oldest, one from the middle and the newest.
func pickSnapshots(ts []string) []string {
	sort.Strings(ts)
	if len(ts) <= maxHistorySnapshots {
		return ts
	}
	return []string{ts[0], ts[len(ts)/2], ts[len(ts)-1]}
}

// specFor finds the profilecard spec whose site the page is on, and the handle in the page's path.
func specFor(page string) (spec, string, bool) {
	u, err := url.Parse(page)
	if err != nil {
		return spec{}, "", false
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	handle := strings.TrimPrefix(parts[len(parts)-1], "@")
	for _, sp := range specs {
		if strings.TrimPrefix(hostOf(sp.url("x")), "www.") == h {
			return sp, handle, true
		}
	}
	return spec{name: h, parse: parseOG}, handle, false
}

// snapshotLine says what one archived copy showed, in one line.
func snapshotLine(cd card) string {
	var parts []string
	if cd.Name != "" {
		parts = append(parts, "name: "+clip(cd.Name, 80))
	}
	if cd.Bio != "" {
		parts = append(parts, "bio: "+clip(cd.Bio, 200))
	}
	var keys []string
	for k := range cd.Numbers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, cd.Numbers[k]+" "+k)
	}
	if len(cd.Links) > 0 {
		parts = append(parts, "links: "+strings.Join(first(cd.Links, 5), ", "))
	}
	return strings.Join(parts, " · ")
}

func isoTS(ts string) string { return ts[:4] + "-" + ts[4:6] + "-" + ts[6:8] }

func history(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding)) {
	current := map[string]*models.Record{}
	for i := range rep.Findings {
		if r := rep.Findings[i].Record; r != nil && r.URL != "" {
			current[norm(r.URL)] = r
		}
	}
	for _, ref := range historyPages(rep) {
		if ctx.Err() != nil {
			return
		}
		sp, handle, known := specFor(ref.URL)
		var lines []string
		var oldNames, oldLinks []string
		var dates, stamps []string
		for _, ts := range snapshots(ctx, c, ref.URL) {
			resp, err := c.Do(ctx, httpx.Request{URL: WaybackBase + "/web/" + ts + "id_/" + ref.URL, Timeout: 30 * time.Second, MaxBody: 2 << 20})
			if err != nil || resp.StatusCode != 200 {
				continue
			}
			doc := string(resp.Body)
			raw := sp.parse(doc, handle)
			if known && siteWall(sp, raw, doc) {
				continue // an archived sign-in page is not the person's history
			}
			cd := tidy(raw, sp)
			if cd.empty() || (known && isWall(sp, cd, doc)) || notAProfile.MatchString(cd.Name) {
				continue
			}
			cd.Links = ownLinks(dedupe(cd.Links), ref.URL, sp.name)
			line := snapshotLine(cd)
			if line == "" {
				continue
			}
			dates, stamps = append(dates, isoTS(ts)), append(stamps, ts)
			lines = append(lines, "as of "+isoTS(ts)+": "+line)
			if cd.Name != "" {
				oldNames = append(oldNames, cd.Name)
			}
			oldLinks = append(oldLinks, cd.Links...)
		}
		if len(lines) == 0 {
			continue
		}
		platform := ref.Platform
		if platform == "" {
			platform = sp.name
		}
		d := map[string]string{"page": ref.URL, "snapshots read": strings.Join(dates, ", "), "history": strings.Join(lines, "; "),
			"note": "what archived copies of this page showed on those dates; they are not the account's current details"}
		if cur := current[norm(ref.URL)]; cur != nil {
			var changed []string
			for _, n := range uniqueNames(oldNames) {
				if cur.Name != "" && !strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(cur.Name)) {
					changed = append(changed, "earlier name: "+n)
				}
			}
			for _, l := range dedupe(oldLinks) {
				if !hasLink(cur.Websites, l) {
					changed = append(changed, "earlier link: "+l)
				}
			}
			if len(changed) > 0 {
				d["differs from today"] = strings.Join(changed, "; ")
			}
		}
		f := models.Finding{Source: platform + " profile history (Internet Archive)", Category: "archive", Status: models.StatusFound, Confidence: 0.6,
			URL: WaybackBase + "/web/*/" + ref.URL, Details: d}
		for _, l := range dedupe(oldLinks) {
			f.Entities = append(f.Entities, models.Entity{Type: "url", Value: l}) // a lead to look at: an old link, not a current one
		}
		f.Evidence = append(f.Evidence, models.Evidence{Kind: "page", URL: WaybackBase + "/web/" + stamps[0] + "/" + ref.URL,
			FetchedAt: time.Now().UTC(), Access: "ok", Module: "profilecard", Note: fmt.Sprintf("%d archived copies read", len(dates))})
		emit(f)
	}
}

func hasLink(list []string, l string) bool {
	for _, v := range list {
		if norm(v) == norm(l) {
			return true
		}
	}
	return false
}

func uniqueNames(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range in {
		k := strings.ToLower(strings.TrimSpace(n))
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, strings.TrimSpace(n))
		}
	}
	return out
}
