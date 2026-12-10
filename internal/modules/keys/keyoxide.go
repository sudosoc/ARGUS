// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keys

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/keyoxide"
	"github.com/sudosoc/argus/internal/models"
)

// maxProfiles is how many linked Keyoxide profiles are read per run.
const maxProfiles = 3

// vksBase is the key server asked for a key by its fingerprint; tests point it at a local server.
var vksBase = "https://keys.openpgp.org"

// KeyoxideEnricher reads the Keyoxide profiles the run found linked from the person's pages (keyoxide.org/<fingerprint>,
// keyoxide.org/aspe:…, or a bare aspe: address in a bio or a link list) and checks their claims the same way the key module
// checks the claims of a key it found for the address. It belongs to the keys collector and runs only when that collector ran.
// The key or profile is found on a page, not published for the address, so it is not tied to the person searched for: its
// proofs link the accounts it proves to each other, and are never strong leads on their own.
func KeyoxideEnricher() engine.Enricher {
	return engine.Enricher{Module: "keys", Run: enrichKeyoxide}
}

func enrichKeyoxide(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding)) {
	refs, where := keyoxideRefs(rep)
	for _, ref := range refs {
		if ctx.Err() != nil {
			return
		}
		if strings.HasPrefix(ref, "aspe:") {
			readProfile(ctx, c, ref, where[ref], emit)
			continue
		}
		readLinkedKey(ctx, c, ref, where[ref], emit)
	}
}

// keyoxideRefs lists the Keyoxide profiles the case links to (at most maxProfiles, in the order found) and where each was seen.
// Keys the key module already read for the address are left out: their claims are checked already.
func keyoxideRefs(rep *models.Report) ([]string, map[string]string) {
	known := map[string]bool{}
	for _, f := range rep.Findings {
		if f.Module == "keys" && f.Details["fingerprint"] != "" {
			known[strings.ToUpper(f.Details["fingerprint"])] = true
		}
	}
	var out []string
	where := map[string]string{}
	for _, f := range rep.Findings {
		if f.Status != models.StatusFound && f.Status != models.StatusUncertain || f.Category == "identity-proof" && f.Module == "keys" {
			continue
		}
		var texts []string
		texts = append(texts, f.URL)
		for _, k := range sortedKeys(f.Details) {
			texts = append(texts, f.Details[k])
		}
		for _, e := range f.Entities {
			texts = append(texts, e.Value)
		}
		if f.Record != nil {
			texts = append(texts, f.Record.Websites...)
			texts = append(texts, f.Record.Bio)
		}
		for _, t := range texts {
			for _, r := range keyoxide.Refs(t) {
				if known[r] || where[r] != "" || len(out) >= maxProfiles {
					continue
				}
				where[r] = f.Source
				out = append(out, r)
			}
		}
	}
	return out, where
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// readLinkedKey reads a key by its fingerprint (v4 keys only: the key server answers by v4 fingerprint) and checks its claims.
func readLinkedKey(ctx context.Context, c *httpx.Client, fpr, seenOn string, emit func(models.Finding)) {
	if len(fpr) != 40 {
		return
	}
	u := vksBase + "/vks/v1/by-fingerprint/" + url.PathEscape(fpr)
	k, ok := fetch(ctx, c, u)
	if !ok || !strings.EqualFold(k.Fingerprint, fpr) {
		return
	}
	lk := lookup{label: "keys.openpgp.org, by the fingerprint a Keyoxide link on " + seenOn + " names", url: u}
	kf := finding("", lk, k)
	kf.Source = "OpenPGP key linked from " + seenOn
	kf.Confidence = 0.6
	kf.Details["note"] = "a key a Keyoxide link on a page found in this run points to; the page may not be the person's own"
	claims := checkProofs(ctx, c, k)
	if len(claims) > 0 {
		kf.Details["keyoxide claims"] = keyoxide.Summary(claims)
	}
	emit(kf)
	h := keyoxide.Holder{Kind: "OpenPGP key", ID: k.Fingerprint, From: lk.label, Why: "linked from " + seenOn + ", not published for the address searched for"}
	for _, cl := range claims {
		emit(keyoxide.Finding(h, cl))
	}
}

// readProfile reads an Ariadne Signature Profile and checks its claims.
func readProfile(ctx context.Context, c *httpx.Client, aspe, seenOn string, emit func(models.Finding)) {
	p, err := keyoxide.FetchProfile(ctx, c, aspe)
	if err != nil {
		return
	}
	claims := keyoxide.CheckAll(ctx, c, p.Claims, p.URI)
	d := map[string]string{"profile": p.URI, "linked from": seenOn,
		"note": "a Keyoxide signature profile: what it states is its holder's word; each claim below says whether the claimed account confirms it"}
	if p.Name != "" {
		d["name shown"] = p.Name
	}
	if p.Description != "" {
		d["description"] = p.Description
	}
	if p.Email != "" {
		d["e-mail shown"] = p.Email
	}
	if len(claims) > 0 {
		d["keyoxide claims"] = keyoxide.Summary(claims)
	}
	emit(models.Finding{Source: "Keyoxide profile " + p.URI, Category: "pgp", URL: "https://keyoxide.org/" + p.URI, Status: models.StatusFound, Confidence: 0.5, Details: d})
	h := keyoxide.Holder{Kind: "signature profile", ID: p.URI, From: p.Source, Why: "linked from " + seenOn + ", not published for the address searched for"}
	for _, cl := range claims {
		emit(keyoxide.Finding(h, cl))
	}
}
