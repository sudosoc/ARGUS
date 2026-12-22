// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/models"
)

func TestNormalisePhoneReadsArabicAndPersianDigits(t *testing.T) {
	for in, want := range map[string]string{
		"+٢٠ ١٠٠ ١٢٣ ٤٥٦٧":   "+2010012345" + "67",
		"۰۹۱۲ ۳۴۵ ۶۷۸۹":      "09123456789",
		"+20 (100) 123-4567": "+201001234567",
		"+1 555 0100":        "+15550100",
	} {
		if got := normalisePhone(in); got != want {
			t.Errorf("normalisePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNameFromSlugKeepsNonASCIILetters(t *testing.T) {
	if got := nameFromSlug("émile-zola-1a2b"); got != "Émile Zola" {
		t.Errorf("got %q", got)
	}
	if got := nameFromSlug("jane-roe-1a2b3c"); got != "Jane Roe" {
		t.Errorf("got %q", got)
	}
}

func TestEnrichNeverCutsNotesInsideACharacter(t *testing.T) {
	tg := &models.Target{Notes: strings.Repeat("a", 29999) + strings.Repeat("é", 10)}
	if err := Enrich(tg, false, 0); err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(tg.Notes) || len(tg.Notes) > 30000 {
		t.Errorf("notes broken: %d bytes, valid=%v", len(tg.Notes), utf8.ValidString(tg.Notes))
	}
}

func TestNormalisePhoneKeepsPlus(t *testing.T) {
	for in, want := range map[string]string{"(+20) 10 1234 5678": "+201012345678", "tel:+20 10 1234 5678": "+201012345678", "\u202a+20 10 1234 5678\u202c": "+201012345678",
		"+1 202-456-1111 ext. 45": "+12024561111", "+": "", "٠١٠١٢٣٤٥٦٧٨": "0101234567" + "8"} {
		if got := normalisePhone(in); got != want {
			t.Errorf("normalisePhone(%q) = %q want %q", in, got, want)
		}
	}
}
