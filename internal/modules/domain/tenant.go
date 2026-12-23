// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Microsoft's public sign-in discovery endpoints (seams for tests). Only the domain name is ever sent. No account is tested:
// the realm lookup uses a fixed neutral local part, and GetCredentialType (which tells whether a user exists) is never called.
var (
	msLoginBase    = "https://login.microsoftonline.com"
	msAutodiscover = "https://autodiscover-s.outlook.com/autodiscover/autodiscover.svc"
)

var guidRe = regexp.MustCompile(`(?i)/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/`)

// usesMicrosoft365 is true when the domain's mail records point at Exchange Online. Nothing is sent to Microsoft otherwise.
func usesMicrosoft365(ctx context.Context, domain string) bool {
	lctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if mx, err := dnsr.MX(lctx, domain); err == nil {
		for _, m := range mx {
			if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(m.Host, ".")), ".mail.protection.outlook.com") {
				return true
			}
		}
	}
	if txt, err := dnsr.TXT(lctx, domain); err == nil {
		for _, t := range txt {
			l := strings.ToLower(t)
			if strings.HasPrefix(l, "v=spf1") && strings.Contains(l, "spf.protection.outlook.com") {
				return true
			}
		}
	}
	return false
}

const federationSOAP = `<?xml version="1.0" encoding="utf-8"?>` +
	`<soap:Envelope xmlns:exm="http://schemas.microsoft.com/exchange/services/2006/messages" xmlns:ext="http://schemas.microsoft.com/exchange/services/2006/types" xmlns:a="http://www.w3.org/2005/08/addressing" xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema">` +
	`<soap:Header><a:Action soap:mustUnderstand="1">http://schemas.microsoft.com/exchange/2010/Autodiscover/Autodiscover/GetFederationInformation</a:Action>` +
	`<a:To soap:mustUnderstand="1">https://autodiscover-s.outlook.com/autodiscover/autodiscover.svc</a:To>` +
	`<a:ReplyTo><a:Address>http://www.w3.org/2005/08/addressing/anonymous</a:Address></a:ReplyTo></soap:Header>` +
	`<soap:Body><GetFederationInformationRequestMessage xmlns="http://schemas.microsoft.com/exchange/2010/Autodiscover"><Request><Domain>%s</Domain></Request></GetFederationInformationRequestMessage></soap:Body></soap:Envelope>`

var domainTag = regexp.MustCompile(`<(?:\w+:)?Domain>\s*([^<\s]+)\s*</(?:\w+:)?Domain>`)

// tenantDomains asks Exchange Online's public autodiscover service which domains belong to the same tenant. The envelope follows
// the public descriptions of GetFederationInformation; it was not recorded against a live tenant, so an answer that does not parse
// gives an empty list (never a guess).
func tenantDomains(ctx context.Context, c *httpx.Client, domain string) []string {
	body := strings.Replace(federationSOAP, "%s", html.EscapeString(domain), 1)
	resp, err := c.Do(ctx, httpx.Request{Method: "POST", URL: msAutodiscover, Body: body, Timeout: 20 * time.Second, MaxBody: 256 << 10, NoRetry: true,
		Headers: map[string]string{"Content-Type": "text/xml; charset=utf-8", "SOAPAction": `"http://schemas.microsoft.com/exchange/2010/Autodiscover/Autodiscover/GetFederationInformation"`, "User-Agent": "AutodiscoverClient"}})
	if err != nil || resp.StatusCode != 200 || strings.Contains(string(resp.Body), "Fault>") {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range domainTag.FindAllStringSubmatch(string(resp.Body), -1) {
		d := strings.ToLower(strings.Trim(m[1], "."))
		if hostRe.MatchString(d) && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// tenantJob reports the Microsoft 365 / Entra tenant of a domain (tenant ID, brand name, managed or federated, the sign-in host of a
// federation) and the other domains the same tenant lists. A tenant's domain list is the organisation's own declaration, so it is a
// strong relation; an MSP or a merged group can still put separate companies in one tenant, which the caveat says.
func tenantJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	if !usesMicrosoft365(ctx, domain) {
		return
	}
	d := map[string]string{"sent": "only the domain name, to Microsoft's public sign-in discovery endpoints (login.microsoftonline.com, autodiscover-s.outlook.com); no account was tested"}
	var tenantID string
	if resp, err := c.Do(ctx, httpx.Request{URL: msLoginBase + "/" + url.PathEscape(domain) + "/.well-known/openid-configuration", Timeout: 15 * time.Second, MaxBody: 64 << 10, NoRetry: true}); err == nil && resp.StatusCode == 200 {
		var oc struct {
			TokenEndpoint string `json:"token_endpoint"`
			Issuer        string `json:"issuer"`
			Region        string `json:"tenant_region_scope"`
			Cloud         string `json:"cloud_instance_name"`
		}
		if json.Unmarshal(resp.Body, &oc) == nil {
			if m := guidRe.FindStringSubmatch(oc.TokenEndpoint + " " + oc.Issuer); m != nil {
				tenantID = strings.ToLower(m[1])
				d["tenant ID"] = tenantID
			}
			if oc.Region != "" {
				d["tenant region"] = oc.Region
			}
			if oc.Cloud != "" {
				d["cloud"] = oc.Cloud
			}
		}
	}
	if resp, err := c.Do(ctx, httpx.Request{URL: msLoginBase + "/getuserrealm.srf?login=check@" + url.QueryEscape(domain) + "&xml=1", Timeout: 15 * time.Second, MaxBody: 64 << 10, NoRetry: true}); err == nil && resp.StatusCode == 200 {
		var ri struct {
			NameSpaceType string `xml:"NameSpaceType"`
			Brand         string `xml:"FederationBrandName"`
			AuthURL       string `xml:"AuthURL"`
		}
		if xml.Unmarshal(resp.Body, &ri) == nil && ri.NameSpaceType != "" && ri.NameSpaceType != "Unknown" {
			d["directory type"] = ri.NameSpaceType
			if ri.Brand != "" {
				d["tenant brand name"] = ri.Brand
			}
			if ri.AuthURL != "" {
				d["federation sign-in"] = ri.AuthURL
			}
		}
	}
	if len(d) == 1 {
		return // Microsoft answered nothing usable: say nothing rather than guess
	}
	self := registrable(domain)
	doms := tenantDomains(ctx, c, domain)
	var links []models.InfraLink
	var ents []models.Entity
	var onms, others []string
	for _, x := range doms {
		if strings.HasSuffix(x, ".onmicrosoft.com") {
			onms = append(onms, x)
			continue
		}
		if len(others) < 40 {
			others = append(others, x)
		}
	}
	key := tenantID
	if key == "" && len(onms) > 0 {
		key = onms[0]
	}
	for _, x := range others {
		reg := registrable(x)
		if reg == self || models.IsSharedPlatform(reg) {
			continue
		}
		links = append(links, models.InfraLink{A: self, B: reg, Kind: "same-tenant", Key: key, Weight: models.InfraKindWeight("same-tenant"),
			Sources: []string{"Microsoft 365 autodiscover (domain list of one tenant)"},
			Caveat:  "the tenant owner attached both domains to one directory; a managed-service provider or a merged group can hold separate companies in one tenant"})
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: x, Basis: "listed by the same Microsoft 365 tenant as " + domain})
	}
	if len(doms) > 0 {
		d["tenant domains"] = list(others, 40)
		d["domain count"] = itoa(len(doms))
	} else {
		d["tenant domains"] = "the autodiscover service returned no list"
	}
	if len(onms) > 0 {
		d["onmicrosoft.com name"] = strings.Join(onms, ", ")
	}
	f := fnd("Microsoft 365 tenant", "network", msLoginBase+"/"+domain+"/.well-known/openid-configuration", 0.9, d, ents...)
	models.EncodeInfraLinks(&f, links)
	emit(f)
}

func itoa(n int) string { return strconv.Itoa(n) }
