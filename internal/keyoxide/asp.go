// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keyoxide

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
)

// Ariadne Signature Profiles.
//
// A signature profile is Keyoxide's other way to hold claims: a small signed document (a JSON Web Signature) kept on an ASPE
// server and named by an address of the form aspe:DOMAIN:ID. The server publishes it at https://DOMAIN/.well-known/aspe/id/ID.
// Its claims are proven like a key's, except that the claimed account shows the aspe: address instead of a fingerprint.
// ARGUS reads the document's content and does not verify its signature: the two-way check on each claim is what counts.

// Profile is what a signature profile states.
type Profile struct {
	URI         string   // aspe:domain:id
	Name        string   // the display name its holder chose
	Email       string   // the address its holder chose to show (not verified by anyone)
	Description string   // free text
	Claims      []string // claim URIs
	Source      string   // the address it was read from
}

var aspeRe = regexp.MustCompile(`(?i)^aspe:([a-z0-9.-]+\.[a-z]{2,}):([a-z0-9]{8,64})$`)

// ParseASPE splits an aspe:DOMAIN:ID address; ok is false for anything else.
func ParseASPE(s string) (domain, id string, ok bool) {
	m := aspeRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", false
	}
	return strings.ToLower(m[1]), strings.ToUpper(m[2]), true
}

// ProfileURL is where the ASPE server of domain publishes profile id.
func ProfileURL(domain, id string) string { return "https://" + domain + "/.well-known/aspe/id/" + id }

// FetchProfile reads the signature profile at an aspe: address.
func FetchProfile(ctx context.Context, c *httpx.Client, aspe string) (Profile, error) {
	dom, id, ok := ParseASPE(aspe)
	if !ok {
		return Profile{}, errors.New("not an aspe: address")
	}
	u := ProfileURL(dom, id)
	resp, err := request(ctx, c, u, "application/asp+jwt, application/jose, text/plain")
	if err != nil {
		return Profile{}, err
	}
	if resp.StatusCode != 200 {
		return Profile{}, errors.New("the profile server answered HTTP " + itoa(resp.StatusCode))
	}
	p, err := DecodeProfile(strings.TrimSpace(string(resp.Body)))
	if err != nil {
		return Profile{}, err
	}
	p.URI, p.Source = "aspe:"+dom+":"+id, u
	return p, nil
}

// DecodeProfile reads the claims and the shown details from a profile's compact JWS (header.payload.signature).
func DecodeProfile(jws string) (Profile, error) {
	parts := strings.Split(jws, ".")
	if len(parts) != 3 {
		return Profile{}, errors.New("not a compact JWS")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return Profile{}, errors.New("the profile's payload is not base64url")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return Profile{}, errors.New("the profile's payload is not JSON")
	}
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(m["http://ariadne.id/"+k], &s)
		return strings.TrimSpace(s)
	}
	if t := str("type"); t != "" && t != "profile" {
		return Profile{}, errors.New("the document is not a profile (" + t + ")")
	}
	p := Profile{Name: str("name"), Email: str("email"), Description: str("description")}
	var claims []string
	_ = json.Unmarshal(m["http://ariadne.id/claims"], &claims)
	seen := map[string]bool{}
	for _, c := range claims {
		if c = strings.TrimSpace(c); c != "" && !seen[c] && len(p.Claims) < 40 {
			seen[c] = true
			p.Claims = append(p.Claims, c)
		}
	}
	return p, nil
}

var (
	keyoxideLinkRe = regexp.MustCompile(`(?i)https?://keyoxide\.org/(aspe:[a-z0-9.-]+:[a-z0-9]{8,64}|[0-9a-f]{40}|[0-9a-f]{64})\b`)
	bareASPERe     = regexp.MustCompile(`(?i)\baspe:[a-z0-9.-]+\.[a-z]{2,}:[a-z0-9]{8,64}\b`)
)

// Refs finds the Keyoxide profiles a text points to: keyoxide.org/<fingerprint>, keyoxide.org/aspe:… and bare aspe: addresses.
// A fingerprint comes back in upper case, an aspe: address as written.
func Refs(s string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		if _, _, ok := ParseASPE(v); ok {
			d, id, _ := ParseASPE(v)
			v = "aspe:" + d + ":" + id
		} else {
			v = strings.ToUpper(v)
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, m := range keyoxideLinkRe.FindAllStringSubmatch(s, -1) {
		v, _ := url.PathUnescape(m[1])
		add(v)
	}
	for _, m := range bareASPERe.FindAllString(s, -1) {
		add(m)
	}
	return out
}
