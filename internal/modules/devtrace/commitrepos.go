// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Defaults for how much of an account's own work is read. The public events list is a random-looking sample of the last
// 90 days; reading the repositories themselves gives the same answer on every run.
const (
	DefaultCommitRepos    = 40
	DefaultCommitsPerRepo = 30
	maxCommitRepos        = 200
	maxCommitsPerRepo     = 100
)

// Limits bound the reading of an account's repositories.
type Limits struct{ Repos, Commits int }

// LimitsFromEnv reads ARGUS_COMMIT_REPOS and ARGUS_COMMIT_COMMITS (defaults 40 and 30).
func LimitsFromEnv() Limits {
	l := Limits{DefaultCommitRepos, DefaultCommitsPerRepo}
	if n, err := strconv.Atoi(os.Getenv("ARGUS_COMMIT_REPOS")); err == nil && n > 0 {
		l.Repos = min(n, maxCommitRepos)
	}
	if n, err := strconv.Atoi(os.Getenv("ARGUS_COMMIT_COMMITS")); err == nil && n > 0 {
		l.Commits = min(n, maxCommitsPerRepo)
	}
	return l
}

type authorSeen struct {
	Name   string
	Email  string
	N      int
	Linked int // commits GitHub attributes to this account
	repos  map[string]int
}

// commitAuthors lists every distinct author name and e-mail in the most recent commits of the account's own, non-fork
// repositories (newest push first, then by name, so the same account gives the same answer every time), with the repositories
// and the number of commits each came from. A commit that GitHub attributes to another account is left out; a commit whose
// author e-mail is not linked to any account is kept and marked, because it is exactly where a private address shows up.
// It returns false when the repository list could not be read, so the caller can fall back to the events sample.
func commitAuthors(ctx context.Context, c *httpx.Client, h string, lim Limits, emit func(models.Finding)) bool {
	if lim.Repos <= 0 {
		lim.Repos = DefaultCommitRepos
	}
	if lim.Commits <= 0 {
		lim.Commits = DefaultCommitsPerRepo
	}
	type repo struct {
		FullName string `json:"full_name"`
		Fork     bool   `json:"fork"`
		Pushed   string `json:"pushed_at"`
		Empty    int    `json:"size"`
	}
	var own []repo
	for page := 1; page <= 5; page++ {
		var rs []repo
		code, ok := getJSON(ctx, c, apiBase+"/users/"+url.PathEscape(h)+"/repos?type=owner&sort=pushed&direction=desc&per_page=100&page="+fmt.Sprint(page), &rs)
		if !ok {
			if page == 1 {
				rateLimited("GitHub commit authors", code, emit)
				return false
			}
			break
		}
		for _, r := range rs {
			if !r.Fork && r.FullName != "" {
				own = append(own, r)
			}
		}
		if len(rs) < 100 {
			break
		}
	}
	if len(own) == 0 {
		return false
	}
	sort.SliceStable(own, func(i, j int) bool {
		if own[i].Pushed != own[j].Pushed {
			return own[i].Pushed > own[j].Pushed
		}
		return own[i].FullName < own[j].FullName
	})
	by := map[string]*authorSeen{}
	read, commits, stopped := 0, 0, ""
	for _, r := range own {
		if read >= lim.Repos {
			break
		}
		var cl []struct {
			Commit struct {
				Author struct{ Name, Email string } `json:"author"`
			} `json:"commit"`
			Author *struct {
				Login string `json:"login"`
			} `json:"author"`
		}
		code, ok := getJSON(ctx, c, apiBase+"/repos/"+r.FullName+"/commits?per_page="+fmt.Sprint(lim.Commits), &cl)
		if !ok {
			if code == 403 || code == 429 {
				stopped = fmt.Sprintf("GitHub's rate limit (HTTP %d) stopped the reading; retry later or use a proxy", code)
				rateLimited("GitHub commit authors", code, emit)
				break
			}
			if code == 409 { // an empty repository
				read++
				continue
			}
			continue
		}
		read++
		for _, cm := range cl {
			login := ""
			if cm.Author != nil {
				login = cm.Author.Login
			}
			if login != "" && !strings.EqualFold(login, h) {
				continue // another GitHub account's commit in this repository
			}
			em := strings.ToLower(strings.TrimSpace(cm.Commit.Author.Email))
			if em == "" || isNoReply(em) {
				continue
			}
			commits++
			a := by[em]
			if a == nil {
				a = &authorSeen{Name: strings.TrimSpace(cm.Commit.Author.Name), Email: em, repos: map[string]int{}}
				by[em] = a
			}
			a.N++
			if login != "" {
				a.Linked++
			}
			a.repos[r.FullName]++
		}
		if ctx.Err() != nil {
			break
		}
	}
	unread := len(own) - read
	d := map[string]string{"handle": h, "own repositories (not forks)": strconv.Itoa(len(own)), "repositories read": strconv.Itoa(read),
		"repositories not read": strconv.Itoa(unread), "commits read": strconv.Itoa(commits),
		"read limit": fmt.Sprintf("%d repositories, %d commits each (ARGUS_COMMIT_REPOS, ARGUS_COMMIT_COMMITS)", lim.Repos, lim.Commits)}
	if unread > 0 {
		d["not read"] = fmt.Sprintf("%d of %d repositories were not read (the older ones past the limit%s)", unread, len(own), map[bool]string{true: ", or the rate limit", false: ""}[stopped != ""])
	}
	if stopped != "" {
		d["stopped"] = stopped
	}
	if len(by) == 0 {
		d["note"] = "no commit carried a usable author e-mail"
		emit(models.Finding{Source: "GitHub commit authors", Category: "developer", Status: models.StatusNotFound, URL: "https://github.com/" + h, Details: d})
		return true
	}
	list := make([]*authorSeen, 0, len(by))
	for _, a := range by {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].N != list[j].N {
			return list[i].N > list[j].N
		}
		return list[i].Email < list[j].Email
	})
	var lines []string
	var ents []models.Entity
	for _, a := range list {
		names := make([]string, 0, len(a.repos))
		for n := range a.repos {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			if a.repos[names[i]] != a.repos[names[j]] {
				return a.repos[names[i]] > a.repos[names[j]]
			}
			return names[i] < names[j]
		})
		shown := names
		if len(shown) > 5 {
			shown = shown[:5]
		}
		link := "linked to the account"
		if a.Linked == 0 {
			link = "e-mail not linked to any GitHub account"
		}
		lines = append(lines, fmt.Sprintf("%s <%s> — %d commit(s) in %d repo(s) (%s; %s)", a.Name, a.Email, a.N, len(names), strings.Join(shown, ", "), link))
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: a.Email})
		if a.Name != "" && strings.Contains(a.Name, " ") {
			ents = append(ents, models.Entity{Type: models.EntName, Value: a.Name})
		}
	}
	d["authors in public commits"] = strings.Join(lines, "; ")
	d["distinct authors"] = strconv.Itoa(len(list))
	d["note"] = "names and e-mails the account's own repositories' recent commits were authored with; verify it is the same person before relying on it"
	emit(models.Finding{Source: "GitHub commit authors", Category: "developer", Status: models.StatusFound, Confidence: 0.7,
		URL: "https://github.com/" + h, Details: d, Entities: ents})
	return true
}
