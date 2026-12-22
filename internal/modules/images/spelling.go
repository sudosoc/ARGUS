// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package images

import (
	"strings"

	"github.com/sudosoc/argus/internal/identity"
)

// wordIn reports whether a folded page title contains the name word or one of its usual
// other spellings (Elsayed / Alsayed / Sayed), so a picture captioned with another
// spelling of the same name is not thrown away.
func wordIn(title, w string) bool {
	if strings.Contains(title, w) {
		return true
	}
	if b := identity.BareWord(w); len(b) >= 4 && b != w && strings.Contains(title, b) {
		return true
	}
	for _, v := range identity.WordVariants(w) {
		if f := strings.ToLower(strings.Join(identity.Words(v), " ")); f != "" && strings.Contains(title, f) {
			return true
		}
	}
	return false
}
