// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
)

type decOut struct {
	Decisions  []models.Decision `json:"decisions"`
	Splits     []models.Split    `json:"splits"`
	Identities []models.Identity `json:"identities"`
}

func TestDecisions(t *testing.T) {
	ts, srv := newTestServerWith(t)
	mk := func(src, plat, url string) models.Finding {
		return models.Finding{Module: "profilecard", Source: src, Status: models.StatusFound, Confidence: 0.7, URL: url,
			Record: &models.Record{Platform: plat, URL: url, Self: true, Websites: []string{"https://jroe.example/"}}}
	}
	rep := &models.Report{Target: models.Target{Username: "jroe"}, StartedAt: time.Now(),
		Findings: []models.Finding{mk("GitHub profile card", "GitHub", "https://github.com/jroe"), mk("Medium profile card", "Medium", "https://medium.com/@jroe")}}
	res := identity.ResolveFindings(rep.Findings, rep.Target, nil)
	rep.Identities = res.Identities
	if len(res.Identities) != 1 {
		t.Fatalf("setup: %+v", res.Identities)
	}
	sc := srv.mgr.restore(rep)
	m := res.Identities[0]
	url := ts.URL + "/api/scans/" + sc.ID + "/decisions"
	send := func(body string) (int, decOut) {
		r := do(t, "POST", url, body, authed())
		var o decOut
		_ = json.NewDecoder(r.Body).Decode(&o)
		return r.StatusCode, o
	}
	apart, _ := json.Marshal(map[string]any{"add": []models.Decision{{Kind: "merge", Ref: m.Records[0].Key, Ref2: m.Records[1].Key, Verdict: "apart"}}})
	code, o := send(string(apart))
	if code != 200 || len(o.Decisions) != 1 || len(o.Splits) != 1 || len(o.Identities) != 2 || o.Decisions[0].At.IsZero() {
		t.Fatalf("keep apart must record the decision, the split and re-resolve: %d %+v", code, o)
	}
	if len(rep.Decisions) != 1 || len(rep.Splits) != 1 {
		t.Fatalf("the report holds it: %+v", rep.Decisions)
	}
	// a verdict on another question is kept next to it; the same question is replaced
	code, o = send(`{"add":[{"kind":"account","ref":"github:jroe","verdict":"reject"}]}`)
	code2, o2 := send(`{"add":[{"kind":"account","ref":"github:jroe","verdict":"confirm"}]}`)
	if code != 200 || code2 != 200 || len(o2.Decisions) != 2 || o2.Decisions[1].Verdict != "confirm" || len(o2.Splits) != 1 || len(o2.Identities) != 2 {
		t.Fatalf("replace: %+v", o2)
	}
	// undo of the keep-apart removes the split and the two records merge again
	rm, _ := json.Marshal(map[string]any{"remove": []models.Decision{{Kind: "merge", Ref: m.Records[0].Key, Ref2: m.Records[1].Key}}})
	code, o = send(string(rm))
	if code != 200 || len(o.Splits) != 0 || len(o.Identities) != 1 || len(o.Decisions) != 1 {
		t.Fatalf("undo: %d %+v", code, o)
	}
	for _, bad := range []string{`{"add":[{"kind":"x","ref":"a","verdict":"confirm"}]}`, `{"add":[{"kind":"account","ref":"a","verdict":"maybe"}]}`,
		`{"add":[{"kind":"account","ref":"a","verdict":"apart"}]}`, `{"add":[{"kind":"lead","ref":"","verdict":"reject"}]}`, `nope`} {
		if code, _ := send(bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
}
