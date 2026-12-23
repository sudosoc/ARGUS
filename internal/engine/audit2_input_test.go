// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"reflect"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestEnrichProfileLinks(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/johndoe?tab=repositories": "johndoe",
		"https://github.com/johndoe.":                 "johndoe",
		"https://gitlab.com/johndoe#x":                "johndoe",
		"https://t.me/johndoe?start=1":                "johndoe",
		"https://x.com/johndoe/status/123":            "johndoe",
		"https://www.instagram.com/johndoe/reels/":    "johndoe",
		"https://github.com/johndoe/repo":             "johndoe",
		"https://bsky.app/profile/john.bsky.social":   "john.bsky.social",
		"https://www.snapchat.com/add/johndoe":        "johndoe",
	} {
		tg := models.Target{Domain: in}
		if err := Enrich(&tg, false, 5); err != nil || tg.Username != want || tg.Domain != "" {
			t.Errorf("%s: user %q domain %q err %v, want %q", in, tg.Username, tg.Domain, err, want)
		}
	}
	tg := models.Target{Domain: "https://www.facebook.com/profile.php?id=100012345678"}
	if err := Enrich(&tg, false, 5); err == nil || tg.Username != "" {
		t.Errorf("profile.php: want an error, got user %q err %v", tg.Username, err)
	}
	tg = models.Target{Domain: "https://wa.me/201001234567"}
	if err := Enrich(&tg, false, 5); err != nil || tg.Phone != "+201001234567" || tg.Username != "" {
		t.Errorf("wa.me: %+v %v", tg, err)
	}
	tg = models.Target{Domain: "https://www.linkedin.com/company/acme-corp"}
	if err := Enrich(&tg, false, 5); err != nil || tg.Company != "Acme Corp" || tg.FullName != "" {
		t.Errorf("company link: %+v %v", tg, err)
	}
	tg = models.Target{Domain: "github.com"}
	if err := Enrich(&tg, false, 5); err != nil || tg.Domain != "github.com" {
		t.Errorf("bare platform domain: %+v %v", tg, err)
	}
}

func TestEnrichUsernameCleaning(t *testing.T) {
	for _, in := range []string{"@john_doe", "\u200fjohn_doe", "john\u200b_doe", "https://gitlab.com/john_doe", " @john_doe "} {
		tg := models.Target{Username: in}
		if err := Enrich(&tg, false, 5); err != nil || tg.Username != "john_doe" {
			t.Errorf("%q -> %q (%v)", in, tg.Username, err)
		}
	}
}

func TestEnrichAliasSingleWord(t *testing.T) {
	tg := models.Target{Alias: "dark_knight"}
	if err := Enrich(&tg, false, 5); err != nil || !reflect.DeepEqual(tg.Aliases, []string{"dark_knight", "darkknight"}) {
		t.Errorf("aliases %v %v", tg.Aliases, err)
	}
}

func TestEnrichFreeMailCountryDomain(t *testing.T) {
	tg := models.Target{Email: "john@yahoo.co.uk"}
	if err := Enrich(&tg, false, 5); err != nil || tg.Domain != "" {
		t.Errorf("domain %q", tg.Domain)
	}
}

func TestCoordsNaN(t *testing.T) {
	if _, ok := NormaliseCoords("nan,nan"); ok {
		t.Error("nan accepted")
	}
}
