// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/rdap"
)

// Seams the tests replace.
var (
	hackerTargetBase = "https://api.hackertarget.com"
	// siteBase gives the address of another site's pages (https unless a test says otherwise).
	siteBase = func(host string) string { return "https://" + host }
)

const (
	maxTrackerLookups = 6 // reverse lookups per run (HackerTarget allows a small free quota)
	maxTrackerVerify  = 8 // other sites whose own page is read to see the ID there
)

var hostRe = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}$`)

// registrable returns the registrable domain of a host ("a.b.example.co.uk" -> "example.co.uk").
func registrable(host string) string {
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	labels := strings.Split(host, ".")
	n := rdap.PublicSuffixLen(labels) + 1
	if len(labels) <= n {
		return host
	}
	return strings.Join(labels[len(labels)-n:], ".")
}

// idAccount is the part of an ID that identifies the owner: a Universal Analytics ID UA-123456-2 belongs to account UA-123456
// whatever the property number is. Other IDs are used whole.
var uaRe = regexp.MustCompile(`^(?i)(UA-\d{4,10})-\d{1,3}$`)

func idAccount(kind, id string) string {
	if kind == "google-analytics" {
		if m := uaRe.FindStringSubmatch(id); m != nil {
			return strings.ToUpper(m[1])
		}
	}
	return id
}

// pageShows reports whether a page's own tracking IDs include the value (same account for a UA ID).
func pageShows(ids map[string][]string, kind, key string) bool {
	want := strings.ToLower(idAccount(kind, key))
	for _, v := range ids[kind] {
		if strings.ToLower(idAccount(kind, v)) == want {
			return true
		}
	}
	return false
}

// adsPublishers reads the publisher IDs of Google's ad systems from an ads.txt body ("google.com, pub-123…, DIRECT, f08c…").
func adsPublishers(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(body, "\n") {
		if i := strings.Index(l, "#"); i >= 0 {
			l = l[:i]
		}
		f := strings.Split(l, ",")
		if len(f) < 3 {
			continue
		}
		sys, id := strings.ToLower(strings.TrimSpace(f[0])), strings.ToLower(strings.TrimSpace(f[1]))
		if (sys == "google.com" || sys == "doubleclick.net") && strings.HasPrefix(id, "pub-") && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// analyticsLookup asks HackerTarget's public reverse lookup which hosts show an analytics / AdSense ID. The answer is plain text, one
// host per line ("host" or "host,ip"; the exact layout was not recorded live, so every line is read tolerantly and anything that is
// not a host name is dropped). The second result tells why nothing came back when the service refused (quota).
func analyticsLookup(ctx context.Context, c *httpx.Client, id string) (hosts []string, refused string) {
	resp, err := c.Do(ctx, httpx.Request{URL: hackerTargetBase + "/analyticslookup/?q=" + id, Timeout: 25 * time.Second})
	if err != nil {
		return nil, "the lookup service did not answer"
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Sprintf("the lookup service answered HTTP %d", resp.StatusCode)
	}
	body := strings.TrimSpace(string(resp.Body))
	low := strings.ToLower(body)
	if strings.HasPrefix(low, "api count exceeded") || strings.Contains(low, "increase quota") {
		return nil, "the free daily quota of the lookup service is used up"
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		h, _, _ := strings.Cut(strings.TrimSpace(line), ",")
		h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "."))
		if hostRe.MatchString(h) && !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	return hosts, ""
}

// readIDs fetches a site's home page (and its ads.txt) and returns the tracking IDs it shows, plus Google publisher IDs from ads.txt.
func readIDs(ctx context.Context, c *httpx.Client, host string, public bool) (map[string][]string, string) {
	base := siteBase(host)
	if public && media.CheckURL(ctx, base+"/") != nil {
		return nil, ""
	}
	resp, err := c.Do(ctx, httpx.Request{URL: base + "/", Timeout: 12 * time.Second, MaxBody: 2 << 20, PublicOnly: public})
	if err != nil || resp.StatusCode != 200 {
		return nil, ""
	}
	ids := extract.TrackingIDs(string(resp.Body))
	if ar, err := c.Do(ctx, httpx.Request{URL: base + "/ads.txt", Timeout: 8 * time.Second, MaxBody: 400 << 10, PublicOnly: public}); err == nil && ar.StatusCode == 200 &&
		!strings.Contains(strings.ToLower(string(ar.Body[:min(len(ar.Body), 300)])), "<html") {
		for _, p := range adsPublishers(string(ar.Body)) {
			if !contains(ids["google-adsense"], p) {
				ids["google-adsense"] = append(ids["google-adsense"], p)
			}
		}
	}
	return ids, resp.FinalURL
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// kindOf maps the extractor's vendor name to an InfraLink kind (adsense is "adsense-publisher", the rest keep their name).
func kindOf(vendor string) string {
	if vendor == "google-adsense" {
		return "adsense-publisher"
	}
	return vendor
}

// trackersJob finds other sites that show the same tracking or publisher ID as the typed domain and grades each relation. Two sites
// that both show the ID are a "two-way" relation; a site only a third-party index names is capped at models.OneWayCap. An ID that the
// index lists on more than models.SpreadLimit unrelated sites is treated as shared (an agency, a template) and weighs almost nothing.
func trackersJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	ids, _ := readIDs(ctx, c, domain, false)
	if ids == nil {
		ids, _ = readIDs(ctx, c, "www."+domain, false)
	}
	if len(ids) == 0 {
		return
	}
	type idv struct{ vendor, id string }
	var order []idv
	for vendor, l := range ids {
		for _, id := range l {
			if models.SharedValueIgnored(kindOf(vendor), id) {
				continue
			}
			order = append(order, idv{vendor, id})
		}
	}
	// strongest kinds first, so the small lookup quota goes to the most telling IDs
	sort.Slice(order, func(i, j int) bool {
		wi, wj := models.InfraKindWeight(kindOf(order[i].vendor)), models.InfraKindWeight(kindOf(order[j].vendor))
		if wi != wj {
			return wi > wj
		}
		return order[i].id < order[j].id
	})
	self := registrable(domain)
	var (
		links    []models.InfraLink
		ents     []models.Entity
		notes    []string
		verified int
		looked   int
	)
	for _, o := range order {
		if ctx.Err() != nil || looked >= maxTrackerLookups {
			break
		}
		kind := kindOf(o.vendor)
		if kind == "google-tag-manager" || kind == "tiktok-pixel" || kind == "linkedin-insight" || kind == "facebook-pixel" || kind == "hotjar" || kind == "yandex-metrika" {
			// the free reverse index covers analytics and AdSense IDs only; the others are kept as shown IDs, not looked up
			continue
		}
		looked++
		q := idAccount(o.vendor, o.id)
		hosts, refused := analyticsLookup(ctx, c, q)
		if refused != "" {
			notes = append(notes, q+": "+refused)
			if strings.Contains(refused, "quota") {
				break
			}
			continue
		}
		var cand []string
		seen := map[string]bool{self: true}
		for _, h := range hosts {
			r := registrable(h)
			if seen[r] || models.IsSharedPlatform(r) {
				continue
			}
			seen[r] = true
			cand = append(cand, r)
		}
		spread := len(cand) > models.SpreadLimit
		if len(cand) > models.SpreadLimit {
			notes = append(notes, fmt.Sprintf("%s is listed on %d other sites: treated as shared (agency or template)", q, len(cand)))
			cand = cand[:models.SpreadLimit]
		}
		for _, cd := range cand {
			l := models.InfraLink{A: self, B: cd, Kind: kind, Key: q, Weight: models.InfraKindWeight(kind),
				Sources: []string{"HackerTarget analytics lookup"}, Caveat: "shared by a person, an agency or a template; a shared ID is a signal, not proof of one owner"}
			if spread {
				l.Weight = models.SpreadWeight
				l.Caveat = "this ID is listed on many unrelated sites (an agency, a template or a platform), so it says little"
			} else if verified < maxTrackerVerify {
				verified++
				if theirs, _ := readIDs(ctx, c, cd, true); theirs != nil && pageShows(theirs, o.vendor, o.id) {
					l.TwoWay = true
					l.Sources = append(l.Sources, "the page of "+cd)
				} else {
					l.Weight = min(l.Weight, models.OneWayCap)
					l.Caveat = "only the lookup index lists this site; its own page was not seen to show the ID (it may have changed)"
				}
			} else {
				l.Weight = min(l.Weight, models.OneWayCap)
				l.Caveat = "only the lookup index lists this site; its own page was not read (limit per run)"
			}
			links = append(links, l)
			if l.TwoWay && !spread {
				ents = append(ents, models.Entity{Type: models.EntDomain, Value: cd, Basis: "shows the same " + kind + " ID as " + self})
			}
		}
	}
	if len(links) == 0 && len(notes) == 0 {
		return
	}
	d := map[string]string{"sent": "the tracking IDs found on the site (never the typed name) to HackerTarget's public analytics lookup; the other sites' home pages and ads.txt were read to check the ID"}
	var lines []string
	for _, l := range links {
		t := "one-way"
		if l.TwoWay {
			t = "both sites show it"
		}
		lines = append(lines, fmt.Sprintf("%s — %s %s (%.2f, %s)", l.B, models.InfraKinds[l.Kind].Label, l.Key, l.Weight, t))
	}
	if len(lines) > 0 {
		d["related sites"] = list(lines, 25)
	}
	if len(notes) > 0 {
		d["not checked / notes"] = strings.Join(notes, "; ")
	}
	f := fnd("Related sites (shared IDs)", "tracking", "", 0.7, d, ents...)
	models.EncodeInfraLinks(&f, links)
	emit(f)
}
