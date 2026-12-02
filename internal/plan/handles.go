// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"fmt"
	"strings"
)

// commonHandles are words and first names so widely used as usernames that a site-by-site match says almost nothing.
var commonHandles = map[string]bool{
	"admin": true, "administrator": true, "test": true, "user": true, "guest": true, "root": true, "info": true, "support": true,
	"official": true, "news": true, "love": true, "king": true, "queen": true, "boss": true, "ninja": true, "gamer": true,
	"john": true, "mike": true, "alex": true, "david": true, "ahmed": true, "mohamed": true, "mohammed": true, "ali": true,
	"omar": true, "sara": true, "sarah": true, "maria": true, "anna": true, "kevin": true, "chris": true, "daniel": true,
	"telegram": true, "instagram": true, "facebook": true, "twitter": true, "youtube": true, "google": true, "microsoft": true,
}

// HandleWarnings says, for each username that is short or common, why results for it need care: on many sites the same
// handle belongs to different people, so a match by handle alone is a lead to check, not a finding.
func HandleWarnings(usernames []string) []string {
	var out []string
	for _, u := range usernames {
		n := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(u, "@")))
		var alnum strings.Builder
		for _, r := range n {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				alnum.WriteRune(r)
			}
		}
		a := alnum.String()
		switch {
		case a == "":
			continue
		case commonHandles[a]:
			out = append(out, fmt.Sprintf("“%s” is a very common name: expect many unrelated people on the sites it matches. Add a detail (e-mail, full name, a site you know) before trusting any account.", u))
		case len(a) <= 5:
			out = append(out, fmt.Sprintf("“%s” is a short username: on many sites it belongs to different people, so an account that matches only by this name is a lead to check, not a finding.", u))
		}
	}
	return out
}
