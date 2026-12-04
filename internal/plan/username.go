// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"fmt"
	"strings"
)

// words that very many unrelated people (or brands) use as a username
var commonHandles = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`admin administrator test tester user username name nickname handle account example sample demo anonymous anon guest info contact support official team news shop store media music
		gaming gamer player online world love king queen prince boss master ninja shadow dragon wolf lion tiger hacker cyber dev developer coder
		john david michael james daniel alex maria sara sarah anna emma adam ali omar ahmed ahmad mohamed mohammed muhammad mahmoud mostafa youssef
		hassan hussein khaled karim amr ibrahim fatma fatima nour mariam yasmin
		instagram telegram facebook youtube tiktok twitter google github linktree`) {
		m[w] = true
	}
	return m
}()

// shortHandle is the length (letters and digits) up to which a username is called short.
const shortHandle = 4

// UsernameWarnings says, before anything runs, when a typed username is so short or so common that accounts found under it
// on other sites probably belong to other people.
func UsernameWarnings(usernames ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range usernames {
		u = strings.TrimPrefix(strings.TrimSpace(u), "@")
		var b strings.Builder
		for _, r := range strings.ToLower(u) {
			if r != '.' && r != '_' && r != '-' {
				b.WriteRune(r)
			}
		}
		n := b.String()
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		// trailing digits do not make a common word rare
		switch {
		case commonHandles[n] || commonHandles[strings.TrimRight(n, "0123456789")]:
			out = append(out, fmt.Sprintf("The username “%s” is common: accounts found under it on other sites are probably different people. Add a name, an e-mail or a link, and check each account yourself.", u))
		case len([]rune(n)) <= shortHandle:
			out = append(out, fmt.Sprintf("The username “%s” is short: accounts found under it on other sites are probably different people. Add a name, an e-mail or a link, and check each account yourself.", u))
		}
	}
	return out
}
