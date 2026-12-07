// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import "testing"

// Every collector that has plan metadata also has a human label and a known group, so the form and the capabilities page never show a bare internal name.
func TestEveryCollectorHasALabelAndGroup(t *testing.T) {
	known := map[string]bool{}
	for _, g := range Groups {
		known[g] = true
	}
	for _, name := range Names() {
		e := CatalogOf(name)
		if e.Label == "" || e.Label == name {
			t.Errorf("%s has no human label", name)
		}
		if !known[e.Group] {
			t.Errorf("%s is in an unknown group %q", name, e.Group)
		}
	}
}
