// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package idproofs reads the identity statements a domain publishes on purpose about an address on it: WebFinger
// (the fediverse and OpenID discovery document: the profile and account pages the domain's owner linked to the address)
// Nostr NIP-05 (the public key the address is bound to) and the AT protocol handle proof (_atproto TXT / atproto-did, checked against the network's profile). Both are plain public files at well-known paths of the
// address's own domain; nothing is signed in to and nothing is sent anywhere else. Free mail providers are skipped:
// they do not publish such files for their users.
package idproofs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New returns the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "idproofs" }
func (s *Scanner) Description() string {
	return "identity statements published by the domain of an address: WebFinger profile links, the Nostr NIP-05 public key and Bluesky (AT protocol) handle proofs"
}

// addresses lists the user@domain forms in the target worth asking about: the e-mail and a typed name@server handle, on a domain of their own.
func addresses(t models.Target) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range append([]string{t.Email}, t.Usernames()...) {
		a = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(a), "@"))
		local, dom, ok := strings.Cut(a, "@")
		if !ok || local == "" || !strings.Contains(dom, ".") || strings.ContainsAny(a, " /") || intel.IsFreeMail(dom) || intel.IsDisposable(dom) || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

func (s *Scanner) CanRun(t models.Target) bool {
	doms, _ := atprotoDomains(t)
	return len(addresses(t)) > 0 || strings.Contains(t.Email, "@") || len(doms) > 0
}

// baseFor is where a domain's well-known files live; tests point it at a local server.
var baseFor = func(domain string) string { return "https://" + domain }

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var wg sync.WaitGroup
	for _, a := range addresses(t) {
		for _, job := range []func(context.Context, *httpx.Client, string, func(models.Finding)){webFinger, nip05} {
			wg.Add(1)
			err := d.Pool.Submit(ctx, func() { defer wg.Done(); job(ctx, d.HTTP, a, emit) })
			if err != nil {
				wg.Done()
				break
			}
		}
	}
	if e := strings.ToLower(strings.TrimSpace(t.Email)); strings.Contains(e, "@") { // Libravatar answers for any address, free mail included
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() { defer wg.Done(); libravatar(ctx, d.HTTP, e, emit) }); err != nil {
			wg.Done()
		}
	}
	doms, own := atprotoDomains(t)
	for _, dom := range doms {
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() { defer wg.Done(); atprotoJob(ctx, d.HTTP, dom, own[dom], emit) }); err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	return ctx.Err()
}

func get(ctx context.Context, c *httpx.Client, u string, out any) bool {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 15 * time.Second, MaxBody: 256 << 10, Headers: map[string]string{"Accept": "application/jrd+json, application/json"}})
	return err == nil && resp.StatusCode == 200 && json.Unmarshal(resp.Body, out) == nil
}

func webFinger(ctx context.Context, c *httpx.Client, addr string, emit func(models.Finding)) {
	_, dom, _ := strings.Cut(addr, "@")
	var doc struct {
		Subject string   `json:"subject"`
		Aliases []string `json:"aliases"`
		Links   []struct {
			Rel  string `json:"rel"`
			Href string `json:"href"`
			Type string `json:"type"`
		} `json:"links"`
	}
	if !get(ctx, c, baseFor(dom)+"/.well-known/webfinger?resource="+url.QueryEscape("acct:"+addr), &doc) {
		return
	}
	if doc.Subject != "" && !strings.EqualFold(strings.TrimPrefix(doc.Subject, "acct:"), addr) {
		return // an answer about another subject is not about this address
	}
	var lines []string
	var ents []models.Entity
	for _, l := range doc.Links {
		if l.Href == "" || !strings.HasPrefix(l.Href, "http") {
			continue
		}
		lines = append(lines, l.Rel+" → "+l.Href)
		if strings.Contains(l.Rel, "profile-page") || l.Rel == "self" {
			ents = append(ents, models.Entity{Type: models.EntURL, Value: l.Href})
		}
	}
	for _, al := range doc.Aliases {
		if strings.HasPrefix(al, "http") {
			ents = append(ents, models.Entity{Type: models.EntURL, Value: al})
		}
	}
	if len(lines) == 0 && len(doc.Aliases) == 0 {
		return
	}
	emit(models.Finding{Source: "WebFinger " + addr, Category: "identity-proof", Status: models.StatusFound, Confidence: 0.85, URL: baseFor(dom) + "/.well-known/webfinger",
		Details: map[string]string{"address": addr, "links": strings.Join(lines, "; "), "aliases": strings.Join(doc.Aliases, "; "),
			"note": "published by the domain's own server: the owner of " + dom + " states these pages belong to this address"}, Entities: ents})
}

func nip05(ctx context.Context, c *httpx.Client, addr string, emit func(models.Finding)) {
	local, dom, _ := strings.Cut(addr, "@")
	var doc struct {
		Names  map[string]string   `json:"names"`
		Relays map[string][]string `json:"relays"`
	}
	if !get(ctx, c, baseFor(dom)+"/.well-known/nostr.json?name="+url.QueryEscape(local), &doc) {
		return
	}
	key := doc.Names[local]
	if key == "" {
		return
	}
	d := map[string]string{"address": addr, "public key (hex)": key, "note": "a Nostr NIP-05 statement: the domain binds this address to this public key"}
	if rs := doc.Relays[key]; len(rs) > 0 {
		d["relays"] = strings.Join(rs, ", ")
	}
	emit(models.Finding{Source: "Nostr NIP-05 " + addr, Category: "identity-proof", Status: models.StatusFound, Confidence: 0.9, URL: baseFor(dom) + "/.well-known/nostr.json", Details: d})
}

// libravatarBase is the public Libravatar service; tests point it at a local server.
var libravatarBase = "https://seccdn.libravatar.org"

// libravatar asks whether an avatar is registered for the address (the SHA-256 of the lower-cased address is sent, not the address).
// An avatar existing for the hash says the address is registered with the service, not who owns it.
func libravatar(ctx context.Context, c *httpx.Client, email string, emit func(models.Finding)) {
	sum := sha256.Sum256([]byte(email))
	h := hex.EncodeToString(sum[:])
	resp, err := c.Do(ctx, httpx.Request{URL: libravatarBase + "/avatar/" + h + "?d=404&s=200", Timeout: 12 * time.Second, MaxBody: 64 << 10})
	if err != nil || resp.StatusCode != 200 || len(resp.Body) == 0 {
		return
	}
	emit(models.Finding{Source: "Libravatar", Category: "identity-proof", Status: models.StatusFound, Confidence: 0.6, URL: libravatarBase + "/avatar/" + h,
		Details:  map[string]string{"address": email, "note": "an avatar is registered with Libravatar for this address (looked up by the SHA-256 of the address)", "avatar": libravatarBase + "/avatar/" + h + "?s=400"},
		Entities: []models.Entity{{Type: models.EntImage, Value: libravatarBase + "/avatar/" + h + "?s=400&d=404"}}})
}
