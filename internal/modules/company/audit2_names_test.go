// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package company

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestGLEIFMatchesHyphenAccentAndShortNames(t *testing.T) {
	cases := []struct{ typed, legal string }{
		{"Coca-Cola", "THE COCA-COLA COMPANY"},
		{"THE COCA-COLA COMPANY", "THE COCA-COLA COMPANY"},
		{"Société Générale", "SOCIETE GENERALE"},
		{"Société Générale", "Société Générale"},
		{"L'Oréal", "L'OREAL"},
		{"H&M", "H&M Hennes & Mauritz AB"},
		{"3M", "3M COMPANY"},
	}
	for _, c := range cases {
		c := c
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"meta":{"pagination":{"total":1}},"data":[{"attributes":{"lei":"L1","entity":{"legalName":{"name":%q},"status":"ACTIVE"}}}]}`, c.legal)
		}))
		old := gleifBase
		gleifBase = srv.URL
		hc, _ := httpx.New(httpx.Options{Retries: 0})
		var got []models.Finding
		gleif(context.Background(), hc, c.typed, nameTokens(c.typed), func(f models.Finding) { got = append(got, f) })
		gleifBase = old
		srv.Close()
		ok := false
		for _, f := range got {
			if f.Details["legal name"] == c.legal {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%q did not match %q: %+v", c.typed, c.legal, got)
		}
	}
}

func TestGLEIFStillRejectsUnrelatedNames(t *testing.T) {
	if nameMatches("PEPSICO INC", nameTokens("Coca-Cola")) || nameMatches("MMM Holdings", nameTokens("H&M")) {
		t.Error("unrelated legal name matched")
	}
}

func TestSlugsFoldAccents(t *testing.T) {
	got := slugs("Société Générale")
	if len(got) == 0 || got[0] != "societegenerale" {
		t.Errorf("%v", got)
	}
}
