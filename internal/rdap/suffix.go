// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package rdap

import "strings"

// secondLevel lists the generic second-level labels registries use under a
// two-letter country code (co.uk, com.eg, or.jp, me.uk, go.ke, sch.uk …).
var secondLevel = map[string]bool{
	"co": true, "com": true, "org": true, "net": true, "gov": true, "ac": true, "edu": true, "mil": true,
	"or": true, "ne": true, "go": true, "gob": true, "gouv": true, "sch": true, "me": true, "ltd": true, "plc": true,
	"nhs": true, "police": true, "sci": true, "name": true, "info": true, "biz": true, "id": true, "ad": true,
	"lg": true, "gr": true, "ed": true, "nom": true, "pro": true, "tm": true, "sld": true, "web": true,
}

// PublicSuffixLen returns how many trailing labels of a lower-case host are a
// public suffix: 2 for "co.uk", "or.jp", "me.uk", "com.eg"; otherwise 1.
// It is a short built-in rule (no dependency), not the full public suffix list.
func PublicSuffixLen(labels []string) int {
	n := len(labels)
	if n >= 3 && len(labels[n-1]) == 2 && secondLevel[labels[n-2]] {
		return 2
	}
	return 1
}

// SuffixLenOf is PublicSuffixLen for a dotted name.
func SuffixLenOf(name string) int {
	return PublicSuffixLen(strings.Split(strings.ToLower(strings.Trim(name, ".")), "."))
}
