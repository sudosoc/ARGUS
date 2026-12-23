// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Blackbird and social-analyzer enumerate one username across many sites. Their default command lines below follow each project's
// README as far as it was read; neither tool was run here, so the output shapes are the documented ones, unverified: the parser
// accepts the shapes defensively, marks every result as "unverified output shape", and a different command line can be set with
// ARGUS_TOOL_BLACKBIRD_ARGS / ARGUS_TOOL_SOCIAL_ANALYZER_ARGS.
func usernameTools() []*Tool {
	return []*Tool{
		{
			Name: "blackbird", Binary: "blackbird", Requires: []string{"username"}, Timeout: 10 * time.Minute,
			Args: func(in Inputs) [][]string {
				if a, ok := envArgs("blackbird", in); ok {
					return [][]string{a}
				}
				return [][]string{{"-u", in.Username, "--json"}}
			},
			Parse: func(in Inputs, _ []string, out string) []models.Finding {
				return parseUsernameJSON("blackbird", in, out)
			},
		},
		{
			Name: "social-analyzer", Binary: "social-analyzer", Requires: []string{"username"}, Timeout: 10 * time.Minute,
			Args: func(in Inputs) [][]string {
				if a, ok := envArgs("social-analyzer", in); ok {
					return [][]string{a}
				}
				return [][]string{{"--username", in.Username, "--metadata", "--output", "json"}}
			},
			Parse: func(in Inputs, _ []string, out string) []models.Finding {
				return parseUsernameJSON("social-analyzer", in, out)
			},
		},
	}
}

// boolField reads a JSON boolean under any of the keys.
func boolField(m map[string]any, keys ...string) (bool, bool) {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) {
				if b, ok := v.(bool); ok {
					return b, true
				}
			}
		}
	}
	return false, false
}

// statusText reads "status"/"state" whether the tool prints a word or a number (404 as a number is "not found").
func statusText(m map[string]any) string {
	for _, k := range []string{"status", "state"} {
		for mk, v := range m {
			if !strings.EqualFold(mk, k) {
				continue
			}
			switch x := v.(type) {
			case string:
				return strings.ToLower(strings.TrimSpace(x))
			case float64:
				return strconv.Itoa(int(x))
			}
		}
	}
	return ""
}

// parseUsernameJSON turns the JSON a username-enumeration tool prints into one finding per account with a typed entity for the
// account address. A result counts only when the tool says it exists: a status of found/good/200, or no status at all together
// with an address. Each finding names the tool and the shape caveat; confidence is 0.4 (the tool's own verdict, not ours).
func parseUsernameJSON(tool string, in Inputs, out string) []models.Finding {
	raw := strings.TrimSpace(out)
	if i := strings.IndexAny(raw, "[{"); i > 0 {
		raw = raw[i:] // banner before the JSON
	}
	var doc any
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return nil
	}
	var items []map[string]any
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 4 {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				if m, ok := e.(map[string]any); ok {
					items = append(items, m)
				}
			}
		case map[string]any:
			for k, e := range x {
				switch strings.ToLower(k) {
				case "detected", "results", "sites", "found", "accounts", "data":
					walk(e, depth+1)
				}
			}
		}
	}
	walk(doc, 0)
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			for mk, v := range m {
				if strings.EqualFold(mk, k) {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
		}
		return ""
	}
	var res []models.Finding
	seen := map[string]bool{}
	for _, m := range items {
		link := str(m, "url", "link", "uri")
		u, err := url.Parse(link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || seen[link] {
			continue
		}
		if exists, ok := boolField(m, "exists", "found", "claimed"); ok && !exists {
			continue
		}
		if st := statusText(m); st != "" && (strings.Contains(st, "not") || !strings.Contains(st, "found")) && st != "good" && st != "200" && st != "claimed" {
			continue
		}
		seen[link] = true
		site := str(m, "name", "site", "app", "title")
		if site == "" {
			site = u.Hostname()
		}
		d := map[string]string{"username": in.Username, "via": tool, "tool": tool, "site": site, "output shape": "as documented by the tool; not verified against a real run",
			"note": "the tool's own verdict that the account exists; the page was not read by ARGUS"}
		if r := str(m, "rate"); r != "" {
			d["tool's match rate"] = r
		}
		if t := str(m, "title"); t != "" && t != site {
			d["page title (as the tool read it)"] = t
		}
		f := finding(tool+": "+site, "social", link, 0.4, d)
		f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: link})
		res = append(res, f)
		if len(res) >= maxItems {
			break
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].Source < res[j].Source })
	return res
}
