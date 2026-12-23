// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

func trustReport() *models.Report {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return &models.Report{Tool: "argus", Version: "t", StartedAt: t0, FinishedAt: t0.Add(time.Minute),
		Target:   models.Target{FullName: "Jane Rowland", Username: "jrow_77", Email: "jane.rowland@mailbox.test"},
		Entities: []models.Entity{{Type: models.EntEmail, Value: "jane.rowland@mailbox.test", Source: "Gravatar"}},
		Evidence: []models.Evidence{{ID: "e1", URL: "https://api.github.com/users/jrow_77", FetchedAt: t0, Status: 200, Access: "ok", Module: "profiles"}},
		Findings: []models.Finding{{Module: "profiles", Source: "GitHub", URL: "https://github.com/jrow_77", Status: models.StatusFound, Confidence: 0.9}}}
}

func TestPrivacyAndShareEndpoints(t *testing.T) {
	ts, srv := newTestServerWith(t)
	sc := srv.mgr.restore(trustReport())
	resp := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/privacy", "", authed())
	var a struct {
		Hosts []struct {
			Host    string
			Carries []string
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil || resp.StatusCode != 200 || len(a.Hosts) != 1 || a.Hosts[0].Host != "api.github.com" || len(a.Hosts[0].Carries) != 1 {
		t.Fatalf("privacy: %d %v %+v", resp.StatusCode, err, a)
	}
	if r := do(t, "GET", ts.URL+"/api/scans/nope/privacy", "", authed()); r.StatusCode != 404 {
		t.Fatalf("unknown scan: %d", r.StatusCode)
	}
	if r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/privacy", "", nil); r.StatusCode == 200 {
		t.Fatal("privacy endpoint answered without the token")
	}
	sh := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/share?format=json", "", authed())
	body, _ := io.ReadAll(sh.Body)
	if sh.StatusCode != 200 || strings.Contains(string(body), "jane.rowland") || strings.Contains(string(body), "jrow_77") || !strings.Contains(string(body), "[email 1]") {
		t.Fatalf("share: %d %s", sh.StatusCode, body)
	}
	if !strings.Contains(sh.Header.Get("X-Argus-Redaction"), "e-mails") {
		t.Fatalf("header %q", sh.Header.Get("X-Argus-Redaction"))
	}
	if r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/share?format=exe", "", authed()); r.StatusCode != 400 {
		t.Fatalf("bad format: %d", r.StatusCode)
	}
}

func TestCaseSignAndVerifyEndpoints(t *testing.T) {
	t.Setenv("ARGUS_SETTINGS_DIR", t.TempDir())
	ts, srv := newTestServerWith(t)
	dir := t.TempDir()
	srv.cases.dir = dir
	id := SaveCase(dir, trustReport())
	get := func() map[string]any {
		var m map[string]any
		json.NewDecoder(do(t, "GET", ts.URL+"/api/cases/"+id+"/verify", "", authed()).Body).Decode(&m)
		return m
	}
	if m := get(); m["signed"] != false {
		t.Fatalf("unsigned case: %v", m)
	}
	if r := do(t, "POST", ts.URL+"/api/cases/"+id+"/sign", "{}", authed()); r.StatusCode != 200 {
		t.Fatalf("sign: %d", r.StatusCode)
	}
	if m := get(); m["signed"] != true || m["ok"] != true {
		t.Fatalf("verify after sign: %v", m)
	}
	p := filepath.Join(dir, id+".json")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), `"confidence":0.9`, `"confidence":0.1`, 1)), 0o600)
	m := get()
	if m["ok"] != false || !strings.Contains(m["summary"].(string), `section "findings" changed`) {
		t.Fatalf("tamper: %v", m)
	}
	if r := do(t, "GET", ts.URL+"/api/cases/..%2Fx/verify", "", authed()); r.StatusCode != 404 {
		t.Fatalf("bad id: %d", r.StatusCode)
	}
}
