// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Software Heritage (the public archive of source code): which repositories of the typed account on GitHub, GitLab or Codeberg the
// archive holds, and which of them no longer appear in the live GitHub list (deleted, renamed or made private since). Metadata only:
// origin URLs and visit dates, no code is read or copied. The archive only knows repositories somebody asked it to save (or its own
// crawl found), so a repository missing from it says nothing. The archive's anonymous rate limit is small (about 120 requests an
// hour): at most 3 searches and 15 visit look-ups are made per handle, and a refusal is reported as a gap.

var swhBase = "https://archive.softwareheritage.org"

const swhVisitCap = 15

type swhOrigin struct {
	URL       string   `json:"url"`
	HasVisits bool     `json:"has_visits"`
	Types     []string `json:"visit_types"`
}

// swhRepos lists the origins that belong to <host>/<handle>/<repo> exactly: the archive's search is a substring match, so another
// account's repository whose URL merely contains the text is dropped here.
func swhRepos(host, handle string, found []swhOrigin) (urls []string) {
	prefix := strings.ToLower("https://" + host + "/" + handle + "/")
	seen := map[string]bool{}
	for _, o := range found {
		u := strings.TrimSuffix(strings.TrimSpace(o.URL), "/")
		l := strings.ToLower(u)
		rest := strings.TrimPrefix(l, prefix)
		if !strings.HasPrefix(l, prefix) || rest == "" || strings.ContainsAny(rest, "/?#") || seen[l] {
			continue
		}
		seen[l] = true
		urls = append(urls, u)
	}
	sort.Strings(urls)
	return urls
}

func softwareHeritage(ctx context.Context, c *httpx.Client, h string, emit func(models.Finding)) {
	budget := swhVisitCap
	var lines, notLive, examples []string
	total := 0
	compared := false
	for _, host := range []string{"github.com", "gitlab.com", "codeberg.org"} {
		var found []swhOrigin
		pattern := url.PathEscape(host + "/" + h + "/")
		code, ok := getJSON(ctx, c, swhBase+"/api/1/origin/search/"+pattern+"/?limit=100&with_visit=true", &found)
		if !ok {
			readerGap("Software Heritage archive", code, emit)
			if code == 429 {
				break
			}
			continue
		}
		repos := swhRepos(host, h, found)
		if len(repos) == 0 {
			continue
		}
		total += len(repos)
		lines = append(lines, host+": "+strconv.Itoa(len(repos)))
		for _, r := range repos[:min(len(repos), 3)] {
			examples = append(examples, strings.TrimPrefix(r, "https://"))
		}
		if host != "github.com" {
			continue
		}
		live, liveOK := liveGitHubRepos(ctx, c, h)
		if !liveOK {
			continue
		}
		compared = true
		for _, r := range repos {
			name := strings.ToLower(strings.TrimPrefix(strings.ToLower(r), "https://github.com/"+strings.ToLower(h)+"/"))
			if live[name] {
				continue
			}
			label := strings.TrimPrefix(r, "https://")
			if budget > 0 {
				budget--
				var v struct {
					Date   string `json:"date"`
					Status string `json:"status"`
				}
				if vc, vok := getJSON(ctx, c, swhBase+"/api/1/origin/"+r+"/visit/latest/", &v); vok && v.Date != "" {
					label += " (last archived " + strings.SplitN(v.Date, "T", 2)[0] + ")"
				} else if vc == 429 {
					budget = 0
				}
			}
			notLive = append(notLive, label)
		}
	}
	if total == 0 {
		return
	}
	d := map[string]string{"handle": h, "archived repositories": strconv.Itoa(total), "by host": strings.Join(lines, ", "), "examples": strings.Join(examples[:min(len(examples), 6)], ", "),
		"note": "metadata only (origin URLs, visit dates). Repositories under this account name on each host; the name alone does not prove it is the same person. The archive holds only repositories somebody saved, so a repository missing from it says nothing"}
	if compared {
		d["archived but not in the live GitHub list"] = strconv.Itoa(len(notLive))
		if len(notLive) > 0 {
			d["not live (deleted, renamed or private since)"] = strings.Join(notLive[:min(len(notLive), 10)], "; ")
		}
	} else {
		d["live comparison"] = "not made (the live GitHub list could not be read)"
	}
	emit(models.Finding{Source: "Software Heritage archive", Category: "developer", Status: models.StatusFound, Confidence: 0.5, URL: "https://archive.softwareheritage.org/browse/search/?q=" + url.QueryEscape(h) + "&with_visit=true",
		Details: d})
}

// liveGitHubRepos returns the lower-cased names of the account's public repositories now (forks included), up to 300.
func liveGitHubRepos(ctx context.Context, c *httpx.Client, h string) (map[string]bool, bool) {
	live := map[string]bool{}
	for page := 1; page <= 3; page++ {
		var rs []struct {
			Name string `json:"name"`
		}
		_, ok := getJSON(ctx, c, apiBase+"/users/"+url.PathEscape(h)+"/repos?type=owner&per_page=100&page="+strconv.Itoa(page), &rs)
		if !ok {
			return live, page > 1
		}
		for _, r := range rs {
			live[strings.ToLower(r.Name)] = true
		}
		if len(rs) < 100 {
			break
		}
	}
	return live, true
}
