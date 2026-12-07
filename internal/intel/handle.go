// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import (
	"regexp"
	"strings"
)

var (
	hexTail    = regexp.MustCompile(`[0-9a-f]{8,}$`)
	hexOnly    = regexp.MustCompile(`^[0-9a-f]{16,}$`)
	uuidLike   = regexp.MustCompile(`^[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}$`)
	letterRun  = regexp.MustCompile(`^[a-z]+`)
	digitCount = regexp.MustCompile(`[0-9]`)
)

// GeneratedHandle says whether a handle looks like one a platform made up for the account (a profile slug such as
// "successfulsupernaturally6b1c3cdcc2": a run of words followed by a hex-like tail, a hash, or a UUID) instead of one a person
// chose. The reason is given for the log. It is a heuristic about shape only: a person's chosen handle can look odd, so the
// caller drops it as a lead to follow, never as a fact.
func GeneratedHandle(h string) (bool, string) {
	s := strings.ToLower(strings.TrimSpace(h))
	if s == "" {
		return false, ""
	}
	switch {
	case uuidLike.MatchString(s):
		return true, "a UUID"
	case hexOnly.MatchString(s):
		return true, "a hash-like string"
	}
	if len(s) >= 20 && !strings.ContainsAny(s, "-_.") {
		// a long run of letters ending in a hex-like tail with digits in it: words + an id the platform appended
		if t := hexTail.FindString(s); t != "" && len(digitCount.FindAllString(t, -1)) >= 2 && len(letterRun.FindString(s)) >= 8 {
			return true, "words followed by a hex-like tail"
		}
		// a very long handle with no separator at all is rarely typed by a person
		if len(s) >= 32 {
			return true, "very long and without separators"
		}
	}
	return false, ""
}
