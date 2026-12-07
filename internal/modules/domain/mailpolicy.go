// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// Replaceable in tests.
var (
	lookupTXT = func(ctx context.Context, name string) []string {
		r, _ := net.DefaultResolver.LookupTXT(ctx, name)
		return r
	}
	lookupSRV = func(ctx context.Context, service, proto, domain string) []string {
		_, recs, err := net.DefaultResolver.LookupSRV(ctx, service, proto, domain)
		if err != nil {
			return nil
		}
		var out []string
		for _, r := range recs {
			h := strings.TrimSuffix(r.Target, ".")
			if h != "" {
				out = append(out, h)
			}
		}
		return out
	}
	dohBase     = "https://dns.google/resolve"
	mtaSTSBase  = func(domain string) string { return "https://mta-sts." + domain }
	srvServices = []struct{ svc, proto, what string }{
		{"autodiscover", "tcp", "Exchange autodiscover"}, {"submission", "tcp", "mail submission"}, {"imaps", "tcp", "IMAP over TLS"},
		{"sip", "tcp", "SIP voice"}, {"sipfederationtls", "tcp", "Teams / Skype federation"}, {"xmpp-client", "tcp", "XMPP chat"},
		{"matrix", "tcp", "Matrix"}, {"caldavs", "tcp", "CalDAV calendar"}, {"carddavs", "tcp", "CardDAV contacts"},
	}
)

// mailPolicyJob reads the mail-policy records a domain publishes (BIMI, MTA-STS, TLS-RPT), the service records that
// name the hosts it runs (SRV) and its certificate-authority policy (CAA). Six to twenty lookups, one small page.
func mailPolicyJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	d := map[string]string{}
	var ents []models.Entity
	txt := func(name, prefix string) string {
		lctx, cancel := lookupCtx(ctx)
		defer cancel()
		for _, t := range lookupTXT(lctx, name) {
			if strings.HasPrefix(strings.ToLower(t), prefix) {
				return t
			}
		}
		return ""
	}
	if v := txt("default._bimi."+domain, "v=bimi1"); v != "" {
		util.Put(d, "BIMI", v)
		for _, p := range strings.Split(v, ";") {
			if k, val, ok := strings.Cut(strings.TrimSpace(p), "="); ok && (k == "l" || k == "a") && strings.HasPrefix(val, "http") {
				ents = append(ents, models.Entity{Type: models.EntURL, Value: val})
			}
		}
	}
	if v := txt("_mta-sts."+domain, "v=stsv1"); v != "" {
		util.Put(d, "MTA-STS", v)
		var pol struct{ Body string }
		resp, err := c.Do(ctx, httpx.Request{URL: mtaSTSBase(domain) + "/.well-known/mta-sts.txt", Timeout: 10 * time.Second, MaxBody: 16 << 10})
		if err == nil && resp.StatusCode == 200 {
			pol.Body = string(resp.Body)
			var mx []string
			for _, ln := range strings.Split(pol.Body, "\n") {
				k, val, ok := strings.Cut(strings.TrimSpace(ln), ":")
				val = strings.TrimSpace(val)
				switch {
				case ok && strings.EqualFold(k, "mode"):
					d["MTA-STS mode"] = val
				case ok && strings.EqualFold(k, "mx"):
					mx = append(mx, val)
				}
			}
			util.Put(d, "MTA-STS mail hosts", list(mx, 8))
		}
	}
	if v := txt("_smtp._tls."+domain, "v=tlsrptv1"); v != "" {
		util.Put(d, "TLS-RPT", v)
		for _, p := range strings.Split(v, ";") {
			if k, val, ok := strings.Cut(strings.TrimSpace(p), "="); ok && k == "rua" {
				for _, a := range strings.Split(val, ",") {
					a = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(a), "mailto:"))
					if strings.Contains(a, "@") {
						ents = append(ents, models.Entity{Type: models.EntEmail, Value: a})
					}
				}
			}
		}
	}
	var srv []string
	for _, s := range srvServices {
		if ctx.Err() != nil {
			return
		}
		lctx, cancel := lookupCtx(ctx)
		hosts := lookupSRV(lctx, s.svc, s.proto, domain)
		cancel()
		if len(hosts) > 0 {
			sort.Strings(hosts)
			srv = append(srv, s.what+": "+list(hosts, 3))
		}
	}
	util.Put(d, "Service records (SRV)", strings.Join(srv, "; "))
	if caa := caaRecords(ctx, c, domain); len(caa) > 0 {
		util.Put(d, "CAA (who may issue certificates)", strings.Join(caa, "; "))
	}
	if len(d) > 0 {
		emit(fnd("Mail policy, service records and CAA", "dns", "", 0.9, d, ents...))
	}
}

// caaRecords asks a public DNS-over-HTTPS resolver (the Go resolver cannot read CAA). The domain name is sent to that resolver.
func caaRecords(ctx context.Context, c *httpx.Client, domain string) []string {
	resp, err := c.Do(ctx, httpx.Request{URL: dohBase + "?type=CAA&name=" + url.QueryEscape(domain), Timeout: 10 * time.Second, MaxBody: 64 << 10, Headers: map[string]string{"Accept": "application/dns-json"}})
	if err != nil || resp.StatusCode != 200 {
		return nil
	}
	var doc struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if json.Unmarshal(resp.Body, &doc) != nil {
		return nil
	}
	var out []string
	for _, a := range doc.Answer {
		if a.Type == 257 && a.Data != "" {
			out = append(out, a.Data)
		}
	}
	sort.Strings(out)
	return out
}
