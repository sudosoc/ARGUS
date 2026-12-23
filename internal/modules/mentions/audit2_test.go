// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package mentions

import "testing"

func TestContextWordMatchesWholeWordsOnly(t *testing.T) {
	if hasWord("omar khan leads australia in metal exports", "meta") {
		t.Error("meta must not match metal")
	}
	if !hasWord("omar ali joins meta as director", "meta") {
		t.Error("whole word must match")
	}
}
