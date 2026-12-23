// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import "strings"

// CleanInput drops the invisible characters that come along with a copied value (direction marks, zero-width space, BOM, word
// joiner, soft hyphen), writes Arabic-Indic and Persian digits as 0-9 and trims the ends. ZWNJ and ZWJ stay: they are part of some
// names.
func CleanInput(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == 0x200B, r == 0x200E, r == 0x200F, r == 0x061C, r == 0x2060, r == 0xFEFF, r == 0x00AD,
			r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		case r == 0xA0, r == 0x202F, r >= 0x2000 && r <= 0x200A:
			return ' '
		case r >= 0x0660 && r <= 0x0669:
			return '0' + r - 0x0660
		case r >= 0x06F0 && r <= 0x06F9:
			return '0' + r - 0x06F0
		}
		return r
	}, s))
}
