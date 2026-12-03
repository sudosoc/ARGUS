// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package company

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"

	"github.com/sudosoc/argus/internal/models"
)

func cand(host string, strong bool) models.Finding {
	return models.Finding{Source: "Possible website: " + host, Confidence: 0.75, Details: map[string]string{"verification": "ok"},
		Entities: []models.Entity{{Type: models.EntDomain, Value: host, Strong: strong}}}
}

func TestSlugs(t *testing.T) {
	got := slugs("Acme Widgets, Inc.")
	if len(got) != 2 || got[0] != "acmewidgets" || got[1] != "acme-widgets" {
		t.Fatalf("%v", got)
	}
}

func TestPickBestKeepsOnlyOneStrong(t *testing.T) {
	out := pickBest([]models.Finding{cand("acme.io", true), cand("acme.org", true), cand("acme.dev", false)}, "")
	strong := 0
	for _, f := range out {
		if f.Entities[0].Strong {
			strong++
			if f.Entities[0].Value != "acme.org" {
				t.Errorf("preferred TLD should win, got %s", f.Entities[0].Value)
			}
		}
	}
	if strong != 1 {
		t.Fatalf("want exactly one strong candidate, got %d", strong)
	}
}

func TestPickBestPrefersKnownDomain(t *testing.T) {
	out := pickBest([]models.Finding{cand("acme.com", true), cand("acme.io", true)}, "acme.io")
	for _, f := range out {
		if f.Entities[0].Strong != (f.Entities[0].Value == "acme.io") {
			t.Fatalf("operator's own domain must win: %+v", f.Entities[0])
		}
	}
}

func TestGLEIFOwnershipReadsParentsAndChildren(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/direct-parent"):
			fmt.Fprint(w, `{"data":{"attributes":{"lei":"P1","entity":{"legalName":{"name":"Acme Holdings plc"}}}}}`)
		case strings.HasSuffix(r.URL.Path, "/direct-children"):
			fmt.Fprint(w, `{"data":[{"attributes":{"lei":"C1","entity":{"legalName":{"name":"Acme Widgets GmbH"}}}},{"attributes":{"lei":"C2","entity":{"legalName":{"name":"Acme Widgets SA"}}}}]}`)
		default:
			w.WriteHeader(404) // no ultimate parent reported
		}
	}))
	defer srv.Close()
	old := gleifBase
	gleifBase = srv.URL
	defer func() { gleifBase = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	gleifOwnership(context.Background(), c, "L1", "Acme Ltd", func(f models.Finding) { got = append(got, f) })
	if len(got) != 2 || got[0].Details["names"] != "Acme Holdings plc" || !strings.Contains(got[1].Details["names"], "Acme Widgets SA") || got[1].Entities[0].Type != models.EntOrg {
		t.Fatalf("%+v", got)
	}
}
