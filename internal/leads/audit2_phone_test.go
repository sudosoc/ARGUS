// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package leads

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestPhoneLinksUseInternationalForm(t *testing.T) {
	for _, tg := range []models.Target{{Phone: "0020 10 1234 5678"}, {Phone: "01012345678", Location: "Egypt"}} {
		found := false
		for _, l := range Build(tg) {
			if l.URL == "https://wa.me/201012345678" {
				found = true
			}
			if l.Label == "WhatsApp" && !found {
				t.Errorf("%+v: wrong link %s", tg, l.URL)
			}
		}
		if !found {
			t.Errorf("%+v: no wa.me link in international form", tg)
		}
	}
	for _, l := range Build(models.Target{Phone: "01012345678"}) { // country unknown: no chat links guessed
		if l.Label == "WhatsApp" || l.Label == "Telegram" {
			t.Errorf("link built from a number with no country: %s", l.URL)
		}
	}
}
