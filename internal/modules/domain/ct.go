// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// crtBase is the Certificate Transparency search the module reads (a seam for tests).
var crtBase = "https://crt.sh"

// crtRow is one certificate of crt.sh's JSON search. Field names are the ones crt.sh's JSON output is known to use.
type crtRow struct {
	ID        int64  `json:"id"`
	Issuer    string `json:"issuer_name"`
	Common    string `json:"common_name"`
	NameValue string `json:"name_value"`
	Entry     string `json:"entry_timestamp"`
	NotBefore string `json:"not_before"`
	NotAfter  string `json:"not_after"`
}

func (r crtRow) names() []string {
	var out []string
	for _, n := range strings.Split(r.NameValue, "\n") {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// seen is when the log first held the certificate (entry time, else not-before); zero when neither parses.
func (r crtRow) seen() time.Time {
	for _, s := range []string{r.Entry, r.NotBefore} {
		for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", time.RFC3339Nano, "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
	}
	return time.Time{}
}

// one crt.sh answer is shared by the subdomain source and the history job, so the slow, rate-limited service is asked once.
var crtMemo = struct {
	sync.Mutex
	m map[string]*crtEntry
}{m: map[string]*crtEntry{}}

type crtEntry struct {
	done chan struct{}
	rows []crtRow
	err  error
	at   time.Time
}

const maxCrtRows = 20000

// crtRows returns the certificates crt.sh lists for the domain and its subdomains.
func crtRows(ctx context.Context, c *httpx.Client, domain string) ([]crtRow, error) {
	key := crtBase + "|" + domain
	crtMemo.Lock()
	e := crtMemo.m[key]
	if e != nil && time.Since(e.at) > 5*time.Minute {
		e = nil
	}
	if e == nil {
		if len(crtMemo.m) > 16 {
			crtMemo.m = map[string]*crtEntry{}
		}
		e = &crtEntry{done: make(chan struct{}), at: time.Now()}
		crtMemo.m[key] = e
		crtMemo.Unlock()
		e.rows, e.err = crtFetch(ctx, c, "q=%25."+domain)
		close(e.done)
	} else {
		crtMemo.Unlock()
		select {
		case <-e.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return e.rows, e.err
}

func crtFetch(ctx context.Context, c *httpx.Client, q string) ([]crtRow, error) {
	resp, err := c.Do(ctx, httpx.Request{URL: crtBase + "/?" + q + "&output=json", Timeout: 40 * time.Second, MaxBody: 64 << 20})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("crt.sh answered HTTP %d", resp.StatusCode)
	}
	var rows []crtRow
	if err := json.Unmarshal(resp.Body, &rows); err != nil {
		return nil, fmt.Errorf("crt.sh did not return JSON: %w", err)
	}
	if len(rows) > maxCrtRows {
		rows = rows[:maxCrtRows]
	}
	return rows, nil
}

// caShort reduces an issuer distinguished name to its organisation (or CN).
func caShort(issuer string) string {
	for _, key := range []string{"O=", "CN="} {
		if i := strings.Index(issuer, key); i >= 0 {
			v := issuer[i+len(key):]
			if j := strings.Index(v, ", "); j >= 0 {
				v = v[:j]
			}
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return strings.TrimSpace(issuer)
}

// dvOnlyCA lists issuers that sign domain-validated certificates only: their subjects carry no organisation.
func dvOnlyCA(issuer string) bool {
	l := strings.ToLower(issuer)
	for _, s := range []string{"let's encrypt", "zerossl", "google trust", "cloudflare", "amazon", "cpanel", "buypass", "ssl.com", "actalis"} {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

var legalForms = map[string]bool{"ltd": true, "limited": true, "llc": true, "inc": true, "incorporated": true, "gmbh": true, "ag": true, "sa": true,
	"sarl": true, "srl": true, "bv": true, "nv": true, "plc": true, "corp": true, "corporation": true, "co": true, "company": true, "ab": true, "oy": true,
	"as": true, "spa": true, "kg": true, "llp": true, "pty": true, "sas": true, "ug": true, "university": true, "foundation": true}

// looksLikeCompany is true when a certificate's organisation carries a legal-form word. A subject without one may be a sole trader,
// so it is shown but never searched for.
func looksLikeCompany(org string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(org), func(r rune) bool { return r == ' ' || r == ',' || r == '.' || r == '&' }) {
		if legalForms[w] {
			return true
		}
	}
	return false
}

// sibling collects what is known about another domain named on certificates that also name the typed one.
type sibling struct {
	certs       int
	first, last time.Time
	maxSAN      int
	example     int64
}

// certSiblings finds registrable domains (other than self) that share a certificate with self. A certificate with more than 40 names,
// or naming a multi-tenant platform, says nothing about an owner and is skipped.
func certSiblings(rows []crtRow, self string) map[string]*sibling {
	out := map[string]*sibling{}
	for _, r := range rows {
		names := r.names()
		if len(names) < 2 || len(names) > 40 {
			continue
		}
		shared, has := false, false
		for _, n := range names {
			n = strings.TrimPrefix(n, "*.")
			if models.IsSharedPlatform(n) {
				shared = true
			}
			if registrable(n) == self {
				has = true
			}
		}
		if shared || !has {
			continue
		}
		t := r.seen()
		for _, n := range names {
			reg := registrable(strings.TrimPrefix(n, "*."))
			if reg == self || strings.ContainsAny(reg, " @/") {
				continue
			}
			s := out[reg]
			if s == nil {
				s = &sibling{}
				out[reg] = s
			}
			s.certs++
			if len(names) > s.maxSAN {
				s.maxSAN = len(names)
			}
			if !t.IsZero() {
				if s.first.IsZero() || t.Before(s.first) {
					s.first = t
				}
				if t.After(s.last) {
					s.last = t
					s.example = r.ID
				}
			}
			if s.example == 0 {
				s.example = r.ID
			}
		}
	}
	return out
}

func yearOf(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return strconv.Itoa(t.Year())
}

// ctJob reports the certificate history of the domain: when each host first appeared in the public logs, which authorities signed,
// other domains on the same certificates, and the organisation an organisation-validated certificate names.
func ctJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	rows, err := crtRows(ctx, c, domain)
	if err != nil {
		if ctx.Err() == nil {
			emit(errFinding("Certificate Transparency history", "tracking", fmt.Errorf("%w (crt.sh is slow or rate-limited at times; this is a gap, not an empty history)", err)))
		}
		return
	}
	if len(rows) == 0 {
		return
	}
	first := map[string]time.Time{}
	var oldest, newest time.Time
	wild := 0
	issuers := map[string]map[string]bool{} // year -> CAs
	for _, r := range rows {
		t := r.seen()
		if !t.IsZero() {
			if oldest.IsZero() || t.Before(oldest) {
				oldest = t
			}
			if t.After(newest) {
				newest = t
			}
			if m := issuers[yearOf(t)]; m == nil {
				issuers[yearOf(t)] = map[string]bool{}
			}
			issuers[yearOf(t)][caShort(r.Issuer)] = true
		}
		for _, n := range r.names() {
			if strings.HasPrefix(n, "*.") {
				wild++
				n = n[2:]
			}
			if !sameSite(n, domain) {
				continue
			}
			if f, ok := first[n]; !ok || (!t.IsZero() && (f.IsZero() || t.Before(f))) {
				first[n] = t
			}
		}
	}
	var yrs []string
	for y := range issuers {
		yrs = append(yrs, y)
	}
	sort.Strings(yrs)
	var perYear []string
	for _, y := range yrs {
		var cas []string
		for ca := range issuers[y] {
			cas = append(cas, ca)
		}
		sort.Strings(cas)
		perYear = append(perYear, y+": "+strings.Join(cas, ", "))
	}
	type hs struct {
		host string
		t    time.Time
	}
	var hosts []hs
	for h, t := range first {
		hosts = append(hosts, hs{h, t})
	}
	sort.Slice(hosts, func(i, j int) bool {
		if !hosts[i].t.Equal(hosts[j].t) {
			return hosts[i].t.After(hosts[j].t)
		}
		return hosts[i].host < hosts[j].host
	})
	var recent []string
	for i, h := range hosts {
		if i >= 8 {
			break
		}
		d := "?"
		if !h.t.IsZero() {
			d = h.t.Format("2006-01-02")
		}
		recent = append(recent, h.host+" (first seen "+d+")")
	}
	d := map[string]string{"certificates": strconv.Itoa(len(rows)), "distinct host names": strconv.Itoa(len(first)), "wildcard names": strconv.Itoa(wild),
		"sent": "the domain to crt.sh (public Certificate Transparency search)"}
	if !oldest.IsZero() {
		d["first certificate logged"] = oldest.Format("2006-01-02")
		d["newest certificate logged"] = newest.Format("2006-01-02")
	}
	if len(perYear) > 0 {
		d["authorities by year"] = list(perYear, 12)
	}
	if len(recent) > 0 {
		d["newest host names"] = strings.Join(recent, "; ")
	}
	if len(rows) >= maxCrtRows {
		d["note"] = fmt.Sprintf("only the first %d certificates were read", maxCrtRows)
	}
	emit(fnd("Certificate Transparency history", "tracking", crtBase+"/?q=%25."+domain, 0.85, d))

	self := registrable(domain)
	sibs := certSiblings(rows, self)
	var orgNote string
	var orgLinks []models.InfraLink
	var orgEnts []models.Entity
	if org, loc, country, cn := certOrganisation(ctx, c, rows); org != "" {
		od := map[string]string{"organisation": org, "locality": loc, "country": country, "read from": "the newest non-domain-validated certificate (" + cn + ")"}
		ent := models.Entity{Type: models.EntOrg, Value: org}
		if looksLikeCompany(org) {
			names, err := orgDomains(ctx, c, org)
			if err != nil {
				od["organisation search"] = "not completed: " + err.Error()
			}
			for reg := range names {
				if reg == self || models.IsSharedPlatform(reg) {
					continue
				}
				orgLinks = append(orgLinks, models.InfraLink{A: self, B: reg, Kind: "ct-same-org", Key: org, Weight: models.InfraKindWeight("ct-same-org"),
					Sources: []string{"crt.sh organisation search"},
					Caveat:  "an organisation name is not unique; check the country and the registration number before treating two organisations as one",
				})
			}
			orgNote = strconv.Itoa(len(names)) + " other domains have certificates issued to this organisation name"
			od["other domains of this organisation name"] = orgNote
		} else {
			od["note"] = "the name has no company form: it may be a sole trader, so it is shown but not searched for"
		}
		orgEnts = append(orgEnts, ent)
		f := fnd("Organisation in certificate", "tracking", "", 0.6, od, orgEnts...)
		models.EncodeInfraLinks(&f, capLinks(orgLinks, 15))
		emit(f)
	}
	if len(sibs) == 0 {
		return
	}
	var names []string
	for n := range sibs {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if sibs[names[i]].certs != sibs[names[j]].certs {
			return sibs[names[i]].certs > sibs[names[j]].certs
		}
		return names[i] < names[j]
	})
	if len(names) > 15 {
		names = names[:15]
	}
	var links []models.InfraLink
	var ents []models.Entity
	var lines []string
	for _, n := range names {
		s := sibs[n]
		w := models.InfraKindWeight("ct-same-certificate")
		if s.maxSAN > 8 {
			w = 0.4
		}
		links = append(links, models.InfraLink{A: self, B: n, Kind: "ct-same-certificate", Key: "crt.sh id " + strconv.FormatInt(s.example, 10), Weight: w, TwoWay: false,
			Sources: []string{"crt.sh"}, Caveat: "a certificate can list customers of one hosting or agency account; weak when it names many hosts"})
		if s.certs >= 2 && s.maxSAN <= 8 {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: n, Basis: "named together with " + self + " on " + strconv.Itoa(s.certs) + " certificates"})
		}
		lines = append(lines, fmt.Sprintf("%s (%d certs, %s–%s, up to %d names each)", n, s.certs, yearOf(s.first), yearOf(s.last), s.maxSAN))
	}
	f := fnd("Domains on the same certificates", "tracking", "", 0.7, map[string]string{
		"siblings": strings.Join(lines, "; "),
		"note":     "certificates naming more than 40 hosts or a hosting platform are ignored; sharing a certificate is a signal, not proof of one owner"}, ents...)
	models.EncodeInfraLinks(&f, links)
	emit(f)
}

func capLinks(l []models.InfraLink, n int) []models.InfraLink {
	sort.Slice(l, func(i, j int) bool { return l[i].B < l[j].B })
	if len(l) > n {
		return l[:n]
	}
	return l
}

// certOrganisation reads at most two recent certificates from authorities that validate organisations and returns the subject
// organisation, locality and country of the first one that names one. The certificate (PEM) is parsed locally.
func certOrganisation(ctx context.Context, c *httpx.Client, rows []crtRow) (org, loc, country, cn string) {
	cand := make([]crtRow, 0, len(rows))
	for _, r := range rows {
		if r.ID != 0 && !dvOnlyCA(r.Issuer) {
			cand = append(cand, r)
		}
	}
	sort.Slice(cand, func(i, j int) bool { return cand[i].seen().After(cand[j].seen()) })
	for i, r := range cand {
		if i >= 2 || ctx.Err() != nil {
			break
		}
		resp, err := c.Do(ctx, httpx.Request{URL: crtBase + "/?d=" + strconv.FormatInt(r.ID, 10), Timeout: 25 * time.Second, MaxBody: 256 << 10})
		if err != nil || resp.StatusCode != 200 {
			continue
		}
		blk, _ := pem.Decode(resp.Body)
		if blk == nil {
			continue
		}
		cert, err := x509.ParseCertificate(blk.Bytes)
		if err != nil || len(cert.Subject.Organization) == 0 {
			continue
		}
		s := cert.Subject
		first := func(l []string) string {
			if len(l) > 0 {
				return l[0]
			}
			return ""
		}
		return s.Organization[0], first(s.Locality), first(s.Country), r.Common
	}
	return
}

// orgDomains asks crt.sh which certificates were issued to an organisation name and returns the registrable domains on them (count of
// certificates each). The parameter spelling ("O=") is what crt.sh's advanced search form uses; it was not recorded live.
func orgDomains(ctx context.Context, c *httpx.Client, org string) (map[string]int, error) {
	rows, err := crtFetch(ctx, c, "O="+url.QueryEscape(org))
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		names := r.names()
		if len(names) > 40 {
			continue
		}
		for _, n := range names {
			n = strings.TrimPrefix(n, "*.")
			if hostRe.MatchString(n) {
				out[registrable(n)]++
			}
		}
	}
	return out, nil
}
