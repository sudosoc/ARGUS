// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package dorks

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestRelevantWholeWords(t *testing.T) {
	q := `"John Ball"`
	if relevant(q, result{Title: "John smashes football record", URL: "https://x.example/a"}) {
		t.Error("ball inside football must not count")
	}
	if !relevant(q, result{Title: "portrait", URL: "https://x.example/johnball"}) {
		t.Error("joined address words must count")
	}
	if !relevant(q, result{Title: "John Ball - portrait"}) {
		t.Error("plain title must count")
	}
}

func TestVariantsDoNotPushOutTypedNameDorks(t *testing.T) {
	tg := models.Target{FullName: "Seif Elsayed", Company: "Acme", Domain: "acme.example", Location: "Cairo", Username: "sudosoc", Email: "s@acme.example"}
	qs := Generate(tg)
	if len(qs) > 30 {
		qs = qs[:30]
	}
	found := false
	for _, q := range qs {
		if strings.Contains(q.Query, `"Seif Elsayed" "Acme"`) {
			found = true
		}
	}
	if !found {
		t.Error("the most specific query for the typed name was cut")
	}
	for _, q := range Generate(models.Target{FullName: `Seif "Dodo" Elsayed`}) {
		if strings.Contains(q.Query, `"Seif "Dodo"`) {
			t.Fatalf("quote inside a quoted phrase: %s", q.Query)
		}
	}
}
