// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestCleanHypotheses(t *testing.T) {
	good := []models.Hypothesis{{ID: "h1", Title: "  Same person  ", Status: "open", Evidence: []models.HypProof{{Side: "for", Text: " both link ", Ref: "https://x.example"}}}, {ID: "h2", Status: "open"}}
	out, ok := cleanHypotheses(good)
	if !ok || len(out) != 1 || out[0].Title != "Same person" || out[0].Evidence[0].Text != "both link" {
		t.Fatalf("%+v %v", out, ok)
	}
	bad := [][]models.Hypothesis{
		{{ID: "a", Title: "x", Status: "maybe"}},
		{{ID: "a", Title: "x", Status: "open", Evidence: []models.HypProof{{Side: "sideways", Text: "t"}}}},
		{{ID: "a", Title: strings.Repeat("x", 201), Status: "open"}},
		{{ID: "a", Title: "x", Status: "open"}, {ID: "a", Title: "y", Status: "open"}},
		{{ID: "", Title: "x", Status: "open"}},
	}
	for i, b := range bad {
		if _, ok := cleanHypotheses(b); ok {
			t.Errorf("bad input %d accepted", i)
		}
	}
	many := make([]models.Hypothesis, maxHyp+1)
	if _, ok := cleanHypotheses(many); ok {
		t.Error("too many accepted")
	}
}
