// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// An emoji in a text must not cut the measurement of the rest of that text short, and an item counts once however many emoji it has.
func TestStyleCountsWholeTextsAfterAnEmoji(t *testing.T) {
	var plain, emoji []string
	for i := 0; i < 10; i++ {
		base := fmt.Sprintf("Honestly I think the rules for case %d are fine, but the logging is not good enough. We should fix it first, right?! ", i)
		plain = append(plain, strings.Repeat(base, 3))
		emoji = append(emoji, "😍😍😍 "+strings.Repeat(base, 3))
	}
	sp, se := StyleOf(plain), StyleOf(emoji)
	if sp == nil || se == nil {
		t.Fatal("enough text to measure")
	}
	if se.emoji != 1 || sp.emoji != 0 {
		t.Errorf("emoji share: %v / %v", se.emoji, sp.emoji)
	}
	// punctuation per 100 characters must not collapse because the text starts with an emoji
	if se.punct[0] < sp.punct[0]*0.5 {
		t.Errorf("punctuation after an emoji was dropped: %v vs %v", se.punct[0], sp.punct[0])
	}
	if s := Similarity(sp, se); s <= 0 || Similarity(sp, se) != s {
		t.Errorf("similarity should be stable: %v", s)
	}
}

// Identifier signals are listed in the same order on every run.
func TestIdentifierSignalOrderIsStable(t *testing.T) {
	ids := map[string]string{"numeric id": "1", "steam id": "2", "user id": "3"}
	rep := &models.Report{Accounts: []models.Account{
		acct("Steam", "x1", func(a *models.Account) { a.IDs = ids }),
		acct("Reddit", "y2", func(a *models.Account) { a.IDs = ids }),
	}}
	var first string
	for i := 0; i < 30; i++ {
		cs, _ := Run(rep)
		if len(cs) != 1 {
			t.Fatalf("expected one pair: %+v", cs)
		}
		var got string
		for _, s := range cs[0].Signals {
			got += s.Reason + "|"
		}
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("signal order changed:\n%s\n%s", got, first)
		}
	}
}
