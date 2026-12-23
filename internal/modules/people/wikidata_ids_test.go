// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestWikidataExtraIDs(t *testing.T) {
	claims := map[string][]string{
		"P214": {"12345678"}, "P213": {"0000 0001 2345 6789"}, "P227": {" 118540238 "}, "P2038": {"Ada-Lovelace"},
		"P4033": {"@ada@hachyderm.io"}, "P3789": {"adal"}, "P2397": {""},
	}
	rec := models.Record{IDs: map[string]string{"wikidata": "Q1"}}
	wikidataExtraIDs(&rec, func(p string) []string { return claims[p] })
	if rec.IDs["viaf"] != "12345678" || rec.IDs["gnd"] != "118540238" || rec.IDs["isni"] == "" || rec.IDs["researchgate"] != "Ada-Lovelace" {
		t.Errorf("ids: %+v", rec.IDs)
	}
	if _, ok := rec.IDs["youtube channel"]; ok {
		t.Errorf("an empty claim must not become an id: %+v", rec.IDs)
	}
	got := map[string]bool{}
	for _, u := range rec.Usernames {
		got[u] = true
	}
	if !got["mastodon:ada@hachyderm.io"] || !got["telegram:adal"] || len(got) != 2 {
		t.Errorf("usernames: %v", rec.Usernames)
	}
}
