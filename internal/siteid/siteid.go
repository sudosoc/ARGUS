// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package siteid tells when several site definitions describe one and the same account on one site
// ("Peoople (Star)", "Peoople (Creator)"…), so a profile is counted once everywhere.
package siteid

import (
	"net/url"
	"strings"
)

// BaseName drops a trailing "(kind)" from a site's name: "Peoople (Star)" and "Peoople (Creator)" are one site.
func BaseName(n string) string {
	if i := strings.Index(n, " ("); i > 0 && strings.HasSuffix(n, ")") {
		return strings.TrimSpace(n[:i])
	}
	return strings.TrimSpace(n)
}

// RegistrableHost reduces an address to the last two host labels (three for co.uk style endings).
// secondLevel lists the labels that form a registry suffix with a country code (co.uk, com.au ...).
var secondLevel = map[string]bool{"co": true, "com": true, "org": true, "net": true, "gov": true, "edu": true, "ac": true, "or": true, "ne": true, "go": true, "gob": true, "mil": true}

func RegistrableHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	parts := strings.Split(h, ".")
	n := len(parts)
	switch {
	case n <= 2:
		return h
	case len(parts[n-1]) == 2 && secondLevel[parts[n-2]]:
		return strings.Join(parts[n-3:], ".")
	}
	return strings.Join(parts[n-2:], ".")
}

// Family identifies "the same account on the same site" across the several definitions one site may have.
func Family(siteName, profileURL, user string) string {
	return strings.ToLower(BaseName(siteName)) + "|" + RegistrableHost(profileURL) + "|" + strings.ToLower(user)
}
