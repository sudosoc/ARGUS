// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package ens reads the Ethereum Name Service and Farcaster for an Ethereum address or an .eth name the operator typed.
//
// ENS is read straight from the ENS registry contract on Ethereum mainnet through a public JSON-RPC node (eth_call only:
// nothing is signed or sent on chain). For an address it finds the primary name (the reverse record) and keeps it only as
// the address's own when the name resolves back to the same address, as the ENS documentation asks. For a name it reads
// the address and the public text records (url, X/Twitter, GitHub, e-mail, avatar, description). Text records are set by
// whoever controls the name, so what they state is the owner's own word: a lead, not a proof.
//
// Farcaster is read from a public Farcaster node's HTTP API (read-only, no key): the account that uses the .eth name as its
// username, or whose custody address is the wallet, with its profile and follower counts, and whether the account itself
// lists the wallet as a verified address (a signature only the wallet's owner can make).
package ens

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/sha3"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// Endpoints. Both are free, keyless and documented; the operator may point them at a node of their own.
var (
	// RPCURL is an Ethereum mainnet JSON-RPC endpoint (PublicNode, https://ethereum-rpc.publicnode.com). ARGUS_ETH_RPC overrides it.
	RPCURL = envOr("ARGUS_ETH_RPC", "https://ethereum-rpc.publicnode.com")
	// HubURL is a Farcaster node's HTTP API (Pinata's public hub). ARGUS_FARCASTER_HUB overrides it.
	HubURL = envOr("ARGUS_FARCASTER_HUB", "https://hub.pinata.cloud")
)

// Registry is the ENS registry on Ethereum mainnet (docs.ens.domains, "Deployments").
const Registry = "0x00000000000C2E074eC69A0dFb2997BA6C7d2e1e"

// Function selectors (the first four bytes of the Keccak-256 of each signature; checked in the tests).
const (
	selResolver = "0178b8bf" // resolver(bytes32)
	selAddr     = "3b3b57de" // addr(bytes32)
	selName     = "691f3431" // name(bytes32)
	selText     = "59d1d43c" // text(bytes32,string)
)

// textKeys are the text records read, in order, with the label each is shown under.
var textKeys = []struct{ key, label string }{
	{"url", "website"}, {"com.twitter", "X / Twitter"}, {"twitter", "X / Twitter"}, {"com.github", "GitHub"}, {"github", "GitHub"},
	{"email", "e-mail"}, {"avatar", "avatar"}, {"description", "description"},
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New builds the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "ens" }
func (s *Scanner) Description() string {
	return "ENS name, address and text records of an Ethereum address or .eth name, and its public Farcaster account"
}

var (
	ethRe  = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	nameRe = regexp.MustCompile(`^(?:[a-z0-9_-]+\.)+eth$`)
)

// IsName reports whether s is an .eth name this reader can hash (lower-case letters, digits, hyphens and underscores; names
// with other characters need ENSIP-15 normalisation, which is not done here).
func IsName(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if !nameRe.MatchString(s) || len(s) > 255 {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if l == "" {
			return false
		}
	}
	return true
}

// inputs returns the address and the .eth names the target carries.
func inputs(t models.Target) (addr string, names []string) {
	w := strings.TrimSpace(t.Wallet)
	if ethRe.MatchString(w) {
		addr = strings.ToLower(w)
	}
	for _, v := range []string{w, t.Username, t.Alias} {
		v = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v), "@"))
		if IsName(v) && !contains(names, v) {
			names = append(names, v)
		}
	}
	return
}

func (s *Scanner) CanRun(t models.Target) bool {
	a, n := inputs(t)
	return a != "" || len(n) > 0
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	addr, names := inputs(t)
	r := &reader{c: d.HTTP}
	done := map[string]bool{}
	if addr != "" {
		name, verified := r.lookupAddress(ctx, addr, emit)
		if name != "" && verified && !done[name] {
			done[name] = true
			r.lookupName(ctx, name, addr, true, emit)
		}
		if ctx.Err() == nil {
			farcaster(ctx, d.HTTP, addr, name, verified, emit)
		}
	}
	for _, n := range names {
		if done[n] || ctx.Err() != nil {
			continue
		}
		done[n] = true
		a := r.lookupName(ctx, n, "", true, emit)
		if ctx.Err() == nil {
			farcaster(ctx, d.HTTP, a, n, true, emit) // the operator typed the name
		}
	}
	return ctx.Err()
}

// ---------------------------------------------------------------- ENS

// Namehash is the ENS name hash (EIP-137) of a normalised name.
func Namehash(name string) [32]byte {
	var node [32]byte
	if name == "" {
		return node
	}
	labels := strings.Split(name, ".")
	for i := len(labels) - 1; i >= 0; i-- {
		lh := keccak256([]byte(labels[i]))
		node = keccak256(append(node[:], lh[:]...))
	}
	return node
}

// keccak256 is Ethereum's hash (the original Keccak padding, not SHA3-256).
func keccak256(b []byte) [32]byte {
	h := sha3.NewLegacyKeccak256()
	h.Write(b)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

type reader struct {
	c     *httpx.Client
	calls int
	err   string // the first failure, in words
}

// maxCalls bounds the eth_call requests of one run of the module.
const maxCalls = 40

// call runs one read-only eth_call and returns the returned bytes (nil when the call reverted, returned nothing or failed).
func (r *reader) call(ctx context.Context, to, data string) []byte {
	if r.calls >= maxCalls || ctx.Err() != nil {
		return nil
	}
	r.calls++
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": r.calls, "method": "eth_call", "params": []any{map[string]string{"to": to, "data": "0x" + data}, "latest"}})
	resp, err := r.c.Do(ctx, httpx.Request{Method: "POST", URL: RPCURL, Body: string(body), Timeout: 15 * time.Second, MaxBody: 256 << 10,
		Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		r.fail("the Ethereum node could not be reached: " + err.Error())
		return nil
	}
	if resp.StatusCode != 200 {
		r.fail(fmt.Sprintf("the Ethereum node answered HTTP %d", resp.StatusCode))
		return nil
	}
	var out struct {
		Result string `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(resp.Body, &out) != nil {
		r.fail("the Ethereum node's answer was not JSON-RPC")
		return nil
	}
	if out.Error != nil {
		if out.Error.Code == 3 || strings.Contains(strings.ToLower(out.Error.Message), "revert") {
			return nil // an execution revert: the resolver does not support this record
		}
		r.fail("the Ethereum node refused the request: " + clip(out.Error.Message, 120)) // rate limit, overload: not a fact about the name
		return nil
	}
	if len(out.Result) < 2 {
		return nil
	}
	b, err := hex.DecodeString(strings.TrimPrefix(out.Result, "0x"))
	if err != nil {
		return nil
	}
	return b
}

func (r *reader) fail(s string) {
	if r.err == "" {
		r.err = s
	}
}

// word returns the 32-byte ABI word of a node.
func word(node [32]byte) string { return hex.EncodeToString(node[:]) }

// decodeAddress reads an address returned in one ABI word ("" for none or the zero address).
func decodeAddress(b []byte) string {
	if len(b) < 32 {
		return ""
	}
	a := b[12:32]
	for _, x := range a {
		if x != 0 {
			return "0x" + hex.EncodeToString(a)
		}
	}
	return ""
}

// decodeString reads a dynamic ABI string (offset, length, bytes), at most 4096 bytes.
func decodeString(b []byte) string {
	if len(b) < 64 {
		return ""
	}
	off := new(big.Int).SetBytes(b[:32])
	if !off.IsInt64() || off.Int64() < 0 || off.Int64()+32 > int64(len(b)) {
		return ""
	}
	o := int(off.Int64())
	n := new(big.Int).SetBytes(b[o : o+32])
	if !n.IsInt64() || n.Int64() < 0 || n.Int64() > 4096 || int64(o+32)+n.Int64() > int64(len(b)) {
		return ""
	}
	return strings.ToValidUTF8(string(b[o+32:o+32+int(n.Int64())]), "")
}

// encodeText builds the call data of text(node, key).
func encodeText(node [32]byte, key string) string {
	pad := func(n int) string { return fmt.Sprintf("%064x", n) }
	k := hex.EncodeToString([]byte(key))
	for len(k)%64 != 0 {
		k += "0"
	}
	return selText + word(node) + pad(64) + pad(len(key)) + k
}

func (r *reader) resolver(ctx context.Context, node [32]byte) string {
	return decodeAddress(r.call(ctx, Registry, selResolver+word(node)))
}

// lookupAddress finds the primary name of an address and whether it resolves back to the address.
func (r *reader) lookupAddress(ctx context.Context, addr string, emit func(models.Finding)) (string, bool) {
	rnode := Namehash(strings.TrimPrefix(addr, "0x") + ".addr.reverse")
	src := "ENS primary name of " + short(addr)
	d := map[string]string{"address": addr, "read from": "the ENS registry on Ethereum mainnet (" + Registry + ") through " + host(RPCURL)}
	res := r.resolver(ctx, rnode)
	if res == "" {
		if r.err != "" {
			emit(models.Finding{Source: src, Category: "crypto", Status: models.StatusError, Details: map[string]string{"error": r.err}})
			return "", false
		}
		d["note"] = "the address has set no primary ENS name (no reverse resolver)"
		emit(models.Finding{Source: src, Category: "crypto", Status: models.StatusNotFound, Details: d})
		return "", false
	}
	name := strings.ToLower(strings.TrimSpace(decodeString(r.call(ctx, res, selName+word(rnode)))))
	if r.err != "" {
		emit(models.Finding{Source: src, Category: "crypto", Status: models.StatusError, Details: map[string]string{"error": r.err}})
		return "", false
	}
	if name == "" {
		d["note"] = "the reverse resolver holds no name for the address"
		emit(models.Finding{Source: src, Category: "crypto", Status: models.StatusNotFound, Details: d})
		return "", false
	}
	d["primary name"] = name
	fwd := ""
	if fres := r.resolver(ctx, Namehash(name)); fres != "" {
		fwd = decodeAddress(r.call(ctx, fres, selAddr+word(Namehash(name))))
	}
	if r.err != "" { // the forward check could not be made: the name is neither confirmed nor refuted
		d["check"] = "the forward check could not be made: " + r.err
		emit(models.Finding{Source: src, Category: "crypto", URL: "https://app.ens.domains/" + url.PathEscape(name), Status: models.StatusError, Details: d})
		return name, false
	}
	verified := strings.EqualFold(fwd, addr)
	f := models.Finding{Source: src, Category: "crypto", URL: "https://app.ens.domains/" + url.PathEscape(name), Details: d}
	if verified {
		f.Status, f.Confidence = models.StatusFound, 0.9
		d["check"] = "the name resolves back to this address, so the address's owner chose it as their name"
	} else {
		f.Status, f.Confidence = models.StatusUncertain, 0.4
		d["check"] = "the name does not resolve back to this address (it resolves to " + orNone(fwd) + "): anyone can claim any name in a reverse record, so it is not the address's name"
	}
	emit(f)
	return name, verified
}

// lookupName reads a name's address and text records. want is an address the name is expected to resolve to ("" for none);
// owned says the operator typed the name or the typed address chose it, so its records are the owner's own statements.
func (r *reader) lookupName(ctx context.Context, name, want string, owned bool, emit func(models.Finding)) string {
	node := Namehash(name)
	src := "ENS name " + name
	page := "https://app.ens.domains/" + url.PathEscape(name)
	res := r.resolver(ctx, node)
	if res == "" {
		if r.err != "" {
			emit(models.Finding{Source: src, Category: "crypto", Status: models.StatusError, Details: map[string]string{"error": r.err}})
			return ""
		}
		emit(models.Finding{Source: src, Category: "crypto", URL: page, Status: models.StatusNotFound,
			Details: map[string]string{"name": name, "note": "the ENS registry has no resolver for this name: it is not registered, has expired, or uses an off-chain resolver this reader does not follow"}})
		return ""
	}
	addr := decodeAddress(r.call(ctx, res, selAddr+word(node)))
	d := map[string]string{"name": name, "resolver": res, "read from": "the ENS registry on Ethereum mainnet through " + host(RPCURL)}
	if addr != "" {
		d["address"] = addr
	}
	recs := map[string]string{}
	for _, tk := range textKeys {
		if _, ok := recs[tk.label]; ok {
			continue // com.twitter wins over twitter, com.github over github
		}
		if v := strings.TrimSpace(decodeString(r.call(ctx, res, encodeText(node, tk.key)))); v != "" {
			recs[tk.label] = v
			d["text record "+tk.key] = clip(v, 400)
		}
	}
	if r.err != "" {
		d["gap"] = "some records could not be read: " + r.err
	}
	d["about text records"] = "set by whoever controls the name: the owner's own statements, not checked by anyone"
	if want != "" && addr != "" && !strings.EqualFold(want, addr) {
		owned = false
		d["note"] = "the name resolves to " + addr + ", not to " + want
	}
	basis := ""
	if owned {
		basis = "ENS text record of " + name + ", set by the name's owner"
	}
	rec := &models.Record{Platform: "ENS", URL: page, Self: true, Usernames: []string{"ens:" + name}, NameKind: "profile"}
	if addr != "" {
		rec.IDs = map[string]string{"ethereum address": strings.ToLower(addr)}
	}
	var ents []models.Entity
	strong := func(typ, v string) models.Entity {
		return models.Entity{Type: typ, Value: v, Strong: owned, Basis: basis}
	}
	if u := recs["website"]; u != "" {
		if dom, ok := intel.NormalizeDomain(u); ok && !strings.HasSuffix(dom, ".eth") {
			ents = append(ents, strong(models.EntDomain, dom))
			rec.Websites = append(rec.Websites, httpsOf(u))
		}
	}
	if h := handleOf(recs["X / Twitter"], []string{"twitter.com", "x.com"}, xRe); h != "" {
		ents = append(ents, strong(models.EntUsername, h))
		rec.Websites = append(rec.Websites, "https://x.com/"+h)
		d["X / Twitter"] = "@" + h
	}
	if h := handleOf(recs["GitHub"], []string{"github.com"}, ghRe); h != "" {
		ents = append(ents, strong(models.EntUsername, h))
		rec.Websites = append(rec.Websites, "https://github.com/"+h)
		d["GitHub"] = h
	}
	if e := strings.ToLower(recs["e-mail"]); strings.Contains(e, "@") && !strings.ContainsAny(e, " <>") {
		ents = append(ents, strong(models.EntEmail, e))
		rec.Emails = append(rec.Emails, e)
	}
	if a := recs["avatar"]; strings.HasPrefix(a, "https://") {
		ents = append(ents, models.Entity{Type: models.EntImage, Value: a})
		rec.Photo = a
	} else if a != "" {
		d["avatar note"] = "the avatar record points at an NFT or a non-web address; it is shown, not fetched"
	}
	if v := recs["description"]; v != "" {
		rec.Bio = v
	}
	f := models.Finding{Source: src, Category: "crypto", URL: page, Status: models.StatusFound, Confidence: 0.9, Details: d, Entities: ents, Record: rec}
	if !owned {
		f.Confidence = 0.5
	}
	emit(f)
	return addr
}

var (
	xRe  = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	ghRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
)

// handleOf reads a handle from a text record that holds "@name", "name" or a profile address on one of hosts.
func handleOf(v string, hosts []string, valid *regexp.Regexp) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if strings.Contains(v, "/") {
		u, err := url.Parse(httpsOf(v))
		if err != nil {
			return ""
		}
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if !contains(hosts, h) {
			return ""
		}
		v = strings.Split(strings.Trim(u.Path, "/"), "/")[0]
	}
	v = strings.TrimPrefix(v, "@")
	if !valid.MatchString(v) {
		return ""
	}
	return v
}

func httpsOf(u string) string {
	if strings.Contains(u, "://") {
		return u
	}
	return "https://" + u
}

func host(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func short(a string) string {
	if len(a) > 12 {
		return a[:6] + "…" + a[len(a)-4:]
	}
	return a
}

func orNone(s string) string {
	if s == "" {
		return "no address"
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
