// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// trustSample is a case that carries every kind of value redaction has to hide, in structured fields and in free text.
func trustSample() *models.Report {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	r := &models.Report{
		Tool: "argus", Version: "t", StartedAt: t0, FinishedAt: t0.Add(2 * time.Minute),
		Target: models.Target{FullName: "Jane Rowland", Username: "jrow_77", Email: "jane.rowland@mailbox.test", Phone: "+201012345678", IP: "203.0.113.9",
			Notes: "CV: Jane Rowland, Cairo, jane.rowland@mailbox.test", Coords: "30.04442,31.23571"},
		Settings:  map[string]string{"goal": "identify", "pivot": "true", "wayback": "true", "follow_posts": "true"},
		Integrity: &models.Integrity{Algorithm: "sha256", Digest: strings.Repeat("c", 64)},
		Entities: []models.Entity{
			{Type: models.EntEmail, Value: "jane.rowland@mailbox.test", Strong: true, Source: "Gravatar"},
			{Type: models.EntUsername, Value: "jrow_77", Source: "GitHub"},
			{Type: models.EntPhone, Value: "+201012345678", Source: "profile"},
			{Type: models.EntIP, Value: "203.0.113.9", Source: "dns"},
			{Type: models.EntImage, Value: "https://cdn.picstore.test/p/abc123.jpg", Source: "GitHub"},
			{Type: models.EntDomain, Value: "found.example", Source: "GitHub"}},
		Findings: []models.Finding{
			{Module: "profiles", Source: "GitHub", URL: "https://github.com/jrow_77", Status: models.StatusFound, Confidence: 0.9, EvidenceIDs: []string{"e1"},
				Timestamp: t0.Add(30 * time.Second), Details: map[string]string{"name": "Jane Rowland", "bio": "Writes code. Proud Muslim. Mail jane.rowland@mailbox.test"},
				Entities: []models.Entity{{Type: models.EntUsername, Value: "jrow_77"}, {Type: models.EntEmail, Value: "jane.rowland@mailbox.test", Strong: true}, {Type: models.EntDomain, Value: "found.example"}}},
		},
		Evidence: []models.Evidence{{ID: "e1", URL: "https://api.github.com/users/jrow_77", FetchedAt: t0, Status: 200, Access: "ok", SHA256: strings.Repeat("ab", 32), Module: "profiles"}},
		Accounts: []models.Account{{Key: "github:jrow_77", Platform: "GitHub", Handle: "jrow_77", URL: "https://github.com/jrow_77", Name: "Jane Rowland",
			Photo: "https://avatars.picstore.test/u/9?v=4", Bio: "Jane Rowland, engineer", Emails: []string{"jane.rowland@mailbox.test"}, Evidence: []string{"e1"}}},
		Photos:   []models.Photo{{URL: "https://avatars.picstore.test/u/9?v=4", SHA256: strings.Repeat("d", 64), DHash: "ffff0000ffff0000", GPS: "30.04442,31.23571"}},
		Posts:    []models.Post{{Platform: "GitHub", Handle: "jrow_77", Text: "hi from Jane Rowland", Media: []string{"https://cdn.picstore.test/m/1.jpg"}, Lat: 30.04442, Lon: 31.23571}},
		Geo:      &models.GeoSummary{Consensus: "Cairo", Points: []models.GeoPoint{{Label: "Cairo", Kind: "given", Lat: 30.04442, Lon: 31.23571, Precision: "exact", Weight: 0.7}}},
		Notes:    map[string]string{"identity": "analyst: Jane Rowland lives on Example Street"},
		ToolRuns: []models.ToolRun{{Tool: "holehe", Command: "holehe jane.rowland@mailbox.test", Output: "jane.rowland@mailbox.test used on X"}},
		Identities: []models.Identity{{ID: 1, Label: "Jane Rowland", Score: 0.9, Primary: true, Bio: "Jane writes",
			Names:     []models.Fact{{Value: "Jane Rowland", Sources: []string{"GitHub"}}},
			Emails:    []models.Fact{{Value: "jane.rowland@mailbox.test", Sources: []string{"Gravatar"}, Confirmed: true}},
			Phones:    []models.Fact{{Value: "+201012345678", Sources: []string{"profile"}}},
			Usernames: []models.Fact{{Value: "jrow_77", Sources: []string{"GitHub"}}},
			Photos:    []string{"https://avatars.picstore.test/u/9?v=4"},
			Accounts:  []models.AccountSummary{{Platform: "GitHub", Handle: "jrow_77", Name: "Jane Rowland", Photo: "https://avatars.picstore.test/u/9?v=4"}}}},
		Dossiers: []models.Dossier{{Identity: 1, Label: "Jane Rowland", Score: 0.9, Facts: []models.DossierFact{
			{Kind: "name", Value: "Jane Rowland", Source: "GitHub", URL: "https://github.com/jrow_77", Evidence: []string{"e1"}, Existence: 0.9, Attribution: 0.8},
			{Kind: "email", Value: "jane.rowland@mailbox.test", Source: "Gravatar", Existence: 0.9, Attribution: 0.7}}}},
		Timeline: []models.TimelineEvent{{Date: "2020-05-01", Event: "Jane Rowland joined GitHub as jrow_77", Source: "GitHub"}},
		Insights: &models.Insights{Brief: models.Brief{Headline: "Jane Rowland probably runs jrow_77", Level: "moderate", Paragraphs: []string{"Reachable at jane.rowland@mailbox.test or +201012345678."}}},
	}
	return r
}

// every value that must not survive in a redacted export (not the pseudonyms, not generic words).
var leakValues = []string{"Jane Rowland", "jane.rowland", "mailbox.test", "jrow_77", "jrow", "201012345678", "1012345678", "203.0.113.9", "Rowland", "picstore",
	"abc123", "30.04442", "31.23571", "dddddddddddd", "ffff0000", "Example Street", "Muslim", "holehe jane"}

var allTextFormats = []string{"json", "csv", "txt", "html", "graphml", "stix", "entities", "misp", "spiderfoot", "maltego", "md", "sql", "evidence", "accounts", "timeline",
	"case", "casehtml", "privacy", "privacymd"}

func TestRedactNoLeakInAnyFormat(t *testing.T) {
	for _, mask := range []bool{false, true} {
		for _, f := range allTextFormats {
			var buf bytes.Buffer
			st, err := RenderRedacted(&buf, trustSample(), f, RedactPolicy{Mask: mask})
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			if buf.Len() == 0 {
				t.Fatalf("%s empty", f)
			}
			low := strings.ToLower(buf.String())
			for _, v := range leakValues {
				if mask && v == "mailbox.test" {
					continue // the mask keeps the address's domain on purpose ("j***@mailbox.test")
				}
				if strings.Contains(low, strings.ToLower(v)) {
					i := strings.Index(low, strings.ToLower(v))
					t.Errorf("format %s (mask=%v) leaks %q: …%s…", f, mask, v, buf.String()[max(0, i-40):min(len(buf.String()), i+60)])
				}
			}
			if st.Counts["email"] == 0 || st.Counts["handle"] == 0 || st.Counts["name"] == 0 {
				t.Fatalf("stats %v", st.Counts)
			}
		}
	}
}

func TestRedactConsistentAndOriginalUntouched(t *testing.T) {
	r := trustSample()
	cp, st := Redact(r, RedactPolicy{})
	if r.Target.Email != "jane.rowland@mailbox.test" || len(r.Photos) != 1 || r.ToolRuns == nil {
		t.Fatal("original changed")
	}
	if cp.Target.Email != "[email 1]" || cp.Entities[0].Value != "[email 1]" || cp.Identities[0].Emails[0].Value != "[email 1]" {
		t.Fatalf("same e-mail got different pseudonyms: %q %q", cp.Target.Email, cp.Entities[0].Value)
	}
	if cp.Target.FullName != "[person 1]" || cp.Identities[0].Label != "[person 1]" {
		t.Fatalf("name %q %q", cp.Target.FullName, cp.Identities[0].Label)
	}
	if cp.Integrity != nil || cp.Settings["redacted"] != "true" || cp.Settings["redacted_from"] != strings.Repeat("c", 64) {
		t.Fatalf("integrity/settings: %+v %v", cp.Integrity, cp.Settings)
	}
	if cp.Posts[0].Lat != 30.0 || cp.Geo.Points[0].Lat != 30.0 {
		t.Fatalf("coordinates not rounded: %v %v", cp.Posts[0].Lat, cp.Geo.Points[0].Lat)
	}
	if st.Key["jane.rowland@mailbox.test"] != "[email 1]" || !strings.Contains(string(st.RedactionKeyJSON()), "[email 1]") {
		t.Fatal("key table")
	}
	// Evidence hashes and structure survive: the copy is still a readable case.
	if cp.Evidence[0].SHA256 != strings.Repeat("ab", 32) || !strings.Contains(cp.Findings[0].URL, "github.com/[handle") {
		t.Fatalf("%+v %q", cp.Evidence[0], cp.Findings[0].URL)
	}
}

func TestRedactBoundariesAndShortHandles(t *testing.T) {
	r := &models.Report{Target: models.Target{Username: "ab"}, Findings: []models.Finding{{Module: "m", Source: "s", Details: map[string]string{"x": "about the cab and ab"}}}}
	cp, _ := Redact(r, RedactPolicy{})
	if got := cp.Findings[0].Details["x"]; got != "about the cab and ab" {
		t.Fatalf("a 2-letter handle changed ordinary words: %q", got)
	}
	if cp.Target.Username != "[handle 1]" {
		t.Fatalf("field not masked: %q", cp.Target.Username)
	}
	r2 := &models.Report{Target: models.Target{Username: "jrowx"}, Findings: []models.Finding{{Details: map[string]string{"x": "jrowx jrowxy xjrowx (jrowx)"}}}}
	cp2, _ := Redact(r2, RedactPolicy{})
	if got := cp2.Findings[0].Details["x"]; got != "[handle 1] jrowxy xjrowx ([handle 1])" {
		t.Fatalf("boundaries: %q", got)
	}
}

func TestRedactWithholdsProtectedTopics(t *testing.T) {
	_, st := Redact(trustSample(), RedactPolicy{})
	if st.Withheld == 0 || !strings.Contains(st.Summary(), "protected-topic") || !strings.Contains(st.Summary(), "anonymous") {
		t.Fatal(st.Summary())
	}
}

func TestUnredactedExportStillHasValues(t *testing.T) { // the leak scan is only meaningful if the values are there without redaction
	var buf bytes.Buffer
	Render(&buf, trustSample(), "json")
	if !strings.Contains(buf.String(), "jane.rowland@mailbox.test") {
		t.Fatal("sample lost its values")
	}
}

func TestCaseReport(t *testing.T) {
	var md bytes.Buffer
	if err := Render(&md, trustSample(), "case"); err != nil {
		t.Fatal(err)
	}
	s := md.String()
	for _, want := range []string{"# Case report", "## Executive summary", "## Claims, each with its evidence", "## What was not checked", "## Evidence cited", "## Glossary",
		"Exists —", "Belongs —", "Same person —", "Similarity is never proof of identity", "| e1 |", "withheld", "api.github.com/users/"} {
		if !strings.Contains(s, want) {
			t.Errorf("case report lacks %q", want)
		}
	}
	// Every claim row names evidence or says there is none.
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "| name:") || strings.HasPrefix(line, "| email:") {
			if !strings.Contains(line, "e1") && !strings.Contains(line, "no page record") {
				t.Errorf("claim without evidence statement: %s", line)
			}
		}
	}
	if !strings.Contains(s, "no page record") {
		t.Error("a claim with no evidence must say so")
	}
	if strings.Contains(s, "Muslim") {
		t.Error("protected topic in the case report")
	}
	var h bytes.Buffer
	r := trustSample()
	r.Findings[0].Details["bio"] = "<script>alert(1)</script>"
	r.Dossiers[0].Facts[0].Value = "<script>alert(1)</script>"
	if err := Render(&h, r, "casehtml"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.String(), "<script>alert") || !strings.Contains(h.String(), "&lt;script&gt;") {
		t.Fatal("case html not escaped")
	}
}

func TestCaseReportEmpty(t *testing.T) {
	var b bytes.Buffer
	if err := Render(&b, &models.Report{}, "case"); err != nil || !strings.Contains(b.String(), "No claims were assembled") {
		t.Fatalf("%v %s", err, b.String())
	}
}

func TestIntegrationFidelity(t *testing.T) {
	r := trustSample()
	var sf bytes.Buffer
	Render(&sf, r, "spiderfoot")
	rows, _ := csv.NewReader(&sf).ReadAll()
	found := false
	for _, row := range rows[1:] {
		if row[5] == "jane.rowland@mailbox.test" && row[3] == "Gravatar" || row[5] == "jrow_77" && row[3] == "input" {
			found = true
		}
		if strings.HasPrefix(row[0], time.Now().UTC().Format("2006-01-02")) {
			t.Fatalf("row stamped with the current time: %v", row)
		}
	}
	if !found {
		t.Fatalf("rows: %v", rows)
	}
	var ts []string
	for _, row := range rows[1:] {
		if row[5] == "jrow_77" {
			ts = append(ts, row[0], row[2])
		}
	}
	if ts[0] != "2026-12-01 10:00:00" || ts[1] != "argus_input" {
		t.Fatalf("input row: %v", ts)
	}
	var ms bytes.Buffer
	Render(&ms, r, "misp")
	var ev struct {
		Event struct {
			UUID      string `json:"uuid"`
			Tag       []struct{ Name string }
			Attribute []struct {
				UUID, Value, Comment string
				Tag                  []struct{ Name string }
			}
		}
	}
	if err := json.Unmarshal(ms.Bytes(), &ev); err != nil || !uuidRe.MatchString(ev.Event.UUID) || len(ev.Event.Tag) == 0 {
		t.Fatalf("misp: %v %+v", err, ev.Event)
	}
	okc := false
	for _, a := range ev.Event.Attribute {
		if !uuidRe.MatchString(a.UUID) {
			t.Fatalf("attribute uuid %q", a.UUID)
		}
		if a.Value == "found.example" && strings.Contains(a.Comment, "confidence 90%") && strings.Contains(a.Comment, "evidence e1") {
			okc = true
		}
	}
	if !okc {
		t.Fatalf("confidence/evidence not carried: %+v", ev.Event.Attribute)
	}
	var m1, m2 bytes.Buffer
	Render(&m1, r, "misp")
	Render(&m2, r, "misp")
	if m1.String() != m2.String() {
		t.Fatal("misp not deterministic")
	}
	var mt bytes.Buffer
	Render(&mt, r, "maltego")
	if !strings.Contains(mt.String(), "Confidence,Evidence") || !strings.Contains(mt.String(), "90,e1") {
		t.Fatalf("maltego: %s", mt.String())
	}
}
