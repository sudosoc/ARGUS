// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package asn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestPeeringDBKeepsOnlyPublicRoleContacts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("asn") != "64500" {
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"name":"Example Net","website":"https://net.example","info_type":"NSP","policy_general":"Open","ix_count":3,"fac_count":2,"poc_set":[{"role":"NOC","visible":"Public","email":"noc@net.example"},{"role":"Policy","visible":"Users","email":"private@net.example"}]}]}`))
	}))
	defer srv.Close()
	old := peeringDBBase
	defer func() { peeringDBBase = old }()
	peeringDBBase = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	peeringDB(context.Background(), c, "AS64500", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Details["public role contacts"] != "NOC: noc@net.example" || got[0].Details["peering policy"] != "Open" {
		t.Fatalf("peeringdb: %+v", got)
	}
	got = nil
	peeringDB(context.Background(), c, "AS1", func(f models.Finding) { got = append(got, f) })
	if len(got) != 0 {
		t.Errorf("an unknown network produced a finding: %+v", got)
	}
}
