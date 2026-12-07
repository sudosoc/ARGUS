// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/util"
)

// Bases of the GitHub hosts; tests point them at a local server.
var (
	ghAPI = "https://api.github.com"
	ghRaw = "https://raw.githubusercontent.com"
	ghWeb = "https://github.com"
)

var (
	readmeIntro = regexp.MustCompile(`\b(?i:i['’]m|i am|my name is|name:)\s+([\p{Lu}][\p{L}'’.-]+(?:\s+[\p{Lu}][\p{L}'’.-]+){0,2})`)
	readmeHead  = regexp.MustCompile(`(?m)^#{1,2}\s+([\p{Lu}][\p{L}'’.-]+(?:\s+[\p{Lu}][\p{L}'’.-]+){1,2})\s*$`)
	pName       = regexp.MustCompile(`(?s)class="[^"]*p-name[^"]*"[^>]*>\s*([^<]{2,80}?)\s*<`)
	titleName   = regexp.MustCompile(`(?s)<title>\s*[^\s(<]+\s+\(([^)<]{2,80})\)`)
)

// githubNameFallbacks runs when the API's `name` field is empty (the field is null for many accounts). It tries, in order,
// the profile page's name element and title, the profile README and the author name of commits in the public events. The
// result says which one gave the name; the handle is never accepted as a name. A name from a README or a commit is a lead
// (confidence 0.55 to 0.7), not a statement of the account.
func githubNameFallbacks(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	type cand struct {
		name, source string
		conf         float64
	}
	var got []cand
	ok := func(n string) string {
		return pagecheck.StructuredName(html.UnescapeString(strings.TrimSpace(n)), "GitHub", user)
	}

	if resp, err := c.Do(ctx, httpx.Request{URL: ghWeb + "/" + esc(user), Timeout: 12 * time.Second, MaxBody: 512 << 10}); err == nil && resp.StatusCode == 200 {
		page := string(resp.Body)
		if m := pName.FindStringSubmatch(page); m != nil && ok(m[1]) != "" {
			got = append(got, cand{ok(m[1]), "profile page name", 0.8})
		} else if m := titleName.FindStringSubmatch(page); m != nil && ok(m[1]) != "" {
			got = append(got, cand{ok(m[1]), "profile page title", 0.75})
		}
	}
	if resp, err := c.Do(ctx, httpx.Request{URL: ghRaw + "/" + esc(user) + "/" + esc(user) + "/HEAD/README.md", Timeout: 12 * time.Second, MaxBody: 32 << 10}); err == nil && resp.StatusCode == 200 {
		text := string(resp.Body)
		for _, re := range []*regexp.Regexp{readmeIntro, readmeHead} {
			if m := re.FindStringSubmatch(text); m != nil && ok(m[1]) != "" {
				got = append(got, cand{ok(m[1]), "profile README", 0.6})
				break
			}
		}
	}
	var ev []struct {
		Type    string `json:"type"`
		Payload struct {
			Commits []struct {
				Author struct{ Name, Email string } `json:"author"`
			} `json:"commits"`
		} `json:"payload"`
	}
	if util.GetJSON(ctx, c, ghAPI+"/users/"+esc(user)+"/events/public?per_page=100", &ev) {
		count := map[string]int{}
		for _, e := range ev {
			for _, cm := range e.Payload.Commits {
				mail := strings.ToLower(cm.Author.Email)
				// only commits made under this account's own addresses count; a pushed commit by someone else does not
				if strings.Contains(mail, "+"+strings.ToLower(user)+"@users.noreply.github.com") || (strings.HasSuffix(mail, "@users.noreply.github.com") && strings.HasPrefix(mail, strings.ToLower(user)+"@")) || !strings.Contains(mail, "noreply") {
					if n := ok(cm.Author.Name); n != "" {
						count[n]++
					}
				}
			}
		}
		var names []string
		for n := range count {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			return count[names[i]] > count[names[j]] || (count[names[i]] == count[names[j]] && names[i] < names[j])
		})
		if len(names) > 0 {
			got = append(got, cand{names[0], "commit author name in public events", 0.7})
		}
	}
	for _, g := range got {
		d := map[string]string{"name": g.name, "name source": g.source, "note": "the account's own name field is empty; this name was read from its " + g.source}
		emit(profile("GitHub name ("+g.source+")", ghWeb+"/"+user, g.conf, d, models.Entity{Type: models.EntName, Value: g.name}))
	}
}
