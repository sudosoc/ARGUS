// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/devtrace"
	"github.com/sudosoc/argus/internal/util"
)

// Gitee (gitee.com) is the largest code host in China. Its v5 API answers public questions without a token: the account's
// profile, its public repositories and their commits. The commit authors are read the way the GitHub reader does it
// (devtrace/commitrepos.go): the account's own non-fork repositories, newest push first, the same limits
// (ARGUS_COMMIT_REPOS, ARGUS_COMMIT_COMMITS), commits that Gitee attributes to another account left out, placeholder
// addresses skipped. Without a token Gitee allows only a small number of requests per hour, so a refusal stops the reading
// and is reported.

var giteeBase = "https://gitee.com"

func init() {
	enrichers = append(enrichers, enricher{"gitee", gitee})
}

// giteeGet reads one API answer; it returns the HTTP status and whether the body was decoded.
func giteeGet(ctx context.Context, c *httpx.Client, path string, out any) (int, bool) {
	resp, err := c.Do(ctx, httpx.Request{URL: giteeBase + "/api/v5" + path, Timeout: 20 * time.Second, MaxBody: 4 << 20, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil {
		return 0, false
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, false
	}
	return 200, json.Unmarshal(resp.Body, out) == nil
}

func gitee(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	if strings.ContainsAny(user, " /@?#") {
		return
	}
	var u map[string]any
	code, ok := giteeGet(ctx, c, "/users/"+esc(user), &u)
	if !ok {
		if code == 403 || code == 429 {
			emit(models.Finding{Source: "Gitee profile", Category: "profile", Status: models.StatusError,
				Details: map[string]string{"handle": user, "error": fmt.Sprintf("HTTP %d: Gitee refused the request (its API allows few requests per hour without a token); not read", code)}})
		}
		return
	}
	str := func(k string) string {
		switch v := u[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return ""
	}
	login := str("login")
	if login == "" || !strings.EqualFold(login, user) {
		return
	}
	d := map[string]string{}
	util.Put(d, "name", str("name"))
	util.Put(d, "bio", str("bio"))
	util.Put(d, "website", str("blog"))
	util.Put(d, "weibo", str("weibo"))
	util.Put(d, "company", str("company"))
	util.Put(d, "profession", str("profession"))
	util.Put(d, "location", str("location"))
	util.Put(d, "public email", str("email"))
	util.Put(d, "public repos", str("public_repos"))
	util.Put(d, "followers", str("followers"))
	util.Put(d, "following", str("following"))
	util.Put(d, "created", str("created_at"))
	util.Put(d, "last active", str("updated_at"))
	util.Put(d, "avatar", str("avatar_url"))
	link := str("html_url")
	if !strings.HasPrefix(link, "https://gitee.com/") {
		link = "https://gitee.com/" + login
	}
	var ents []models.Entity
	if e, ok := emailEnt(str("email"), true); ok {
		ents = append(ents, e)
	}
	if e, ok := siteEnt(str("blog"), true); ok {
		ents = append(ents, e)
	}
	if n := str("name"); n != "" && !strings.EqualFold(n, login) {
		ents = append(ents, models.Entity{Type: models.EntName, Value: n})
	}

	repos, stopped := giteeRepos(ctx, c, login)
	if len(repos) > 0 {
		var names []string
		for i, r := range repos {
			if i >= 12 {
				break
			}
			s := r.FullName
			if r.Language != "" {
				s += " (" + r.Language + ")"
			}
			names = append(names, s)
		}
		d["repositories (newest push first)"] = strings.Join(names, ", ")
	}
	if stopped != "" {
		d["repositories not read"] = stopped
	}
	emit(profile("Gitee profile", link, 0.9, d, ents...))
	if len(repos) > 0 {
		giteeCommitAuthors(ctx, c, login, repos, devtrace.LimitsFromEnv(), emit)
	}
}

type giteeRepo struct {
	FullName string `json:"full_name"`
	Fork     bool   `json:"fork"`
	Pushed   string `json:"pushed_at"`
	Language string `json:"language"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// giteeRepos lists the account's own public, non-fork repositories, newest push first (then by name, so the same account
// gives the same answer every time). At most five pages of 100.
func giteeRepos(ctx context.Context, c *httpx.Client, login string) ([]giteeRepo, string) {
	var own []giteeRepo
	for page := 1; page <= 5; page++ {
		var rs []giteeRepo
		code, ok := giteeGet(ctx, c, "/users/"+esc(login)+"/repos?type=owner&sort=pushed&direction=desc&per_page=100&page="+strconv.Itoa(page), &rs)
		if !ok {
			if code == 403 || code == 429 {
				return own, fmt.Sprintf("Gitee refused the repository list (HTTP %d); retry later", code)
			}
			break
		}
		for _, r := range rs {
			if !r.Fork && r.FullName != "" && (r.Owner.Login == "" || strings.EqualFold(r.Owner.Login, login)) {
				own = append(own, r)
			}
		}
		if len(rs) < 100 {
			break
		}
	}
	sort.SliceStable(own, func(i, j int) bool {
		if own[i].Pushed != own[j].Pushed {
			return own[i].Pushed > own[j].Pushed
		}
		return own[i].FullName < own[j].FullName
	})
	return own, ""
}

// giteeCommitAuthors lists every distinct author name and e-mail in the most recent commits of the account's own
// repositories, with the number of commits and repositories each came from.
func giteeCommitAuthors(ctx context.Context, c *httpx.Client, login string, own []giteeRepo, lim devtrace.Limits, emit func(models.Finding)) {
	type seen struct {
		name, email string
		n, linked   int
		repos       map[string]int
	}
	by := map[string]*seen{}
	read, commits, stopped := 0, 0, ""
	for _, r := range own {
		if read >= lim.Repos || ctx.Err() != nil {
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
		code, ok := giteeGet(ctx, c, "/repos/"+escPath(r.FullName)+"/commits?per_page="+strconv.Itoa(lim.Commits), &cl)
		if !ok {
			if code == 403 || code == 429 {
				stopped = fmt.Sprintf("Gitee's rate limit (HTTP %d) stopped the reading; retry later", code)
				break
			}
			read++ // an empty repository answers with an error: it has nothing to read
			continue
		}
		read++
		for _, cm := range cl {
			who := ""
			if cm.Author != nil {
				who = cm.Author.Login
			}
			if who != "" && !strings.EqualFold(who, login) {
				continue // another account's commit in this repository
			}
			em := strings.ToLower(strings.TrimSpace(cm.Commit.Author.Email))
			if em == "" || devtrace.IsNoReply(em) {
				continue
			}
			commits++
			a := by[em]
			if a == nil {
				a = &seen{name: strings.TrimSpace(cm.Commit.Author.Name), email: em, repos: map[string]int{}}
				by[em] = a
			}
			a.n++
			if who != "" {
				a.linked++
			}
			a.repos[r.FullName]++
		}
	}
	unread := len(own) - read
	d := map[string]string{"handle": login, "own repositories (not forks)": strconv.Itoa(len(own)), "repositories read": strconv.Itoa(read),
		"repositories not read": strconv.Itoa(unread), "commits read": strconv.Itoa(commits),
		"read limit": fmt.Sprintf("%d repositories, %d commits each (ARGUS_COMMIT_REPOS, ARGUS_COMMIT_COMMITS)", lim.Repos, lim.Commits)}
	if stopped != "" {
		d["stopped"] = stopped
	}
	link := "https://gitee.com/" + login
	if len(by) == 0 && stopped != "" {
		// the lists stopped early (a refusal or rate limit): that is not "no commit carried an e-mail"
		d["error"] = stopped
		emit(models.Finding{Source: "Gitee commit authors", Category: "developer", Status: models.StatusError, URL: link, Details: d})
		return
	}
	if len(by) == 0 {
		d["note"] = "no commit carried a usable author e-mail"
		emit(models.Finding{Source: "Gitee commit authors", Category: "developer", Status: models.StatusNotFound, URL: link, Details: d})
		return
	}
	list := make([]*seen, 0, len(by))
	for _, a := range by {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].email < list[j].email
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
		if len(names) > 5 {
			names = names[:5]
		}
		tie := "linked to the account"
		if a.linked == 0 {
			tie = "e-mail not linked to any Gitee account"
		}
		lines = append(lines, fmt.Sprintf("%s <%s> — %d commit(s) in %d repo(s) (%s; %s)", a.name, a.email, a.n, len(a.repos), strings.Join(names, ", "), tie))
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: a.email})
		if a.name != "" && strings.Contains(a.name, " ") {
			ents = append(ents, models.Entity{Type: models.EntName, Value: a.name})
		}
	}
	d["authors in public commits"] = strings.Join(lines, "; ")
	d["distinct authors"] = strconv.Itoa(len(list))
	d["note"] = "names and e-mails the account's own repositories' recent commits were authored with; verify it is the same person before relying on it"
	emit(models.Finding{Source: "Gitee commit authors", Category: "developer", Status: models.StatusFound, Confidence: 0.7, URL: link, Details: d, Entities: ents})
}

// escPath escapes each segment of "owner/repo".
func escPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}
