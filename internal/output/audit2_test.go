// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/models"
)

func TestMarkdownDoesNotEmbedScrapedImagesOrHTML(t *testing.T) {
	bad := "![](https://evil.example/p.png) <img src=https://evil.example/q.png> [[x]]"
	r := &models.Report{
		Target:     models.Target{Username: "bob"},
		Posts:      []models.Post{{Platform: "x", Kind: "post", Text: bad}},
		Identities: []models.Identity{{ID: 1, Label: "Bob", Bio: bad + strings.Repeat("ع", 300)}},
		Findings:   []models.Finding{{Module: "m", Source: "s", Status: models.StatusFound, Confidence: 0.9, Details: map[string]string{"bio": bad}}},
	}
	var b bytes.Buffer
	if err := Render(&b, r, "md"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, w := range []string{"![", "<img"} {
		for i := 0; ; {
			j := strings.Index(out[i:], w)
			if j < 0 {
				break
			}
			if j+i == 0 || out[i+j-1] != '\\' {
				t.Fatalf("unescaped %q in note:\n%s", w, out)
			}
			i += j + 1
		}
	}
	if !utf8.ValidString(out) {
		t.Fatal("note is not valid UTF-8")
	}
}

func TestBriefLeavesOutNotFoundResults(t *testing.T) {
	r := &models.Report{Target: models.Target{Username: "bob"}, Findings: []models.Finding{
		{Module: "social", Source: "Site", URL: "https://nothere.example/bob", Status: models.StatusNotFound, Confidence: 0.95},
		{Module: "social", Source: "Real", URL: "https://real.example/bob", Status: models.StatusFound, Confidence: 0.9},
	}}
	var b bytes.Buffer
	if err := briefHTML(&b, r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "nothere.example") || !strings.Contains(b.String(), "real.example") {
		t.Fatalf("brief evidence wrong:\n%s", b.String())
	}
}
