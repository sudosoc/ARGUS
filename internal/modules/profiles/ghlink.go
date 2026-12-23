// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"regexp"
	"strings"
)

// linkedBack returns the first text that links to github.com/<user> (the account itself or one of its repositories), "" when none
// does. It is how a registry listing proves it belongs to the typed handle rather than to someone who merely has the same name.
func linkedBack(user string, texts ...string) string {
	if strings.TrimSpace(user) == "" {
		return ""
	}
	re := regexp.MustCompile(`(?i)github\.com/` + regexp.QuoteMeta(user) + `(?:[/?#"'<>,;:.)\s]|$)`)
	for _, t := range texts {
		if re.MatchString(t) {
			return t
		}
	}
	return ""
}
