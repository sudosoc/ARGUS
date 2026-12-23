// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package idproofs

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
)

// AT protocol (Bluesky) handles that are domain names. The owner of a domain proves which account is theirs by publishing the
// account's DID in a DNS TXT record `_atproto.<domain>` ("did=did:plc:…") or at `https://<domain>/.well-known/atproto-did`.
// The proof is two-way when the network's own profile service then reports the same handle for that DID (the account side
// agrees). Only public DNS-over-HTTPS and two HTTPS reads are made; the profile is not read when the account asks not to be
// shown to people who are not signed in.

var (
	dohBase    = "https://dns.google/resolve"
	bskyAPI    = "https://public.api.bsky.app"
	maxDomains = 3
)

// atprotoDomains lists the domains worth asking about, each with whether the operator typed it as the target's own (a typed domain
// or a handle that is a domain) rather than it being the domain of an e-mail address, which the person may merely use.
func atprotoDomains(t models.Target) (list []string, typed map[string]bool) {
	typed = map[string]bool{}
	add := func(raw string, own bool) {
		raw = strings.TrimPrefix(strings.TrimSpace(raw), "@")
		if strings.ContainsAny(raw, "@ /") {
			return
		}
		d, ok := intel.NormalizeDomain(raw)
		if !ok || !strings.Contains(d, ".") {
			return
		}
		if _, seen := typed[d]; !seen {
			list = append(list, d)
		}
		typed[d] = typed[d] || own
	}
	add(t.Domain, true)
	for _, u := range t.Usernames() {
		add(u, true)
	}
	if _, dom, ok := strings.Cut(strings.ToLower(strings.TrimSpace(t.Email)), "@"); ok && !intel.IsFreeMail(dom) && !intel.IsDisposable(dom) {
		add(dom, false)
	}
	if len(list) > maxDomains {
		list = list[:maxDomains]
	}
	return list, typed
}

func atprotoDID(ctx context.Context, c *httpx.Client, domain string) (dnsDID, httpsDID string) {
	var doh struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if get(ctx, c, dohBase+"?type=TXT&name="+url.QueryEscape("_atproto."+domain), &doh) {
		for _, a := range doh.Answer {
			if a.Type != 16 {
				continue
			}
			if v := strings.TrimSpace(strings.Trim(a.Data, `" `)); strings.HasPrefix(v, "did=did:") {
				dnsDID = strings.TrimPrefix(v, "did=")
				break
			}
		}
	}
	resp, err := c.Do(ctx, httpx.Request{URL: baseFor(domain) + "/.well-known/atproto-did", Timeout: 10 * time.Second, MaxBody: 4 << 10})
	if err == nil && resp.StatusCode == 200 {
		if v := strings.TrimSpace(string(resp.Body)); strings.HasPrefix(v, "did:") && !strings.ContainsAny(v, " \n<") {
			httpsDID = v
		}
	}
	return
}

func atprotoJob(ctx context.Context, c *httpx.Client, domain string, own bool, emit func(models.Finding)) {
	dnsDID, httpsDID := atprotoDID(ctx, c, domain)
	did := dnsDID
	if did == "" {
		did = httpsDID
	}
	if did == "" {
		return
	}
	d := map[string]string{"domain": domain, "DID": did}
	if dnsDID != "" {
		d["DNS TXT _atproto"] = dnsDID
	}
	if httpsDID != "" {
		d["well-known atproto-did"] = httpsDID
	}
	if dnsDID != "" && httpsDID != "" && dnsDID != httpsDID {
		d["conflict"] = "the DNS record and the web file name different accounts; neither is taken as the proof"
		emit(models.Finding{Source: "AT protocol handle " + domain, Category: "identity-proof", Status: models.StatusFound, Confidence: 0.3,
			URL: "https://bsky.app/profile/" + url.PathEscape(domain), Details: d})
		return
	}
	var prof struct {
		Handle      string `json:"handle"`
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
		CreatedAt   string `json:"createdAt"`
		Labels      []struct {
			Val string `json:"val"`
		} `json:"labels"`
	}
	if get(ctx, c, bskyAPI+"/xrpc/app.bsky.actor.getProfile?actor="+url.QueryEscape(did), &prof) {
		for _, l := range prof.Labels {
			if l.Val == "!no-unauthenticated" { // the account asked not to be shown to visitors who are not signed in: honoured, nothing is reported
				return
			}
		}
	}
	f := models.Finding{Source: "AT protocol handle " + domain, Category: "identity-proof", Status: models.StatusFound, URL: "https://bsky.app/profile/" + url.PathEscape(domain), Details: d}
	if strings.EqualFold(prof.Handle, domain) {
		d["verification"] = "two-way: the domain publishes this account's DID and the account reports this domain as its handle"
		if prof.DisplayName != "" {
			d["display name"] = prof.DisplayName
		}
		if prof.Description != "" {
			d["bio"] = prof.Description
		}
		if prof.CreatedAt != "" {
			d["created"] = prof.CreatedAt
		}
		f.Confidence = 0.9
		basis := "the domain's own DNS/web file names this Bluesky account and the account reports the domain as its handle"
		f.Entities = []models.Entity{{Type: models.EntUsername, Value: domain, Strong: own, Basis: basis}}
		if !own {
			d["note"] = "this domain is only the domain of the typed e-mail address: it shows the domain's owner has this account, not that the address's owner is the same person"
		}
	} else {
		f.Confidence = 0.5
		d["verification"] = "one-way: the domain names this DID, but the network does not confirm the handle (the account may have changed its handle or the profile could not be read)"
	}
	emit(f)
}
