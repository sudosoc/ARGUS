// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// InfraLink is one relation between two internet assets (two domains, or a domain and an app or network), with the shared value that
// suggests it, how it was read and how far it can be trusted. It is a signal that one party may run both, never proof: shared
// hosting, agencies and templates produce shared values too, which is why every link carries a caveat and a grade.
type InfraLink struct {
	A           string   `json:"a"`                      // one asset (usually the typed domain)
	B           string   `json:"b"`                      // the other asset
	Kind        string   `json:"kind"`                   // what is shared, see InfraKinds
	Key         string   `json:"key,omitempty"`          // the shared value (a publisher ID, a certificate fingerprint, a tenant ID …)
	Weight      float64  `json:"weight"`                 // 0–1, how strongly this one kind suggests a common operator
	Grade       string   `json:"grade"`                  // possible | likely
	TwoWay      bool     `json:"two_way,omitempty"`      // both sides show the value on their own pages (not only a third-party index)
	Sources     []string `json:"sources,omitempty"`      // where each side was read
	Kinds       []string `json:"kinds,omitempty"`        // every independent kind that links this pair (set on a "likely" pair)
	Caveat      string   `json:"caveat,omitempty"`       // why this may be wrong
	EvidenceIDs []string `json:"evidence_ids,omitempty"` // evidence records of the findings that carried it
}

// Grades of an InfraLink.
const (
	GradePossible = "possible" // one shared value
	GradeLikely   = "likely"   // two independent kinds, or one the organisation declared itself (a tenant's own domain list)
)

// DetailInfraLinks is the Finding.Details key that carries a JSON list of InfraLink. The engine moves them to Report.InfraLinks;
// a view should not print the raw value.
const DetailInfraLinks = "infra links"

// InfraKinds names every kind with its default weight, a short label and whether it is a declaration by the organisation itself
// (such a kind is "likely" on its own). The table is the only place weights live.
var InfraKinds = map[string]InfraKind{
	"adsense-publisher":   {0.85, "same AdSense / ad publisher ID", false, "ads"},
	"ads-owner-domain":    {0.5, "ads.txt names the other domain as owner or manager", false, "ads"},
	"facebook-pixel":      {0.6, "same Facebook pixel", false, "pixel"},
	"google-analytics":    {0.5, "same Google Analytics account", false, "analytics"},
	"google-analytics-4":  {0.4, "same Google Analytics 4 stream", false, "analytics"},
	"google-tag-manager":  {0.3, "same Google Tag Manager container", false, "gtm"},
	"hotjar":              {0.5, "same Hotjar site", false, "hotjar"},
	"yandex-metrika":      {0.5, "same Yandex Metrika counter", false, "yandex"},
	"linkedin-insight":    {0.5, "same LinkedIn partner ID", false, "linkedin"},
	"tiktok-pixel":        {0.5, "same TikTok pixel", false, "tiktok"},
	"same-tenant":         {0.9, "same Microsoft 365 tenant", true, "tenant"},
	"ct-same-certificate": {0.7, "named on the same certificate", false, "cert"},
	"ct-same-org":         {0.7, "same organisation on an organisation-validated certificate", false, "cert-org"},
	"android-signing":     {0.9, "same Android app signing certificate", false, "android"},
	"apple-team":          {0.9, "same Apple developer team", false, "apple"},
	"app-package":         {0.8, "declares the same app", false, "app"},
	"crossdomain-trust":   {0.3, "trusts the other domain in crossdomain.xml", false, "crossdomain"},
	"manifest-related":    {0.5, "web app manifest lists the other site", false, "manifest"},
	"atproto-handle":      {0.8, "domain is the handle of a Bluesky account", true, "atproto"},
	"company-network":     {0.5, "network registered under the company's name", false, "network"},
}

// InfraKind describes one kind of InfraLink.
type InfraKind struct {
	Weight   float64
	Label    string
	Declared bool   // the organisation published the relation itself
	Family   string // two kinds of the same family are not independent (a UA and a GA4 ID may be one account)
}

// InfraKindWeight returns the default weight of a kind (0.2 for an unknown one).
func InfraKindWeight(kind string) float64 {
	if k, ok := InfraKinds[kind]; ok {
		return k.Weight
	}
	return 0.2
}

// SharedPlatformDomains are hosts that serve very many unrelated sites: a shared value that ends there says nothing about an owner.
var SharedPlatformDomains = map[string]bool{
	"cloudflare.com": true, "cloudflaressl.com": true, "cloudfront.net": true, "amazonaws.com": true, "akamai.net": true, "akamaiedge.net": true,
	"fastly.net": true, "azurewebsites.net": true, "azureedge.net": true, "herokuapp.com": true, "github.io": true, "gitlab.io": true,
	"netlify.app": true, "vercel.app": true, "pages.dev": true, "workers.dev": true, "wordpress.com": true, "blogspot.com": true,
	"wixsite.com": true, "squarespace.com": true, "shopify.com": true, "myshopify.com": true, "google.com": true, "googleusercontent.com": true,
	"facebook.com": true, "outlook.com": true, "office.com": true, "microsoft.com": true, "onmicrosoft.com": true, "sectigo.com": true,
	"digicert.com": true, "letsencrypt.org": true, "godaddy.com": true, "wpengine.com": true, "weebly.com": true, "tumblr.com": true,
}

// IsSharedPlatform reports whether host is (a subdomain of) a platform from SharedPlatformDomains or a "sniNNN" style multi-tenant name.
func IsSharedPlatform(host string) bool {
	host = strings.ToLower(strings.Trim(host, "."))
	if strings.HasPrefix(host, "sni") && strings.Contains(host, ".cloudflaressl.com") {
		return true
	}
	for h := host; h != ""; {
		if SharedPlatformDomains[h] {
			return true
		}
		_, rest, ok := strings.Cut(h, ".")
		if !ok {
			break
		}
		h = rest
	}
	return false
}

// SharedValueIgnored lists values that are placeholders or belong to a platform rather than to a site owner.
func SharedValueIgnored(kind, key string) bool {
	k := strings.ToLower(key)
	switch kind {
	case "adsense-publisher":
		return strings.Trim(strings.TrimPrefix(k, "pub-"), "0") == ""
	case "google-tag-manager":
		return k == "gtm-xxxxxx" || k == "gtm-xxxx"
	case "google-analytics", "google-analytics-4":
		return strings.Contains(k, "xxx") || strings.HasPrefix(k, "ua-000") || strings.HasPrefix(k, "ua-1234567-")
	}
	return false
}

// SpreadLimit is the most unrelated-looking assets one shared value may name before it counts as shared by many (an agency, a
// template, a platform) and its weight drops to SpreadWeight.
const (
	SpreadLimit  = 15
	SpreadWeight = 0.2
	// OneWayCap is the most a value can weigh when only a third-party index, not the other site itself, shows it.
	OneWayCap = 0.4
)

// GradeInfraLinks sets Grade, Kinds and Weight on links read from several sources: a pair that is linked by two independent kinds
// (different families) is "likely" with a combined weight (noisy-OR, at most 0.95, at most 0.8 when no link is two-way); a pair
// with one kind is "possible", unless the kind is a declaration by the organisation itself. Duplicate (pair, kind, key) links are merged.
func GradeInfraLinks(in []InfraLink) []InfraLink {
	type pairKey struct{ a, b string }
	norm := func(l InfraLink) pairKey {
		a, b := strings.ToLower(l.A), strings.ToLower(l.B)
		if a > b {
			a, b = b, a
		}
		return pairKey{a, b}
	}
	byPair := map[pairKey][]InfraLink{}
	seen := map[string]int{} // pair+kind+key -> index in its list
	for _, l := range in {
		if l.A == "" || l.B == "" || strings.EqualFold(l.A, l.B) {
			continue
		}
		pk := norm(l)
		id := pk.a + "|" + pk.b + "|" + l.Kind + "|" + strings.ToLower(l.Key)
		if i, ok := seen[id]; ok {
			ex := &byPair[pk][i]
			ex.Sources = unionStrings(ex.Sources, l.Sources)
			ex.EvidenceIDs = unionStrings(ex.EvidenceIDs, l.EvidenceIDs)
			ex.TwoWay = ex.TwoWay || l.TwoWay
			if l.Weight > ex.Weight {
				ex.Weight = l.Weight
			}
			continue
		}
		seen[id] = len(byPair[pk])
		byPair[pk] = append(byPair[pk], l)
	}
	var out []InfraLink
	for _, links := range byPair {
		fam := map[string]bool{}
		var kinds []string
		keep := 1.0
		anyTwoWay := false
		for _, l := range links {
			f := l.Kind
			if k, ok := InfraKinds[l.Kind]; ok {
				f = k.Family
			}
			if !fam[f] {
				fam[f] = true
				kinds = append(kinds, l.Kind)
			}
			keep *= 1 - clamp01(l.Weight)
			anyTwoWay = anyTwoWay || l.TwoWay
		}
		sort.Strings(kinds)
		combined := 1 - keep
		if anyTwoWay {
			combined = math.Min(combined, 0.95)
		} else {
			combined = math.Min(combined, 0.8)
		}
		for _, l := range links {
			l.Grade = GradePossible
			if k, ok := InfraKinds[l.Kind]; ok && k.Declared {
				l.Grade = GradeLikely
			}
			if len(fam) >= 2 {
				l.Grade = GradeLikely
				l.Kinds = kinds
				l.Weight = math.Round(combined*100) / 100
			}
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Weight != out[j].Weight {
			return out[i].Weight > out[j].Weight
		}
		if out[i].A != out[j].A {
			return out[i].A < out[j].A
		}
		if out[i].B != out[j].B {
			return out[i].B < out[j].B
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func clamp01(f float64) float64 { return math.Max(0, math.Min(1, f)) }

func unionStrings(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range a {
		set[s] = true
	}
	for _, s := range b {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// EncodeInfraLinks puts links into a finding's Details (see DetailInfraLinks). It does nothing for an empty list.
func EncodeInfraLinks(f *Finding, links []InfraLink) {
	if len(links) == 0 {
		return
	}
	b, err := json.Marshal(links)
	if err != nil {
		return
	}
	if f.Details == nil {
		f.Details = map[string]string{}
	}
	f.Details[DetailInfraLinks] = string(b)
}

// CollectInfraLinks reads every link carried by the report's findings, fills in the evidence ids of the finding that carried it,
// grades them and stores the result in r.InfraLinks. Call it after the evidence ids are assigned.
func (r *Report) CollectInfraLinks() {
	var all []InfraLink
	for _, f := range r.Findings {
		raw := f.Details[DetailInfraLinks]
		if raw == "" {
			continue
		}
		var ls []InfraLink
		if json.Unmarshal([]byte(raw), &ls) != nil {
			continue
		}
		for _, l := range ls {
			l.EvidenceIDs = unionStrings(l.EvidenceIDs, f.EvidenceIDs)
			if len(l.Sources) == 0 && f.Source != "" {
				l.Sources = []string{f.Source}
			}
			all = append(all, l)
		}
	}
	r.InfraLinks = GradeInfraLinks(append(all, DeriveSharedAssets(all)...))
}

// DeriveSharedAssets turns "domain A declares app/certificate/team X" and "domain B declares X" into a relation A-B. The asset
// itself ("app:android:com.x", "cert:android:9A:…", "team:apple:ABCDE12345") is not a domain; two domains that each publish the same
// one are related, and both sides state it on their own site (so the relation is two-way). A value declared by more than SpreadLimit
// domains is treated as shared and weighs SpreadWeight.
func DeriveSharedAssets(in []InfraLink) []InfraLink {
	type key struct{ kind, asset string }
	owners := map[key]map[string]InfraLink{}
	for _, l := range in {
		switch l.Kind {
		case "android-signing", "apple-team", "app-package":
		default:
			continue
		}
		if !strings.Contains(l.B, ":") || strings.Contains(l.A, ":") && !strings.Contains(l.A, ".") {
			continue
		}
		k := key{l.Kind, strings.ToLower(l.B)}
		if owners[k] == nil {
			owners[k] = map[string]InfraLink{}
		}
		owners[k][strings.ToLower(l.A)] = l
	}
	var out []InfraLink
	for k, m := range owners {
		if len(m) < 2 {
			continue
		}
		var doms []string
		for d := range m {
			doms = append(doms, d)
		}
		sort.Strings(doms)
		w := InfraKindWeight(k.kind)
		caveat := "both domains publish the same value on their own site; an agency can publish apps for several clients"
		if len(doms) > SpreadLimit {
			w, caveat = SpreadWeight, "the value is declared by many unrelated domains (a debug key, an agency or a platform), so it says little"
		}
		for i := 0; i < len(doms); i++ {
			for j := i + 1; j < len(doms); j++ {
				a, b := m[doms[i]], m[doms[j]]
				out = append(out, InfraLink{A: a.A, B: b.A, Kind: k.kind, Key: a.Key, Weight: w, TwoWay: true,
					Sources: unionStrings(a.Sources, b.Sources), Caveat: caveat, EvidenceIDs: unionStrings(a.EvidenceIDs, b.EvidenceIDs)})
			}
		}
	}
	return out
}
