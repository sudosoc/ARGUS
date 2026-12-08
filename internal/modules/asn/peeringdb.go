// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package asn

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// peeringDBBase is where PeeringDB is read; tests point it at a local server.
var peeringDBBase = "https://www.peeringdb.com"

// peeringDB reads the operator's own network record (name, website, policy, public role contacts). Only contacts PeeringDB marks
// Public without sign-in are returned by the API; they are the network's role addresses (NOC, abuse), which the operator chose to publish.
func peeringDB(ctx context.Context, c *httpx.Client, asn string, emit func(models.Finding)) {
	num := strings.TrimPrefix(strings.ToUpper(asn), "AS")
	if _, err := strconv.Atoi(num); err != nil {
		return
	}
	resp, err := c.Do(ctx, httpx.Request{URL: peeringDBBase + "/api/net?depth=2&asn=" + num, Timeout: 20 * time.Second, MaxBody: 512 << 10,
		Headers: map[string]string{"Accept": "application/json"}})
	if err != nil || resp.StatusCode != 200 {
		return
	}
	var r struct {
		Data []struct {
			Name     string `json:"name"`
			AKA      string `json:"aka"`
			Website  string `json:"website"`
			InfoType string `json:"info_type"`
			Policy   string `json:"policy_general"`
			IRRASSet string `json:"irr_as_set"`
			Status   string `json:"status"`
			Created  string `json:"created"`
			IXCount  int    `json:"ix_count"`
			FacCount int    `json:"fac_count"`
			POCSet   []struct {
				Role    string `json:"role"`
				Visible string `json:"visible"`
				Email   string `json:"email"`
				URL     string `json:"url"`
			} `json:"poc_set"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &r) != nil || len(r.Data) == 0 {
		return
	}
	n := r.Data[0]
	d := map[string]string{"network name": n.Name, "ix presence": strconv.Itoa(n.IXCount), "facilities": strconv.Itoa(n.FacCount)}
	util.Put(d, "also known as", n.AKA)
	util.Put(d, "website", n.Website)
	util.Put(d, "type", n.InfoType)
	util.Put(d, "peering policy", n.Policy)
	util.Put(d, "IRR as-set", n.IRRASSet)
	util.Put(d, "record created", n.Created)
	var ents []models.Entity
	var roles []string
	for _, p := range n.POCSet {
		if !strings.EqualFold(p.Visible, "Public") {
			continue
		}
		if strings.Contains(p.Email, "@") {
			roles = append(roles, p.Role+": "+p.Email)
			ents = append(ents, models.Entity{Type: models.EntEmail, Value: strings.ToLower(p.Email)})
		}
	}
	util.Put(d, "public role contacts", strings.Join(roles, "; "))
	if strings.HasPrefix(n.Website, "http") {
		ents = append(ents, models.Entity{Type: models.EntURL, Value: n.Website})
	}
	emit(models.Finding{Source: "AS" + num + " PeeringDB record", Category: "network", URL: "https://www.peeringdb.com/asn/" + num, Status: models.StatusFound, Confidence: 0.9, Details: d, Entities: ents})
}
