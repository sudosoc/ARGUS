// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package keys looks for the public OpenPGP key published for an e-mail
// address and reads who it belongs to: the names and other addresses on its
// user IDs, its fingerprint and when it was made. It asks the places a key is
// published on purpose: the domain's own Web Key Directory, keys.openpgp.org
// (verified addresses only) and, for Proton Mail addresses, Proton's key
// server. A key existing at all also proves the mailbox is real.
//
// A key may also carry Keyoxide identity claims (notations the key holder signed: "this account is mine"). Each claim is checked
// with one public request to the claimed account; one that shows the key back is a two-way proof (see internal/keyoxide). The
// enricher in keyoxide.go does the same for Keyoxide profiles the run found linked from the person's pages.
package keys

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/keyoxide"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/openpgp"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New returns the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "keys" }
func (s *Scanner) Description() string {
	return "public OpenPGP key of an e-mail address: names and addresses on it, fingerprint, creation date (WKD, keys.openpgp.org, Proton), and the Keyoxide identity claims it carries, checked both ways"
}
func (s *Scanner) CanRun(t models.Target) bool { return strings.Contains(t.Email, "@") }

var protonDomains = map[string]bool{"proton.me": true, "protonmail.com": true, "pm.me": true, "protonmail.ch": true, "proton.ch": true}

type lookup struct {
	label      string
	url        string
	unverified bool // anyone can upload a key with any address to this server
}

// lookups lists where to ask for email's key.
func lookups(email string) []lookup {
	local, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	if !ok || local == "" || domain == "" {
		return nil
	}
	h := openpgp.WKDHash(local)
	l := url.QueryEscape(local)
	out := []lookup{
		{label: "Web Key Directory (advanced)", url: "https://openpgpkey." + domain + "/.well-known/openpgpkey/" + domain + "/hu/" + h + "?l=" + l},
		{label: "Web Key Directory (direct)", url: "https://" + domain + "/.well-known/openpgpkey/hu/" + h + "?l=" + l},
		{label: "keys.openpgp.org", url: "https://keys.openpgp.org/vks/v1/by-email/" + url.PathEscape(email)},
	}
	out = append(out, lookup{label: "keyserver.ubuntu.com (unverified)", url: "https://keyserver.ubuntu.com/pks/lookup?op=get&options=mr&search=" + url.QueryEscape(email), unverified: true})
	if protonDomains[domain] {
		out = append(out, lookup{label: "Proton key server", url: "https://mail-api.proton.me/pks/lookup?op=get&search=" + url.QueryEscape(email)})
	}
	return out
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	email := strings.ToLower(strings.TrimSpace(t.Email))
	lks := lookups(email)
	got := make([]*openpgp.Key, len(lks)) // one slot per lookup: the result must not depend on which server answers first
	var wg sync.WaitGroup
	for i, lk := range lks {
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			if k, ok := fetch(ctx, d.HTTP, lk.url); ok {
				got[i] = k
			}
		}); err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Places that check the address come first, so the same key found at an unchecked key server is not reported as unverified.
	seen := map[string]bool{} // fingerprint: the same key is often served by several places
	for _, unverified := range []bool{false, true} {
		for i, lk := range lks {
			k := got[i]
			if k == nil {
				continue
			}
			if !lk.unverified && !namesAddress(k, email) {
				// a site-wide key served for every address names someone else: nothing ties it to this address
				lk.unverified = true
				lk.label += ", key names other addresses"
			}
			if lk.unverified != unverified {
				continue
			}
			key := k.Fingerprint + k.Created.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			kf := finding(email, lk, k)
			claims := checkProofs(ctx, d.HTTP, k)
			if len(claims) > 0 {
				kf.Details["keyoxide claims"] = keyoxide.Summary(claims)
			}
			emit(kf)
			h := holder(lk, k)
			for _, cl := range claims {
				emit(keyoxide.Finding(h, cl))
			}
		}
	}
	return ctx.Err()
}

// namesAddress reports whether one of the key's user IDs carries the address.
func namesAddress(k *openpgp.Key, email string) bool {
	for _, u := range k.UserIDs {
		if strings.EqualFold(openpgp.ParseUserID(u).Email, email) {
			return true
		}
	}
	return false
}

// checkProofs checks the Keyoxide identity claims the key holder wrote into the key (proof@ariadne.id notations).
func checkProofs(ctx context.Context, c *httpx.Client, k *openpgp.Key) []keyoxide.Claim {
	uris := k.Proofs()
	if len(uris) == 0 || k.Fingerprint == "" {
		return nil
	}
	return keyoxide.CheckAll(ctx, c, uris, keyoxide.Token(k.Fingerprint))
}

// holder describes the key as the maker of its claims: a key from a directory that checks the address is tied to the person
// searched for; one from a key server anyone can upload to is not.
func holder(lk lookup, k *openpgp.Key) keyoxide.Holder {
	h := keyoxide.Holder{Kind: "OpenPGP key", ID: k.Fingerprint, From: lk.label, Bound: !lk.unverified, Why: "published for the address by " + lk.label}
	if lk.unverified {
		h.Why = "from a key server that does not check who uploads a key for an address"
	}
	return h
}

func fetch(ctx context.Context, c *httpx.Client, u string) (*openpgp.Key, bool) {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second, MaxBody: 1 << 20,
		Headers: map[string]string{"Accept": "application/pgp-keys, */*"}})
	if err != nil || resp.StatusCode != 200 || len(resp.Body) < 20 {
		return nil, false
	}
	bin, err := openpgp.Dearmor(resp.Body)
	if err != nil {
		return nil, false
	}
	k, err := openpgp.Parse(bin)
	if err != nil {
		return nil, false
	}
	return k, true
}

func finding(email string, lk lookup, k *openpgp.Key) models.Finding {
	d := map[string]string{
		"published via": lk.label, "algorithm": k.Algorithm,
		"created":     k.Created.Format("2006-01-02"),
		"fingerprint": k.Fingerprint,
		"note":        "a published key shows the mailbox is real and who the owner says they are; user IDs are self-declared",
	}
	var ents []models.Entity
	var ids []string
	for _, uid := range k.UserIDs {
		id := openpgp.ParseUserID(uid)
		ids = append(ids, util.Clip(uid, 120))
		if id.Name != "" {
			ents = append(ents, models.Entity{Type: models.EntName, Value: id.Name})
		}
		if id.Email != "" && id.Email != email {
			ents = append(ents, models.Entity{Type: models.EntEmail, Value: id.Email})
		}
	}
	if len(ids) > 0 {
		d["user ids"] = strings.Join(util.ClipList(ids, 8), "; ")
	}
	if k.Fingerprint != "" {
		d["key page"] = "https://keys.openpgp.org/search?q=" + k.Fingerprint
	}
	conf := 0.9
	if lk.unverified {
		conf = 0.5
		d["note"] = "this key server does not check that the uploader owns the address: anyone can publish a key with any name and address, so treat the names as claims"
		// nothing on an unchecked key is tied to the address's owner
		for i := range ents {
			ents[i].Strong, ents[i].Basis = false, ""
		}
	}
	return models.Finding{Source: "OpenPGP key (" + lk.label + ")", Category: "pgp", URL: lk.url, Status: models.StatusFound, Confidence: conf, Details: d, Entities: ents}
}
