// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestReaderGapSaysRefusedNotAbsent(t *testing.T) {
	for code, want := range map[int]bool{0: true, 200: true, 403: true, 429: true, 502: true, 404: false, 400: false} {
		var got []models.Finding
		readerGap("npm packages", code, func(f models.Finding) { got = append(got, f) })
		if (len(got) == 1) != want {
			t.Errorf("HTTP %d: %+v", code, got)
		}
		if want && got[0].Status != models.StatusError {
			t.Errorf("HTTP %d: status %v", code, got[0].Status)
		}
	}
}
