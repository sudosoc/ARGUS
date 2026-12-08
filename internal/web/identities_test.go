// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
)

// P3: a merge can be undone; the case is re-resolved from its own findings and remembers the split.
func TestUndoMerge(t *testing.T) {
	ts, srv := newTestServerWith(t)
	mk := func(src, plat, url string) models.Finding {
		return models.Finding{Module: "profilecard", Source: src, Status: models.StatusFound, Confidence: 0.7, URL: url,
			Record: &models.Record{Platform: plat, URL: url, Self: true, Websites: []string{"https://jroe.example/"}}}
	}
	rep := &models.Report{Target: models.Target{Username: "jroe"}, StartedAt: time.Now(),
		Findings: []models.Finding{mk("GitHub profile card", "GitHub", "https://github.com/jroe"), mk("Medium profile card", "Medium", "https://medium.com/@jroe")}}
	res := identity.ResolveFindings(rep.Findings, rep.Target, nil)
	rep.Identities = res.Identities
	if len(res.Identities) != 1 || len(res.Identities[0].Merges) != 1 {
		t.Fatalf("setup: %+v", res.Identities)
	}
	sc := srv.mgr.restore(rep)
	m := res.Identities[0]
	body, _ := json.Marshal(map[string]string{"a": m.Records[0].Key, "b": m.Records[1].Key})
	r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/identities/split", string(body), authed())
	if r.StatusCode != 200 {
		t.Fatalf("status %d", r.StatusCode)
	}
	var out struct {
		Identities []models.Identity `json:"identities"`
		Splits     []models.Split    `json:"splits"`
	}
	if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Identities) != 2 || len(out.Splits) != 1 || len(rep.Splits) != 1 {
		t.Fatalf("the two records are two people now: %+v", out)
	}
	// bad input and reset
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/identities/split", `{"a":"x","b":"x"}`, authed()); r.StatusCode != 400 {
		t.Errorf("same key twice: %d", r.StatusCode)
	}
	r = do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/identities/split", `{"reset":true}`, authed())
	if err := json.NewDecoder(r.Body).Decode(&out); err != nil || len(out.Identities) != 1 || len(out.Splits) != 0 {
		t.Errorf("reset restores the merge: %v %+v", err, out)
	}
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/identities/split", strings.Repeat("x", 10), authed()); r.StatusCode != 400 {
		t.Errorf("garbage body: %d", r.StatusCode)
	}
}
