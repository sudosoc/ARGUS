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
	// why records the first reason nothing could be read, and is shown in the Location view: an empty answer must say why.
	why := ""
	none := func(reason string) {
		emit(models.Finding{Source: "GitHub commit time zone", Category: "developer", Status: models.StatusNotFound, URL: "https://github.com/" + h,
			Details: map[string]string{"handle": h, "why not": reason}})
	}
	pushes, withCommits := 0, 0
	repoSeen := map[string]bool{}
	var repoOrder []string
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
			why = fmt.Sprintf("the public events endpoint answered HTTP %d (%s)", code, map[bool]string{true: "rate limit: retry later or use a proxy", false: "not readable"}[code == 403 || code == 429])
			break
		}
		for _, e := range ev {
			if e.Type != "PushEvent" {
				continue
			}
			pushes++
			if len(e.Payload.Commits) > 0 {
				withCommits++
			}
			if !repoSeen[e.Repo.Name] && e.Repo.Name != "" {
				repoSeen[e.Repo.Name] = true
				repoOrder = append(repoOrder, e.Repo.Name)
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
	own := map[string]bool{} // addresses confirmed as the account's own: its noreply address, or one seen in a commit list filtered by its handle
	lh := strings.ToLower(h)
	isOwnNoreply := func(em string) bool {
		return strings.HasSuffix(em, "@users.noreply.github.com") && (strings.HasPrefix(em, lh+"@") || strings.HasSuffix(em, "+"+lh+"@users.noreply.github.com"))
	}
	if pushes > 0 {
		// A push event may carry someone else's commits (and GitHub often lists pushes without their commits): the commit lists
		// of those repositories, filtered by the account's handle, say which addresses are the account's own
		for i, repo := range repoOrder {
			if i >= 3 {
				break
			}
			var cl []struct {
				SHA    string `json:"sha"`
				Commit struct {
					Author struct{ Email string } `json:"author"`
				} `json:"commit"`
			}
			if code, ok := getJSON(ctx, c, apiBase+"/repos/"+repo+"/commits?author="+url.QueryEscape(h)+"&per_page=10", &cl); !ok {
				if code == 403 || code == 429 {
					rateLimited("GitHub commit time zone", code, emit)
					why = fmt.Sprintf("the commit lists of the account's repositories answered HTTP %d (rate limit: retry later or use a proxy)", code)
					break
				}
				continue
			}
			for _, cm := range cl {
				if em := strings.ToLower(strings.TrimSpace(cm.Commit.Author.Email)); cm.SHA != "" && em != "" {
					own[em] = true
					count[em]++
					refs = append(refs, ref{repo, cm.SHA, em})
				}
			}
		}
	}
	self, best := "", 0
	for em, n := range count {
		if !own[em] && !isOwnNoreply(em) {
			continue
		}
		if n > best || (n == best && em < self) {
			self, best = em, n
		}
	}
	if self == "" {
		switch {
		case why != "":
		case pushes == 0:
			why = "the account has no public push events in the window GitHub keeps (about 90 days)"
		case withCommits == 0:
			why = fmt.Sprintf("%d public pushes were listed but GitHub's events carry no commit list, and the commit lists of their repositories gave none by this account", pushes)
		default:
			why = "no commit by this account carried an author e-mail"
		}
		none(why)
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
		none("commits were found but their patch pages (github.com/<repo>/commit/<sha>.patch) could not be read, or carried no author date offset")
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
