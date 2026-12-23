// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestPhoneDigitsCompareWritingFreely(t *testing.T) {
	if sharedPhone([]string{"+20 100 123 4567"}, []string{"+201001234567"}) == "" {
		t.Fatal("same number written two ways not matched")
	}
	if sharedPhone([]string{"+20 100 123 4567"}, []string{"+201001234568"}) != "" {
		t.Fatal("different numbers matched")
	}
}

func TestNearHashesCountAsOneDefaultAvatar(t *testing.T) {
	rep := &models.Report{}
	for i, h := range []string{"0000000000000000", "0000000000000001", "0000000000000003", "0000000000000007", "ffff000000000000"} {
		p := "http://x/" + string(rune('a'+i))
		rep.Photos = append(rep.Photos, models.Photo{URL: p, DHash: h})
		rep.Accounts = append(rep.Accounts, models.Account{Key: "k" + p, Photo: p})
	}
	ix := newIndex(rep)
	if n := ix.hashUsed[0]; n < 4 {
		t.Fatalf("near copies counted %d, want 4", n)
	}
}
