// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/demo"
	"github.com/sudosoc/argus/internal/models"
)

func TestSearchAcrossSavedCases(t *testing.T) {
	cs := &caseStore{dir: t.TempDir()}
	a := demo.Report()
	cs.save(a)
	b := &models.Report{StartedAt: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Target: models.Target{Username: "other"}, Notes: map[string]string{"x": "Met the Demo_Person handle on a forum"}}
	cs.save(b)
	hits := cs.search("demo_person")
	cases := map[string]bool{}
	for _, h := range hits {
		cases[h.Case] = true
		if !strings.Contains(strings.ToLower(h.Snippet), "demo_person") {
			t.Fatalf("snippet lacks the match: %+v", h)
		}
	}
	if len(cases) != 2 {
		t.Fatalf("both cases should match: %+v", hits)
	}
	if hits[0].At < hits[len(hits)-1].At {
		t.Fatal("newest case first")
	}
	if len(cs.search("de")) != 0 || len(cs.search("zzzzzz")) != 0 {
		t.Fatal("short or absent text must give nothing")
	}
}
