// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import "testing"

func TestGeneratedHandle(t *testing.T) {
	for _, h := range []string{"successfulsupernaturally6b1c3cdcc2", "d41d8cd98f00b204e9800998ecf8427e", "123e4567-e89b-12d3-a456-426614174000", strings_repeat("a", 33)} {
		if ok, why := GeneratedHandle(h); !ok || why == "" {
			t.Errorf("%q should be generated", h)
		}
	}
	for _, h := range []string{"sudosoc", "seifalsayed", "john-smith-1985", "jsmith1234", "a1b2c3", "thisisaverylonghandle", "cloudproject2024", "deadbeef", "SeifAlsayed"} {
		if ok, why := GeneratedHandle(h); ok {
			t.Errorf("%q wrongly generated (%s)", h, why)
		}
	}
}

func strings_repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
