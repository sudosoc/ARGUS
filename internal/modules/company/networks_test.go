// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package company

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestNetworksStrictMatchOnly(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"data":[
{"asn":64500,"name":"Example Networks Ltd","aka":"","website":"https://www.example-net.test/","info_type":"NSP","info_prefixes4":120,"info_prefixes6":20},
{"asn":64501,"name":"Example","aka":"","website":"https://example.test","info_type":"Content","info_prefixes4":4,"info_prefixes6":1},
{"asn":64502,"name":"Totally Unrelated Example Hosting","info_prefixes4":9}
]}`))
	}))
	defer srv.Close()
	old := peeringDBBase
	peeringDBBase = srv.URL
	defer func() { peeringDBBase = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	name := "Example Networks Limited"
	networks(context.Background(), c, name, nameTokens(name), func(f models.Finding) { got = append(got, f) })
	if !strings.Contains(asked, "name__contains=Example+Networks+Limited") {
		t.Errorf("query %q", asked)
	}
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	f := got[0]
	if !strings.Contains(f.Details["networks"], "AS64500") || strings.Contains(f.Details["networks"], "AS64501") || strings.Contains(f.Details["networks"], "AS64502") {
		t.Fatalf("only AS64500 matches strictly: %q", f.Details["networks"])
	}
	if !strings.Contains(f.Details["name only partly matches (not related)"], "AS64502") {
		t.Errorf("candidates: %+v", f.Details)
	}
	var ls []models.InfraLink
	if err := json.Unmarshal([]byte(f.Details[models.DetailInfraLinks]), &ls); err != nil || len(ls) != 1 || ls[0].B != "AS64500" || ls[0].Weight != 0.5 {
		t.Fatalf("links %v %+v", err, ls)
	}
	if len(f.Entities) != 1 || f.Entities[0].Value != "example-net.test" || f.Entities[0].Strong || f.Entities[0].Basis != "" {
		t.Errorf("website lead: %+v", f.Entities)
	}
}

func TestNetworksSingleWordNameNeverRelates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"asn":1,"name":"Acme Global Carrier"},{"asn":2,"name":"Acme Telecom"}]}`))
	}))
	defer srv.Close()
	old := peeringDBBase
	peeringDBBase = srv.URL
	defer func() { peeringDBBase = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	networks(context.Background(), c, "Acme", nameTokens("Acme"), func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["networks"] != "" || got[0].Details[models.DetailInfraLinks] != "" || got[0].Confidence > 0.3 {
		t.Fatalf("a one-word name must not produce a relation: %+v", got)
	}
}
