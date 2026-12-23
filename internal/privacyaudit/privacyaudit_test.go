// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package privacyaudit

import (
	"crypto/md5" //nolint:gosec
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func rep() *models.Report {
	m := md5.Sum([]byte("jane@example.com"))
	return &models.Report{
		Target: models.Target{FullName: "Jane Roe", Username: "jroe", Email: "Jane@Example.com"},
		Evidence: []models.Evidence{
			{ID: "e1", URL: "https://api.github.com/users/jroe", Module: "profiles"},
			{ID: "e2", URL: "https://api.github.com/users/jroe/repos", Module: "devtrace"},
			{ID: "e3", URL: "https://www.gravatar.com/avatar/" + hex.EncodeToString(m[:]) + "?d=404", Module: "footprint"},
			{ID: "e4", URL: "https://www.bing.com/search?q=%22Jane+Roe%22", Module: "images"},
			{ID: "e5", URL: "https://example.org/about", Module: "profilecard"},
		},
		Modules:  []models.ModuleRun{{Name: "profiles", Checked: 3}, {Name: "ahmia", Checked: 1}, {Name: "phone", Checked: 1}},
		ToolRuns: []models.ToolRun{{Tool: "whatweb", Command: "whatweb https://example.org/x?u=jroe"}, {Tool: "holehe", Command: "holehe jane@example.com"}},
		Settings: map[string]string{"pivot": "true", "wayback": "true", "follow_posts": "true", "proxies": "0"},
	}
}

func find(a *Audit, host string) *Outbound {
	for i := range a.Hosts {
		if a.Hosts[i].Host == host {
			return &a.Hosts[i]
		}
	}
	return nil
}

func TestCarries(t *testing.T) {
	a := Build(rep())
	gh := find(a, "api.github.com")
	if gh == nil || gh.Requests != 2 || !gh.Measured || strings.Join(gh.Carries, ",") != "username" {
		t.Fatalf("%+v", gh)
	}
	if len(gh.Modules) != 2 {
		t.Fatalf("%+v", gh.Modules)
	}
	g := find(a, "www.gravatar.com")
	if g == nil || !strings.Contains(strings.Join(g.Carries, ","), "hashed") {
		t.Fatalf("gravatar hash not detected: %+v", g)
	}
	b := find(a, "www.bing.com")
	if b == nil || strings.Join(b.Carries, ",") != "full name" {
		t.Fatalf("name in query not detected: %+v", b)
	}
	if o := find(a, "example.org"); o == nil || len(o.Carries) != 0 {
		t.Fatalf("false positive: %+v", o)
	}
}

func TestDeclaredAndTools(t *testing.T) {
	a := Build(rep())
	var ahmia, phone bool
	for _, d := range a.Declared {
		ahmia = ahmia || d.Module == "ahmia"
		phone = phone || d.Module == "phone"
	}
	if !ahmia || phone { // ahmia sends something and left no evidence; phone sends nothing
		t.Fatalf("%+v", a.Declared)
	}
	if len(a.Tools) != 1 || a.Tools[0].Host != "example.org" || strings.Join(a.Tools[0].Carries, ",") != "username" {
		t.Fatalf("%+v", a.Tools)
	}
	joined := strings.Join(a.Stages, "\n")
	if !strings.Contains(joined, "holehe") || !strings.Contains(joined, "Nominatim") {
		t.Fatal(joined)
	}
}

func TestNoValuesInOutput(t *testing.T) {
	a := Build(rep())
	b, _ := json.Marshal(a)
	for _, s := range []string{"Jane Roe", "jane@example.com", "Jane@Example.com", "?d=404", "q=%22"} {
		if strings.Contains(string(b), s) || strings.Contains(a.Markdown(), s) {
			t.Fatalf("audit leaks %q", s)
		}
	}
	if !strings.Contains(a.Markdown(), "| api.github.com | 2 |") {
		t.Fatal(a.Markdown())
	}
}

func TestShortValuesNeverMatch(t *testing.T) {
	r := rep()
	r.Target.Username = "ab"
	r.Evidence = []models.Evidence{{URL: "https://x.test/about", Module: "m"}}
	if a := Build(r); len(a.Hosts[0].Carries) != 0 {
		t.Fatal("2-char value matched")
	}
}
