// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestUsernameToolJSONBecomesTypedFindings(t *testing.T) {
	out := "banner line\n" + `{"results":[{"name":"GitHub","url":"https://github.com/bob","status":"FOUND"},
	{"name":"Nope","url":"https://nope.example/bob","status":"NOT FOUND"},{"name":"Bad","url":"javascript:alert(1)"}]}`
	got := parseUsernameJSON("blackbird", Inputs{Username: "bob"}, out)
	if len(got) != 1 || got[0].URL != "https://github.com/bob" {
		t.Fatalf("got %+v", got)
	}
	f := got[0]
	if f.Details["tool"] != "blackbird" || f.Details["output shape"] == "" || len(f.Entities) != 1 || f.Entities[0].Type != models.EntURL {
		t.Errorf("not typed or not labelled: %+v", f)
	}
	if parseUsernameJSON("x", Inputs{}, "not json") != nil {
		t.Error("garbage must give nothing")
	}
}

func TestSpiderFootEventsBecomeEntities(t *testing.T) {
	e := spiderFootEntities("EMAILADDR", []string{"a@example.org"})
	if len(e) != 1 || e[0].Type != models.EntEmail {
		t.Errorf("%+v", e)
	}
	u := spiderFootEntities("SOCIAL_MEDIA", []string{"GitHub (Category: x)<SFURL>https://github.com/bob</SFURL>", "no url"})
	if len(u) != 1 || u[0].Value != "https://github.com/bob" {
		t.Errorf("%+v", u)
	}
	if spiderFootEntities("RAW_RIR_DATA", []string{"x"}) != nil {
		t.Error("unknown kinds stay text")
	}
}

func TestProvenanceIsAddedWithoutOverwriting(t *testing.T) {
	f := withProvenance(models.Finding{Details: map[string]string{"tool": "mine"}}, "sherlock", "sherlock bob")
	if f.Details["tool"] != "mine" || f.Details["command"] != "sherlock bob" {
		t.Errorf("%v", f.Details)
	}
}
