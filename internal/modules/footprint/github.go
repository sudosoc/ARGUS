// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// ghBase is the GitHub API root; tests point it at a local server.
var ghBase = "https://api.github.com"

func ghJSON(ctx context.Context, c *httpx.Client, u string, out any) bool {
	_, ok := ghJSONStatus(ctx, c, u, out)
	return ok
}

// ghJSONStatus is ghJSON that also returns the HTTP status (0 when the request failed), so a refusal can be told from "not found".
func ghJSONStatus(ctx context.Context, c *httpx.Client, u string, out any) (int, bool) {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second,
		Headers: map[string]string{"Accept": "application/vnd.github+json"}})
	if err != nil {
		return 0, false
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, false
	}
	return 200, json.Unmarshal(resp.Body, out) == nil
}

// ghGap is the one coverage line for a GitHub read that was refused, failed or unreachable; a 404 is "nothing there" and stays silent.
func ghGap(source, what string, code int) (models.Finding, bool) {
	var why string
	switch {
	case code == 0:
		why = "GitHub could not be reached"
	case code == 401 || code == 403 || code == 429:
		why = "GitHub refused the unauthenticated request (HTTP " + strconv.Itoa(code) + ", rate limit)"
	case code >= 500:
		why = "GitHub failed (HTTP " + strconv.Itoa(code) + ")"
	default:
		return models.Finding{}, false
	}
	return models.Finding{Source: source, Category: "email-account", Status: models.StatusError,
		Details: map[string]string{"error": why + ": " + what + " was not checked; this says nothing about whether such an account exists"}}, true
}

// githubByEmail finds GitHub accounts that publish this address, and commits
// authored with it. Both tie the e-mail to a username with high confidence,
// which is the bridge from "an e-mail" to "a developer identity".
func githubByEmail(ctx context.Context, c *httpx.Client, email string, emit func(models.Finding)) {
	var users struct {
		Total int `json:"total_count"`
		Items []struct {
			Login   string `json:"login"`
			HTMLURL string `json:"html_url"`
		} `json:"items"`
	}
	uresp, uerr := c.Do(ctx, httpx.Request{URL: ghBase + "/search/users?per_page=10&q=" + url.QueryEscape(email+" in:email"), Timeout: 20 * time.Second,
		Headers: map[string]string{"Accept": "application/vnd.github+json"}})
	scode := 0
	if uerr == nil {
		scode = uresp.StatusCode
	}
	if gap, ok := ghGap("GitHub account search", "accounts publishing this address", scode); ok {
		emit(gap)
	}
	if uerr == nil && uresp.StatusCode == 200 && json.Unmarshal(uresp.Body, &users) == nil && len(users.Items) > 0 {
		// GitHub's e-mail search is fuzzy: confirm each hit really publishes
		// exactly this address before treating it as the owner's account.
		var logins []string
		var ents []models.Entity
		var refused []int
		for _, u := range users.Items {
			var prof struct {
				Email string `json:"email"`
			}
			code, ok := ghJSONStatus(ctx, c, ghBase+"/users/"+url.PathEscape(u.Login), &prof)
			if !ok {
				if code == 0 || code == 401 || code == 403 || code == 429 || code >= 500 {
					refused = append(refused, code)
				}
				continue
			}
			if !strings.EqualFold(prof.Email, email) {
				continue
			}
			logins = append(logins, u.Login)
			ents = append(ents, models.Entity{Type: models.EntUsername, Value: u.Login, Strong: true, Basis: "a GitHub account that publishes exactly this e-mail address"})
		}
		if len(refused) > 0 { // some search hits could not be confirmed: say so once instead of silently dropping them
			if gap, ok := ghGap("GitHub account publishing this e-mail (not read)", strconv.Itoa(len(refused))+" of the "+strconv.Itoa(len(users.Items))+" search hits' profiles", refused[0]); ok {
				emit(gap)
			}
		}
		if len(logins) > 0 {
			emit(models.Finding{Source: "GitHub account publishing this e-mail", Category: "email-account",
				URL: "https://github.com/" + logins[0], Status: models.StatusFound, Confidence: 0.95,
				Details:  map[string]string{"logins": strings.Join(logins, ", "), "verified": "the profile's public e-mail equals the address"},
				Entities: ents})
		}
	}

	var commits struct {
		Total int `json:"total_count"`
		Items []struct {
			Commit struct {
				Author struct {
					Name string `json:"name"`
					Date string `json:"date"`
				} `json:"author"`
			} `json:"commit"`
			Author *struct {
				Login string `json:"login"`
			} `json:"author"`
			Repository struct {
				FullName string `json:"full_name"`
				HTMLURL  string `json:"html_url"`
			} `json:"repository"`
		} `json:"items"`
	}
	resp, err := c.Do(ctx, httpx.Request{
		URL:     ghBase + "/search/commits?per_page=30&q=" + url.QueryEscape("author-email:"+email),
		Timeout: 20 * time.Second,
		Headers: map[string]string{"Accept": "application/vnd.github+json"},
	})
	ccode := 0
	if err == nil {
		ccode = resp.StatusCode
	}
	if gap, ok := ghGap("GitHub commit search", "commits authored with this address", ccode); ok {
		emit(gap)
		return
	}
	if err != nil || resp.StatusCode != 200 || json.Unmarshal(resp.Body, &commits) != nil || len(commits.Items) == 0 {
		return
	}
	names := map[string]bool{}
	logins := map[string]bool{}
	var repos []string
	var ents []models.Entity
	for _, it := range commits.Items {
		if n := strings.TrimSpace(it.Commit.Author.Name); n != "" && !names[n] {
			names[n] = true
			ents = append(ents, models.Entity{Type: models.EntName, Value: n})
		}
		if it.Author != nil && it.Author.Login != "" && !logins[it.Author.Login] {
			logins[it.Author.Login] = true
			ents = append(ents, models.Entity{Type: models.EntUsername, Value: it.Author.Login, Strong: true, Basis: "the GitHub account that authored commits with this e-mail"})
		}
		repos = append(repos, it.Repository.FullName)
	}
	d := map[string]string{"commits authored with this e-mail": strconv.Itoa(commits.Total),
		"repositories (sample)": strings.Join(repos, ", ")}
	var nl, ll []string
	for n := range names {
		nl = append(nl, n)
	}
	for l := range logins {
		ll = append(ll, l)
	}
	sort.Strings(nl)
	sort.Strings(ll)
	if len(nl) > 0 {
		d["author names used"] = strings.Join(nl, ", ")
	}
	if len(ll) > 0 {
		d["GitHub logins"] = strings.Join(ll, ", ")
	}
	emit(models.Finding{Source: "Git commits authored with this e-mail", Category: "email-account",
		URL: commits.Items[0].Repository.HTMLURL, Status: models.StatusFound, Confidence: 0.9, Details: d, Entities: ents})
}
