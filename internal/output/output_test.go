// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

func sample() *models.Report {
	return &models.Report{
		Tool: "argus", Version: "t", StartedAt: time.Now(), FinishedAt: time.Now(),
		Target: models.Target{FullName: "Jane Roe", Email: "jane@example.com"},
		Entities: []models.Entity{{Type: models.EntEmail, Value: "jane@example.com", Strong: true, Source: "x"},
			{Type: models.EntDomain, Value: "example.com"}, {Type: models.EntUsername, Value: "jroe"}},
		Findings: []models.Finding{{Module: "people", Source: "ORCID", Category: "person", URL: "javascript:alert(1)", Status: models.StatusFound,
			Confidence: 0.8, Details: map[string]string{"name": "<script>alert(1)</script>"}}},
		Geo: &models.GeoSummary{Consensus: "Cairo, Egypt (90%)", Points: []models.GeoPoint{{Label: "<b>Cairo</b>", Kind: "self-declared", Precision: "city", Weight: 0.7}}},
		Identities: []models.Identity{{ID: 1, Label: "Jane Roe", Score: 0.9, Primary: true,
			Emails: []models.Fact{{Value: "jane@example.com", Sources: []string{"Gravatar"}, Confirmed: true}},
			Docs:   []string{"javascript:alert(2)"}}},
	}
}

func TestAllFormats(t *testing.T) {
	r := sample()
	for _, f := range []string{"json", "csv", "txt", "html", "graphml", "stix", "entities", "misp", "spiderfoot", "maltego", "md", "sql"} {
		var b bytes.Buffer
		if err := Render(&b, r, f); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if b.Len() == 0 {
			t.Fatalf("%s empty", f)
		}
		switch f {
		case "graphml":
			if err := xml.Unmarshal(b.Bytes(), new(struct{ XMLName xml.Name })); err != nil {
				t.Fatalf("graphml not well-formed: %v", err)
			}
		case "stix":
			var v map[string]any
			if err := json.Unmarshal(b.Bytes(), &v); err != nil || v["type"] != "bundle" {
				t.Fatalf("stix invalid: %v", err)
			}
		case "html":
			h := b.String()
			if strings.Contains(h, "<script>alert") || strings.Contains(h, `href="javascript:`) {
				t.Fatal("html report is not escaped")
			}
			if !strings.Contains(h, "Jane Roe") {
				t.Fatal("identity missing")
			}
		}
	}
	if err := Render(&bytes.Buffer{}, r, "bogus"); err == nil {
		t.Fatal("unknown format accepted")
	}
}

func TestLivePDF(t *testing.T) {
	if os.Getenv("ARGUS_LIVE") == "" {
		t.Skip("live")
	}
	var b bytes.Buffer
	if err := Render(&b, sample(), "pdf"); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b.Bytes(), []byte("%PDF")) {
		t.Fatalf("not a pdf: %d bytes", b.Len())
	}
	t.Logf("pdf %d bytes", b.Len())
}

func TestMarkdownIsSafeAndLinked(t *testing.T) {
	r := sample()
	r.Findings = append(r.Findings, models.Finding{Module: "domain", Source: "Site", Category: "web", URL: "https://example.com/x", Status: models.StatusFound, Confidence: 0.9,
		Details: map[string]string{"list": "a\nb"}})
	var b bytes.Buffer
	if err := Render(&b, r, "md"); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, want := range []string{"---\ntool: argus", "# Jane Roe", "[[jane@example.com]]", "[[example.com]]", "[Site](https://example.com/x)", "### web (1)"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	if strings.Contains(md, "javascript:") {
		t.Error("javascript: links must not reach the note")
	}
	if !strings.Contains(md, "a ¦ b") {
		t.Error("multi-line details must stay on one list line")
	}
}

func TestSQLEscapesAndHasSchema(t *testing.T) {
	r := sample()
	r.Findings[0].Details["name"] = "O'Brien; DROP TABLE findings;--"
	var b bytes.Buffer
	if err := Render(&b, r, "sql"); err != nil {
		t.Fatal(err)
	}
	sql := b.String()
	if !strings.Contains(sql, "'O''Brien; DROP TABLE findings;--'") {
		t.Error("single quotes must be doubled")
	}
	for _, want := range []string{"CREATE TABLE findings", "CREATE TABLE finding_details", "INSERT INTO identities", "BEGIN;", "COMMIT;"} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql lacks %q", want)
		}
	}
}

func TestHTMLReportCarriesTheEmblem(t *testing.T) {
	var b bytes.Buffer
	if err := Render(&b, sample(), "html"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `src="data:image/webp;base64,`) {
		t.Error("the report must embed the logo as a data URL (html/template would otherwise replace it with #ZgotmplZ)")
	}
	if strings.Contains(b.String(), "ZgotmplZ") {
		t.Error("template sanitiser replaced a URL")
	}
}

func TestInsightsAppearInMarkdownAndHTML(t *testing.T) {
	r := &models.Report{Tool: "argus", Version: "x", Target: models.Target{Username: "lhassan"}, Insights: &models.Insights{
		Brief:   models.Brief{Headline: "Layla Hassan · Cairo", Level: "strong", Paragraphs: []string{"The best match is Layla Hassan."}, Concerns: []string{"Sources disagree about: location"}},
		Actions: []models.Action{{Priority: 90, Title: "Add a location", Why: "two people match", How: "enter a city"}},
	}}
	var md, html strings.Builder
	if err := writeMarkdown(&md, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md.String(), "## Intelligence brief") || !strings.Contains(md.String(), "Add a location") {
		t.Fatalf("markdown: %s", md.String())
	}
	if err := writeHTML(&html, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), "Intelligence brief") || !strings.Contains(html.String(), "Layla Hassan · Cairo") {
		t.Fatal("html lacks the brief")
	}
}

func TestPostsAppearInMarkdownAndNotPastTheLimit(t *testing.T) {
	r := &models.Report{Target: models.Target{Username: "ann"}}
	r.PostSources = []models.PostSource{{Platform: "Mastodon", Handle: "ann", Count: 2, Oldest: "2026-01-01T00:00:00Z", Newest: "2026-02-01T00:00:00Z"}, {Platform: "Reddit", Handle: "ann", Note: "Reddit did not show this account's history"}}
	for i := 0; i < 45; i++ {
		r.Posts = append(r.Posts, models.Post{Platform: "Mastodon", Kind: "post", Handle: "ann", Time: "2026-02-01T00:00:00Z", Text: "hello world", URL: "https://m.example/1"})
	}
	var b strings.Builder
	writePostsMarkdown(&b, r)
	out := b.String()
	for _, want := range []string{"## Public posts", "without signing in", "Reddit did not show", "and 5 more in the JSON report"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown lacks %q:\n%s", want, out)
		}
	}
}

func TestEvidencePackageAndAccountsCSV(t *testing.T) {
	r := &models.Report{Tool: "SUDOSOC ARGUS", Version: "x", Target: models.Target{Username: "lhassan"},
		Evidence: []models.Evidence{{ID: "e1", Kind: "page", URL: "https://www.instagram.com/lhassan/", Access: "ok", SHA256: "abc", Status: 200}},
		Accounts: []models.Account{{Key: "instagram:lhassan", Platform: "Instagram", Handle: "lhassan", Name: "Layla", Bio: "line1\nline2", Evidence: []string{"e1"},
			Numbers: map[string]string{"followers": "2.5K"}, Activity: &models.Activity{Posts: 3, First: "2026-01-01", Last: "2026-02-01", EngagementRate: 0.0123},
			Claimed: []models.Claimed{{Platform: "github", Handle: "lh"}}, Changes: []models.Change{{Field: "bio", From: "2026-01-01", To: "2026-02-01"}}}},
		Correlations: []models.Correlation{{A: "instagram:lhassan", B: "github:lh", Score: 0.9, Verdict: "same", Caveat: "c", Signals: []models.CorrSignal{{Kind: "cross-reference", Weight: 0.95, Source: "s", Reason: "r"}}}},
		Integrity:    &models.Integrity{Algorithm: "sha256", Digest: "d"}}
	var b strings.Builder
	if err := Render(&b, r, "evidence"); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(b.String()), &p); err != nil {
		t.Fatal(err)
	}
	if p["schema"] != EvidenceSchema || len(p["evidence"].([]any)) != 1 || len(p["accounts"].([]any)) != 1 || len(p["correlations"].([]any)) != 1 || len(p["posts"].([]any)) != 0 {
		t.Errorf("%s", b.String())
	}
	if !strings.Contains(b.String(), `"sha256": "abc"`) || !strings.Contains(b.String(), "not proof") && !strings.Contains(b.String(), "not proof of identity") && !strings.Contains(b.String(), "similarity is not proof") {
		t.Errorf("the package must carry the hashes and the caveat: %s", b.String())
	}
	b.Reset()
	if err := Render(&b, r, "accounts"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "instagram:lhassan,Instagram,lhassan") || !strings.Contains(out, "github:lh (same 90%)") || !strings.Contains(out, "bio (2026-01-01 → 2026-02-01)") || !strings.Contains(out, "0.0123") || strings.Count(out, "\n") != 2 {
		t.Errorf("%s", out)
	}
	for _, f := range []string{"evidence", "accounts"} {
		if _, ext, ok := ContentType(f); !ok || ext == "" {
			t.Errorf("content type for %s", f)
		}
	}
}

func TestTimelineCSVAndBriefHTML(t *testing.T) {
	r := &models.Report{Target: models.Target{Username: "ann"}, Timeline: []models.TimelineEvent{
		{Date: "2026-03-02", Event: "second", Source: "s"}, {Date: "2026-01-05", Event: "first", Source: "s", URL: "https://x.example"}, {Date: "2026", Event: "year only"}},
		Insights: &models.Insights{Brief: models.Brief{Headline: "H <b>", Level: "moderate"}, Actions: []models.Action{{Priority: 10, Title: "low"}, {Priority: 90, Title: "high", Why: "w"}}}}
	var b strings.Builder
	if err := writeTimelineCSV(&b, r); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "first,2026-01-05T00:00:00Z") || strings.Contains(b.String(), "year only") {
		t.Fatalf("%q", b.String())
	}
	b.Reset()
	if err := briefHTML(&b, r); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "moderate") || strings.Contains(out, "H <b>") || strings.Index(out, "high") > strings.Index(out, "low") {
		t.Fatalf("brief wrong or unescaped: %s", out)
	}
}

func TestMarkdownCarriesHypotheses(t *testing.T) {
	r := &models.Report{Target: models.Target{Username: "ann"}, Hypotheses: []models.Hypothesis{{ID: "h", Title: "Same person", Status: "open",
		Evidence: []models.HypProof{{Side: "for", Text: "they link", Ref: "https://a.example"}, {Side: "against", Text: "different timezone"}}}}}
	var b strings.Builder
	if err := writeMarkdown(&b, r); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.Contains(s, "### Same person [open]") || !strings.Contains(s, "- they link (https://a.example)") || !strings.Contains(s, "**Speaks against**") {
		t.Fatal(s)
	}
}
