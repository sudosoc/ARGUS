// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestStageNotesNameWhatLeavesTheMachine(t *testing.T) {
	all := strings.Join(StageNotes(models.Target{}, StageOptions{Pivot: true, FollowPosts: true}), "\n")
	for _, w := range []string{"OpenStreetMap", "Internet Archive", "posts"} {
		if !strings.Contains(all, w) {
			t.Errorf("missing %s", w)
		}
	}
	off := strings.Join(StageNotes(models.Target{}, StageOptions{Pivot: true, NoArchive: true}), "\n")
	if strings.Contains(off, "Internet Archive") || strings.Contains(off, "posts are copied") || strings.Contains(off, "public posts") {
		t.Errorf("switched off stages must not be listed: %s", off)
	}
}
