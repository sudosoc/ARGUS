// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"strings"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/phone"
)

// SearchNotes says, before anything runs, what will also be tried beyond the literal input:
// other spellings of the typed name, and the country assumed for a phone number written without
// one. Informational; the operator can correct the input instead.
func SearchNotes(t models.Target) []string {
	var out []string
	if len(strings.Fields(t.FullName)) >= 2 {
		if v := identity.SearchVariants(t.FullName, 4); len(v) > 0 {
			out = append(out, "The name will also be searched as: "+strings.Join(v, ", ")+". A result found under another spelling is still checked against what you typed.")
		}
	}
	if t.Phone != "" {
		region, how := phone.RegionFor(t)
		switch {
		case how == "code":
			out = append(out, "The phone number starts with the country code of "+region+" (read from the number itself).")
		case how != "" && how != "stated":
			out = append(out, "The phone number has no country code; "+region+" is assumed ("+how+"). Add a + and the code to be sure.")
		case how == "":
			out = append(out, "The phone number has no country code and its country could not be told; add a + and the code (for example +20) or a place to narrow it.")
		}
	}
	return out
}
