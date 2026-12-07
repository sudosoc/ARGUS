// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Hosts the offset reader talks to; tests point them at a local server.
var (
	apiBase = "https://api.github.com"
	webBase = "https://github.com"
)

const maxOffsetCommits = 20

var (
	patchDate  = regexp.MustCompile(`(?m)^Date:\s.*?([+-])(\d{2})(\d{2})\s*$`)
	patchEmail = regexp.MustCompile(`(?m)^From:\s.*?<([^>]+)>`)
)

// commitOffsets reads the local UTC offset a git client recorded in the author date of the account's own recent public commits (the
// public API normalises dates to UTC, but the commit's plain-text patch keeps the original "+0200"). The offset is the clock setting of the
// author's machine on those days: evidence of a time zone, labelled as such, and never an address. Only commits by the account's most
// frequent author e-mail are read, so a maintainer pushing other people's patches does not count.
func commitOffsets(ctx context.Context, c *httpx.Client, h string, emit func(models.Finding)) {
	type ref struct{ repo, sha, email string }
	var refs []ref
	count := map[string]int{}
	for page := 1; page <= 2; page++ {
		var ev []struct {
			Type    string                `json:"type"`
			Repo    struct{ Name string } `json:"repo"`
			Payload struct {
				Commits []struct {
					SHA    string                       `json:"sha"`
					Author struct{ Name, Email string } `json:"author"`
				} `json:"commits"`
			} `json:"payload"`
		}
		code, ok := getJSON(ctx, c, apiBase+"/users/"+url.PathEscape(h)+"/events/public?per_page=100&page="+fmt.Sprint(page), &ev)
		if !ok {
			rateLimited("GitHub commit time zone", code, emit)
			break
		}
		for _, e := range ev {
			if e.Type != "PushEvent" {
				continue
			}
			for _, cm := range e.Payload.Commits {
				em := strings.ToLower(strings.TrimSpace(cm.Author.Email))
				if cm.SHA == "" || em == "" {
					continue
				}
				count[em]++
				refs = append(refs, ref{e.Repo.Name, cm.SHA, em})
			}
		}
		if len(ev) < 100 {
			break
		}
	}
	self, best := "", 0
	for em, n := range count {
		if n > best || (n == best && em < self) {
			self, best = em, n
		}
	}
	if self == "" {
		return
	}
	offsets := map[string]int{}
	read := 0
	seen := map[string]bool{}
	for _, r := range refs {
		if r.email != self || seen[r.sha] || read >= maxOffsetCommits || ctx.Err() != nil {
			continue
		}
		seen[r.sha] = true
		resp, err := c.Do(ctx, httpx.Request{URL: webBase + "/" + r.repo + "/commit/" + r.sha + ".patch", Timeout: 15 * time.Second, MaxBody: 8 << 10})
		if err != nil || resp.StatusCode != 200 {
			continue
		}
		head := string(resp.Body)
		if m := patchEmail.FindStringSubmatch(head); m == nil || !strings.EqualFold(strings.TrimSpace(m[1]), self) {
			continue
		}
		if m := patchDate.FindStringSubmatch(head); m != nil {
			offsets[m[1]+m[2]+":"+m[3]]++
			read++
		}
	}
	if read == 0 {
		return
	}
	type kv struct {
		off string
		n   int
	}
	var list []kv
	for o, n := range offsets {
		list = append(list, kv{o, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].off < list[j].off
	})
	var parts []string
	for _, k := range list {
		parts = append(parts, fmt.Sprintf("UTC%s ×%d", k.off, k.n))
	}
	d := map[string]string{
		"handle": h, "commits read": fmt.Sprint(read), "commit offsets": strings.Join(parts, "; "),
		"dominant offset": "UTC" + list[0].off, "dominant share": fmt.Sprintf("%.2f", float64(list[0].n)/float64(read)),
		"note": "the local UTC offset recorded in the author date of the account's own public commits: the author's clock setting on those days (a time zone clue, not a place; it changes with travel and daylight saving time)",
	}
	emit(models.Finding{Source: "GitHub commit time zone", Category: "developer", Status: models.StatusFound, Confidence: 0.6,
		URL: "https://github.com/" + h, Details: d})
}
