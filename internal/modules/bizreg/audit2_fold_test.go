// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package bizreg

import "testing"

func TestFirstWordInIgnoresAccentsAndCase(t *testing.T) {
	if !firstWordIn("SOCIETE GENERALE SA", "Société Générale") || firstWordIn("OTHER SA", "Société") || firstWordIn("X", "") {
		t.Error("fold")
	}
}
