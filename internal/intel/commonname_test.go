// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import "testing"

func TestCommonName(t *testing.T) {
	for _, n := range []string{"Mohamed Ahmed", "John Smith", "Ali Hassan", "Seif", "J Smith", "Al Li", "Lee Wang"} {
		if c, why := CommonName(n); !c || why == "" {
			t.Errorf("%q should be common or too short (%q)", n, why)
		}
	}
	for _, n := range []string{"Seif Alsayed", "Ingrid Vandenbroek", "Wiktor Zielinski"} {
		if c, why := CommonName(n); c {
			t.Errorf("%q is not common: %s", n, why)
		}
	}
}
