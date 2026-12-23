// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package company

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// peeringDBBase is where PeeringDB is read; tests point it at a local server.
var peeringDBBase = "https://www.peeringdb.com"

// stripLegal removes legal-form words ("Example Ltd" -> "example").
func stripLegal(name string) string {
	var keep []string
	for _, w := range strings.Fields(fold(name)) {
		w = nonAlnum.ReplaceAllString(w, "")
		if w != "" && !legalSuffix[w] {
			keep = append(keep, w)
		}
	}
	return strings.Join(keep, "")
}

// networkMatch grades how well a network's registered name matches the typed company: "exact" (same name without legal form),
// "tokens" (every word of a name with two or more words appears) or "" (not a match; a single common word matches hundreds).
func networkMatch(typed string, tokens []string, names ...string) string {
	want := stripLegal(typed)
	for _, n := range names {
		if n == "" {
			continue
		}
		if want != "" && stripLegal(n) == want {
			return "exact"
		}
	}
	if len(tokens) >= 2 {
		for _, n := range names {
			if n != "" && nameMatches(n, tokens) {
				return "tokens"
			}
		}
	}
	return ""
}

// networks looks the company name up in PeeringDB's public network list and reports the autonomous systems registered under it. The
// match is strict; looser hits are listed as candidates only, with no relation, because a short name matches many unrelated networks.
func networks(ctx context.Context, c *httpx.Client, name string, tokens []string, emit func(models.Finding)) {
	resp, err := c.Do(ctx, httpx.Request{URL: peeringDBBase + "/api/net?limit=25&name__contains=" + url.QueryEscape(strings.TrimSpace(name)), Timeout: 20 * time.Second, MaxBody: 512 << 10,
		Headers: map[string]string{"Accept": "application/json"}})
	if err != nil || resp.StatusCode != 200 {
		return
	}
	var r struct {
		Data []struct {
			ASN      int    `json:"asn"`
			Name     string `json:"name"`
			AKA      string `json:"aka"`
			Website  string `json:"website"`
			InfoType string `json:"info_type"`
			Prefix4  int    `json:"info_prefixes4"`
			Prefix6  int    `json:"info_prefixes6"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &r) != nil || len(r.Data) == 0 {
		return
	}
	sort.Slice(r.Data, func(i, j int) bool { return r.Data[i].ASN < r.Data[j].ASN })
	var lines, cands []string
	var links []models.InfraLink
	var ents []models.Entity
	seenSite := map[string]bool{}
	for _, n := range r.Data {
		if n.ASN <= 0 {
			continue
		}
		asn := "AS" + strconv.Itoa(n.ASN)
		grade := networkMatch(name, tokens, n.Name, n.AKA)
		desc := fmt.Sprintf("%s %s", asn, n.Name)
		if n.InfoType != "" {
			desc += " (" + n.InfoType + ")"
		}
		if grade == "" {
			cands = append(cands, desc)
			continue
		}
		if n.Website != "" {
			desc += ", website " + n.Website
		}
		desc += fmt.Sprintf(", announces %d IPv4 / %d IPv6 prefixes (as the network declares)", n.Prefix4, n.Prefix6)
		lines = append(lines, desc+" — name match: "+grade)
		w := models.InfraKindWeight("company-network")
		if grade == "tokens" {
			w = 0.35
		}
		links = append(links, models.InfraLink{A: name, B: asn, Kind: "company-network", Key: asn, Weight: w, Sources: []string{"PeeringDB"},
			Caveat: "a network's registered name can match a different company of the same name; check the website and country"})
		if n.Website != "" {
			if u, err := url.Parse(n.Website); err == nil && u.Hostname() != "" && !seenSite[u.Hostname()] {
				seenSite[u.Hostname()] = true
				ents = append(ents, models.Entity{Type: models.EntDomain, Value: strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")})
			}
		}
	}
	if len(lines) == 0 && len(cands) == 0 {
		return
	}
	d := map[string]string{"sent": "the company name to PeeringDB's public network search"}
	if len(lines) > 0 {
		d["networks"] = strings.Join(lines, " | ")
		d["next step"] = "run the asn collector on a listed AS number (-asn) to see its prefixes, peers and contacts"
	}
	if len(cands) > 0 {
		d["name only partly matches (not related)"] = list(cands, 8)
	}
	conf := 0.6
	if len(lines) == 0 {
		conf = 0.2
		d["note"] = "no network is registered under exactly this name; the partly matching ones are listed for reading only"
	}
	f := fnd("Networks under this company name", "network", "https://www.peeringdb.com/", conf, d, ents...)
	models.EncodeInfraLinks(&f, links)
	emit(f)
}

func list(items []string, max int) string {
	if len(items) > max {
		return strings.Join(items[:max], ", ") + " … (+" + strconv.Itoa(len(items)-max) + " more)"
	}
	return strings.Join(items, ", ")
}
