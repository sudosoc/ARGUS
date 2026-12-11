// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package keyoxide reads Keyoxide identity claims and checks them. A claim is a statement the holder of a key (or of an Ariadne
// Signature Profile) makes: "this account, page or domain is mine", written as a URI (https://github.com/…, dns:example.org?type=TXT,
// https://fosstodon.org/@name …). The claim is one half of a proof. The other half is the claimed account saying the same thing
// back: its profile, a field only its owner can edit, or a DNS TXT record shows the key's fingerprint ("openpgp4fpr:…") or the
// profile's address ("aspe:…"). When both halves are there the proof is two-way, and it is the owner's own statement.
//
// Every check is one plain public GET (or one DNS lookup): no sign-in, no key, no signed request. A claim that cannot be checked
// that way (chat networks, sites that need an account, a server that only answers signed requests) is kept as a claim.
package keyoxide

import (
	"context"
	"encoding/json"
	"html"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

// Proof states, from strongest to weakest.
const (
	Verified  = "verified"  // a field only the account's owner can edit shows the key: a two-way proof
	Shown     = "shown"     // the claimed page shows the key, but who wrote it there was not checked
	NotShown  = "not shown" // the claimed account was read and does not show the key
	Unchecked = "unchecked" // the claim could not be checked with a public request
)

// Claim is one identity claim and what checking it showed.
type Claim struct {
	URI      string // as stated by the key or profile holder
	Service  string // GitHub, GitLab, Codeberg, Forgejo, Hacker News, Lobsters, DEV, Fediverse, DNS, Web…
	Handle   string // the claimed account's handle (name@host on servers that are not one site); empty for DNS and web pages
	Domain   string // the claimed domain (DNS claims)
	Profile  string // the claimed account's public page
	Platform string // platform name for the account record ("" when the claim is not an account)
	Status   string // Verified, Shown, NotShown, Unchecked
	How      string // what was read and what it showed, in words
	Checked  string // the address (or DNS name) that was read
}

// Two reports whether the claim is a checked two-way proof.
func (c Claim) Two() bool { return c.Status == Verified }

// Replaceable in tests.
var (
	// Rewrite maps every address this package reads (tests send them to a local server).
	Rewrite = func(u string) string { return u }
	// LookupTXT reads the TXT records of a name.
	LookupTXT = func(ctx context.Context, name string) ([]string, error) {
		return net.DefaultResolver.LookupTXT(ctx, name)
	}
)

// Token returns what a claimed account must show to prove a key: openpgp4fpr:FINGERPRINT (any case). The bare fingerprint is
// also accepted on its own (Shows).
func Token(fpr string) string { return "openpgp4fpr:" + strings.ToLower(fpr) }

var (
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	hashedRe = regexp.MustCompile(`\$argon2(id|i|d)\$|\$2[aby]\$\d\d\$`)
)

// text turns HTML or plain text into lower-case text with no tags or line breaks.
func text(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Shows reports whether s states proof: the proof string (openpgp4fpr:… or aspe:…), or, for a key, the bare fingerprint as a
// word of its own (with or without the usual spaces every four characters).
func Shows(s, proof string) bool {
	t := text(s)
	p := strings.ToLower(proof)
	if p == "" {
		return false
	}
	if strings.Contains(t, p) || strings.Contains(strings.ReplaceAll(t, " ", ""), p) {
		return true
	}
	fpr, ok := strings.CutPrefix(p, "openpgp4fpr:")
	if !ok || len(fpr) < 32 {
		return false
	}
	flat := strings.ReplaceAll(t, " ", "")
	for i := strings.Index(flat, fpr); i >= 0; {
		before, after := i == 0 || !isHex(flat[i-1]), i+len(fpr) == len(flat) || !isHex(flat[i+len(fpr)])
		if before && after {
			return true
		}
		j := strings.Index(flat[i+1:], fpr)
		if j < 0 {
			break
		}
		i += j + 1
	}
	return false
}

func isHex(b byte) bool { return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' }

// hashed reports whether s holds a hashed proof (argon2 or bcrypt), which cannot be checked with the standard library.
func hashed(s string) bool { return hashedRe.MatchString(s) }

// Check checks one claim against the proof string the claimed account must show (Token(fingerprint) for a key, the aspe: URI
// for a signature profile).
func Check(ctx context.Context, c *httpx.Client, uri, proof string) Claim {
	cl := Parse(uri)
	if cl.Status != "" { // the URI said it cannot be checked
		return cl
	}
	switch cl.Service {
	case "DNS":
		checkDNS(ctx, &cl, proof)
	case "GitHub":
		checkGitHub(ctx, c, &cl, proof)
	case "GitLab":
		checkGitLab(ctx, c, &cl, proof)
	case "Codeberg", "Forgejo":
		checkForgejo(ctx, c, &cl, proof)
	case "Hacker News":
		checkJSONField(ctx, c, &cl, proof, "https://hacker-news.firebaseio.com/v0/user/"+url.PathEscape(cl.Handle)+".json", "about", "id")
	case "Lobsters":
		checkJSONField(ctx, c, &cl, proof, "https://lobste.rs/u/"+url.PathEscape(cl.Handle)+".json", "about", "username")
	case "DEV":
		checkDEV(ctx, c, &cl, proof)
	case "Fediverse":
		if !checkActor(ctx, c, &cl, proof) { // /@name is also a path on sites that are not fediverse servers: read it as a page
			cl = Claim{URI: cl.URI, Service: "Web", Profile: cl.Profile}
			checkPage(ctx, c, &cl, proof)
		}
	default:
		checkPage(ctx, c, &cl, proof)
	}
	if cl.Status == "" {
		cl.Status = Unchecked
	}
	return cl
}

// Parse names the service a claim URI points to and the account it claims, without reading anything. Claims that no plain
// public request can check come back with Status Unchecked and the reason.
func Parse(uri string) Claim {
	cl := Claim{URI: strings.TrimSpace(uri)}
	low := strings.ToLower(cl.URI)
	if rest, ok := strings.CutPrefix(low, "dns:"); ok {
		dom, _, _ := strings.Cut(rest, "?")
		dom = strings.TrimSuffix(strings.Trim(dom, "/"), ".")
		cl.Service, cl.Domain = "DNS", dom
		if dom == "" || !strings.Contains(dom, ".") || strings.ContainsAny(dom, " /@") {
			cl.Status, cl.How = Unchecked, "not a domain name"
		}
		return cl
	}
	for _, p := range []struct{ prefix, service string }{{"xmpp:", "XMPP"}, {"matrix:", "Matrix"}, {"irc://", "IRC"}, {"ircs://", "IRC"}, {"aspe:", "Keyoxide profile"}} {
		if strings.HasPrefix(low, p.prefix) {
			cl.Service, cl.Status, cl.How = p.service, Unchecked, "a "+p.service+" claim cannot be checked with a public web request"
			return cl
		}
	}
	u, err := url.Parse(cl.URI)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil {
		cl.Service, cl.Status, cl.How = "unknown", Unchecked, "not a web address or a claim type ARGUS knows"
		return cl
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	cl.Profile = cl.URI
	switch {
	case host == "gist.github.com" && len(parts) == 2:
		cl.Service, cl.Platform, cl.Handle, cl.Profile = "GitHub", "GitHub", parts[0], "https://github.com/"+parts[0]
	case host == "github.com" && len(parts) == 1:
		cl.Service, cl.Platform, cl.Handle = "GitHub", "GitHub", parts[0]
	case len(parts) == 2 && parts[1] == "gitlab_proof":
		cl.Service, cl.Platform, cl.Handle, cl.Profile = "GitLab", "GitLab", parts[0], u.Scheme+"://"+u.Host+"/"+parts[0]
		if host != "gitlab.com" {
			cl.Handle += "@" + host
		}
	case len(parts) == 2 && (parts[1] == "gitea_proof" || parts[1] == "forgejo_proof"):
		cl.Service, cl.Platform, cl.Handle, cl.Profile = "Forgejo", "Forgejo", parts[0]+"@"+host, u.Scheme+"://"+u.Host+"/"+parts[0]
		if host == "codeberg.org" {
			cl.Service, cl.Platform, cl.Handle = "Codeberg", "Codeberg", parts[0]
		}
	case host == "news.ycombinator.com" && u.Query().Get("id") != "":
		cl.Service, cl.Platform, cl.Handle = "Hacker News", "Hacker News", u.Query().Get("id")
	case host == "lobste.rs" && len(parts) == 2 && (parts[0] == "u" || parts[0] == "~"):
		cl.Service, cl.Platform, cl.Handle = "Lobsters", "Lobsters", parts[1]
	case host == "dev.to" && len(parts) == 2:
		cl.Service, cl.Platform, cl.Handle, cl.Profile = "DEV", "DEV", parts[0], "https://dev.to/"+parts[0]
	case host == "twitter.com" || host == "x.com" || host == "t.me" || host == "telegram.me" || host == "discord.com" || host == "keybase.io" ||
		host == "reddit.com" || host == "old.reddit.com" || host == "instagram.com" || host == "facebook.com" || host == "linkedin.com":
		cl.Service, cl.Status, cl.How = host, Unchecked, host+" is not checked: it shows profiles only to signed-in visitors, or its proofs are not read with a plain public request"
	case len(parts) == 1 && strings.HasPrefix(parts[0], "@") && len(parts[0]) > 1,
		len(parts) == 2 && (parts[0] == "users" || parts[0] == "u" || parts[0] == "accounts" || parts[0] == "a" || parts[0] == "c") && parts[1] != "":
		name := strings.TrimPrefix(parts[len(parts)-1], "@")
		name, _, _ = strings.Cut(name, "@") // a remote account shown on another server is still name@its-own-server
		cl.Service, cl.Platform, cl.Handle = "Fediverse", "Fediverse", name+"@"+host
	default:
		cl.Service = "Web"
	}
	return cl
}

// request reads one address: public hosts only (the claim comes from a key or a profile, so it is not the operator's typing).
func request(ctx context.Context, c *httpx.Client, raw, accept string) (*httpx.Response, error) {
	u := Rewrite(raw)
	if err := media.CheckURL(ctx, u); err != nil {
		return nil, err
	}
	return c.Do(ctx, httpx.Request{URL: u, Timeout: 15 * time.Second, MaxBody: 1 << 20, PublicOnly: true, NoRetry: true,
		Headers: map[string]string{"Accept": accept}})
}

func getJSON(ctx context.Context, c *httpx.Client, cl *Claim, u, accept string, out any) bool {
	cl.Checked = u
	resp, err := request(ctx, c, u, accept)
	switch {
	case err != nil:
		cl.Status, cl.How = Unchecked, "could not be read: "+firstLine(err.Error())
		return false
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		cl.Status, cl.How = Unchecked, "the server refused a request without signing in (HTTP "+itoa(resp.StatusCode)+"); not checked"
		return false
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		cl.Status, cl.How = NotShown, "the claimed account or proof page does not exist (HTTP "+itoa(resp.StatusCode)+")"
		return false
	case resp.StatusCode != 200:
		cl.Status, cl.How = Unchecked, "the server answered HTTP "+itoa(resp.StatusCode)+"; not checked"
		return false
	}
	if json.Unmarshal(resp.Body, out) != nil {
		cl.Status, cl.How = Unchecked, "the answer was not the expected JSON; not checked"
		return false
	}
	return true
}

// judge sets the outcome from the owner-editable text that was read.
func judge(cl *Claim, field, where, proof string) {
	switch {
	case Shows(field, proof):
		cl.Status, cl.How = Verified, where+" shows the proof ("+proof+")"
	case hashed(field):
		cl.Status, cl.How = Unchecked, where+" holds a hashed proof (argon2 or bcrypt), which ARGUS does not compute"
	default:
		cl.Status, cl.How = NotShown, where+" was read and does not show the proof"
	}
}

func checkDNS(ctx context.Context, cl *Claim, proof string) {
	cl.Checked = cl.Domain + " TXT"
	lctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	recs, err := LookupTXT(lctx, cl.Domain)
	if err != nil && len(recs) == 0 {
		var de *net.DNSError
		if e, ok := err.(*net.DNSError); ok {
			de = e
		}
		if de != nil && de.IsNotFound {
			cl.Status, cl.How = NotShown, "the domain has no TXT records"
			return
		}
		cl.Status, cl.How = Unchecked, "the DNS lookup failed: "+firstLine(err.Error())
		return
	}
	judge(cl, strings.Join(recs, " | "), "a TXT record of "+cl.Domain, proof)
	if cl.Status == NotShown {
		cl.How = "the TXT records of " + cl.Domain + " were read and none states the proof"
	}
}

func checkGitHub(ctx context.Context, c *httpx.Client, cl *Claim, proof string) {
	u, _ := url.Parse(cl.URI)
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	if len(parts) == 1 { // a profile: its bio is the owner's own text
		var p struct {
			Login string `json:"login"`
			Bio   string `json:"bio"`
		}
		if getJSON(ctx, c, cl, "https://api.github.com/users/"+url.PathEscape(cl.Handle), "application/vnd.github+json", &p) {
			if !strings.EqualFold(p.Login, cl.Handle) {
				cl.Status, cl.How = NotShown, "the profile that answered is another account"
				return
			}
			judge(cl, p.Bio, "the GitHub profile's bio", proof)
		}
		return
	}
	var g struct {
		Owner struct {
			Login string `json:"login"`
		} `json:"owner"`
		Files map[string]struct {
			Content string `json:"content"`
		} `json:"files"`
	}
	if !getJSON(ctx, c, cl, "https://api.github.com/gists/"+url.PathEscape(parts[1]), "application/vnd.github+json", &g) {
		return
	}
	if !strings.EqualFold(g.Owner.Login, cl.Handle) {
		cl.Status, cl.How = NotShown, "the gist belongs to another account ("+g.Owner.Login+")"
		return
	}
	var all strings.Builder
	for _, f := range g.Files {
		all.WriteString(f.Content)
		all.WriteString(" ")
	}
	judge(cl, all.String(), "a gist of "+cl.Handle, proof)
}

func checkGitLab(ctx context.Context, c *httpx.Client, cl *Claim, proof string) {
	u, _ := url.Parse(cl.URI)
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	var p struct {
		Description string `json:"description"`
		Namespace   struct {
			Path string `json:"path"`
		} `json:"namespace"`
	}
	if !getJSON(ctx, c, cl, u.Scheme+"://"+u.Host+"/api/v4/projects/"+url.PathEscape(parts[0]+"/gitlab_proof"), "application/json", &p) {
		return
	}
	if !strings.EqualFold(p.Namespace.Path, parts[0]) {
		cl.Status, cl.How = NotShown, "the proof project belongs to another namespace"
		return
	}
	judge(cl, p.Description, "the description of "+parts[0]+"/gitlab_proof", proof)
}

func checkForgejo(ctx context.Context, c *httpx.Client, cl *Claim, proof string) {
	u, _ := url.Parse(cl.URI)
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	var p struct {
		Description string `json:"description"`
		Owner       struct {
			Login string `json:"login"`
		} `json:"owner"`
	}
	if !getJSON(ctx, c, cl, u.Scheme+"://"+u.Host+"/api/v1/repos/"+url.PathEscape(parts[0])+"/"+url.PathEscape(parts[1]), "application/json", &p) {
		return
	}
	if !strings.EqualFold(p.Owner.Login, parts[0]) {
		cl.Status, cl.How = NotShown, "the proof repository belongs to another account"
		return
	}
	judge(cl, p.Description, "the description of "+parts[0]+"/"+parts[1], proof)
}

// checkJSONField reads a profile API whose text field only its owner edits, and checks that the answer is about that account.
func checkJSONField(ctx context.Context, c *httpx.Client, cl *Claim, proof, u, field, idField string) {
	var m map[string]any
	if !getJSON(ctx, c, cl, u, "application/json", &m) {
		return
	}
	if id, _ := m[idField].(string); !strings.EqualFold(id, cl.Handle) {
		cl.Status, cl.How = NotShown, "the profile that answered is another account"
		return
	}
	about, _ := m[field].(string)
	judge(cl, about, "the "+cl.Service+" profile's “"+field+"” field", proof)
}

func checkDEV(ctx context.Context, c *httpx.Client, cl *Claim, proof string) {
	u, _ := url.Parse(cl.URI)
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	var a struct {
		Body string `json:"body_markdown"`
		User struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	if !getJSON(ctx, c, cl, "https://dev.to/api/articles/"+url.PathEscape(parts[0])+"/"+url.PathEscape(parts[1]), "application/json", &a) {
		return
	}
	if !strings.EqualFold(a.User.Username, parts[0]) {
		cl.Status, cl.How = NotShown, "the post belongs to another account"
		return
	}
	judge(cl, a.Body, "the DEV post by "+parts[0], proof)
}

// checkActor reads a fediverse account as ActivityPub JSON (the profile address with Accept: application/activity+json) and
// looks at the fields its owner writes: the bio (summary) and the profile's extra fields (attachment values). It reports false
// when the address answered with something that is not an account (a web page), so the caller can read it as a page.
func checkActor(ctx context.Context, c *httpx.Client, cl *Claim, proof string) bool {
	var a struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		Summary    string `json:"summary"`
		Attachment []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"attachment"`
	}
	cl.Checked = cl.URI
	resp, err := request(ctx, c, cl.URI, ActivityJSON)
	switch {
	case err != nil:
		cl.Status, cl.How = Unchecked, "could not be read: "+firstLine(err.Error())
		return true
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		cl.Status, cl.How = Unchecked, "the server only answers signed requests (HTTP "+itoa(resp.StatusCode)+"); ARGUS does not sign, so it was not checked"
		return true
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		cl.Status, cl.How = NotShown, "the claimed account does not exist (HTTP "+itoa(resp.StatusCode)+")"
		return true
	case resp.StatusCode != 200:
		cl.Status, cl.How = Unchecked, "the server answered HTTP "+itoa(resp.StatusCode)+"; not checked"
		return true
	case json.Unmarshal(resp.Body, &a) != nil || a.ID == "":
		return false
	}
	switch a.Type {
	case "Person", "Service", "Application", "Group", "Organization":
	default:
		return false
	}
	claimed, _ := url.Parse(cl.URI)
	id, err := url.Parse(a.ID)
	if err != nil || !strings.EqualFold(id.Hostname(), claimed.Hostname()) {
		cl.Status, cl.How = NotShown, "the account that answered lives on another server"
		return true
	}
	fields := a.Summary
	for _, at := range a.Attachment {
		fields += " " + at.Value
	}
	judge(cl, fields, "the fediverse profile's bio and fields", proof)
	return true
}

// ActivityJSON is the Accept header that asks a fediverse server for ActivityPub JSON instead of its web page.
const ActivityJSON = `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`

// checkPage reads any other public page. The page may show the proof, but nothing says who wrote it there (a comment, a wiki or
// a page that repeats its own address can show anything), so at best it is "shown", never a two-way proof.
func checkPage(ctx context.Context, c *httpx.Client, cl *Claim, proof string) {
	cl.Checked = cl.URI
	if Shows(cl.URI, proof) {
		cl.Status, cl.How = Unchecked, "the address itself carries the proof, so a page that repeats its address would show it: not checked"
		return
	}
	p := fetch.For(c).Get(ctx, Rewrite(cl.URI), fetch.Options{Timeout: 15 * time.Second, MaxBody: 1 << 20, Module: "keys"})
	if !p.OKPage() {
		cl.Status, cl.How = Unchecked, "the page could not be read ("+p.Access+")"
		return
	}
	if Shows(string(p.Body), proof) {
		cl.Status, cl.How = Shown, "the page shows the proof, but who wrote it there is not known (not a field only the owner edits)"
		return
	}
	cl.Status, cl.How = NotShown, "the page was read and does not show the proof"
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
