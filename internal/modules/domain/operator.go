// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

var (
	ldBlock      = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	manifestLink = regexp.MustCompile(`(?is)<link\b[^>]*\brel=["']manifest["'][^>]*>`)
	locTag       = regexp.MustCompile(`(?is)<loc>\s*([^<\s]+)\s*</loc>`)
	allowAccess  = regexp.MustCompile(`(?i)<allow-access-from\b[^>]*\bdomain=["']([^"']+)["']`)
	copyrightRe  = regexp.MustCompile(`(?i)(?:©|&copy;|\(c\)|copyright)\s*(?:19|20)\d\d(?:\s*[-–]\s*(?:19|20)\d\d)?\s+(?:by\s+)?([A-Z][\p{L}0-9&.,' -]{2,60}?(?:Ltd\.?|Limited|LLC|Inc\.?|GmbH|S\.?A\.?|AG|B\.?V\.?|PLC|Corp\.?|Co\.?|LLP|SRL|S\.?r\.?l\.?|AB|AS|Oy))\b`)
	ukCompanyNo  = regexp.MustCompile(`(?i)(?:company\s*(?:no\.?|number|registration)|registered\s+in\s+england[^.\n]{0,40}?(?:no\.?|number))\s*[:.]?\s*(\d{8}|[A-Z]{2}\d{6})\b`)
	vatNo        = regexp.MustCompile(`(?i)\bVAT(?:\s*(?:no\.?|number|reg\w*|id))?\s*[:.]?\s*((?:AT|BE|BG|CY|CZ|DE|DK|EE|EL|ES|FI|FR|GB|HR|HU|IE|IT|LT|LU|LV|MT|NL|PL|PT|RO|SE|SI|SK)\s?[A-Z0-9]{8,12})\b`)
)

// readSmall fetches one file of the typed domain's own site; an HTML answer where a data file belongs is a soft 404 and is dropped.
func readSmall(ctx context.Context, c *httpx.Client, u string, max int64, wantHTML bool) string {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 12 * time.Second, MaxBody: max})
	if err != nil || resp.StatusCode != 200 {
		return ""
	}
	b := string(resp.Body)
	if !wantHTML && strings.Contains(strings.ToLower(b[:min(len(b), 300)]), "<html") {
		return ""
	}
	return b
}

// orgFromLD reads schema.org Organization nodes the page declares about itself.
type ldOrg struct {
	Name, Legal, VAT, Tax, Phone string
	SameAs                       []string
}

func orgsFromLD(doc string) []ldOrg {
	var out []ldOrg
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case []any:
			for _, x := range t {
				walk(x)
			}
		case map[string]any:
			if g, ok := t["@graph"]; ok {
				walk(g)
			}
			if isOrgType(t["@type"]) {
				o := ldOrg{Name: str(t["name"]), Legal: str(t["legalName"]), VAT: str(t["vatID"]), Tax: str(t["taxID"]), Phone: str(t["telephone"])}
				switch s := t["sameAs"].(type) {
				case string:
					o.SameAs = []string{s}
				case []any:
					for _, x := range s {
						if u := str(x); u != "" {
							o.SameAs = append(o.SameAs, u)
						}
					}
				}
				if o.Name != "" || o.Legal != "" {
					out = append(out, o)
				}
			}
		}
	}
	for _, m := range ldBlock.FindAllStringSubmatch(doc, 10) {
		var v any
		if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &v) == nil {
			walk(v)
		}
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func isOrgType(v any) bool {
	chk := func(s string) bool {
		switch s {
		case "Organization", "Corporation", "LocalBusiness", "OnlineStore", "Store", "NGO", "EducationalOrganization", "GovernmentOrganization", "MedicalOrganization", "Airline", "NewsMediaOrganization":
			return true
		}
		return false
	}
	switch t := v.(type) {
	case string:
		return chk(t)
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok && chk(s) {
				return true
			}
		}
	}
	return false
}

// nearLabel keeps an identifier only when its label word sits right before it (the regexes carry the label); the match is returned as is.
func firstMatch(re *regexp.Regexp, text string) string {
	if m := re.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// operatorJob reads what the site says about its operator in files it publishes: its own structured data, web app manifest,
// crossdomain.xml and sitemap, plus a labelled legal footer. Every read is an ordinary GET of the typed domain.
func operatorJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	base := siteBase(domain)
	home := readSmall(ctx, c, base+"/", 2<<20, true)
	if home == "" {
		base = siteBase("www." + domain)
		home = readSmall(ctx, c, base+"/", 2<<20, true)
	}
	if home == "" {
		return
	}
	self := registrable(domain)
	var links []models.InfraLink
	d := map[string]string{"reads": "the home page, its manifest, /crossdomain.xml and its sitemap (ordinary requests to the typed domain)"}
	var ents []models.Entity

	for _, o := range orgsFromLD(home) {
		name := o.Legal
		if name == "" {
			name = o.Name
		}
		line := name
		if o.VAT != "" {
			line += " · VAT " + o.VAT
		}
		if o.Tax != "" {
			line += " · tax ID " + o.Tax
		}
		if len(o.SameAs) > 0 {
			line += " · sameAs " + list(o.SameAs, 5)
		}
		d["organisation (structured data)"] = strings.TrimPrefix(d["organisation (structured data)"]+" | "+line, " | ")
		ents = append(ents, models.Entity{Type: models.EntOrg, Value: name, Basis: "the site's own structured data (schema.org Organization)"})
	}
	// a legal footer: only labelled patterns, never a bare number
	text := extract.Text(home)
	if v := firstMatch(copyrightRe, text); v != "" {
		d["copyright holder"] = v
	}
	if v := firstMatch(ukCompanyNo, text); v != "" {
		d["company number (labelled in the page)"] = v
	}
	if v := firstMatch(vatNo, text); v != "" {
		d["VAT number (labelled in the page)"] = strings.ReplaceAll(strings.ToUpper(v), " ", "")
	}

	// web app manifest
	murl := base + "/manifest.json"
	if m := manifestLink.FindString(home); m != "" {
		if h := hrefAttr.FindStringSubmatch(m); h != nil {
			if bu, err := url.Parse(base + "/"); err == nil {
				if u, err := bu.Parse(strings.TrimSpace(h[1])); err == nil {
					if sameSite(u.Hostname(), domain) || u.Host == bu.Host {
						murl = u.String()
					}
				}
			}
		}
	}
	if mb := readSmall(ctx, c, murl, 256<<10, false); mb != "" {
		var mf struct {
			Name    string `json:"name"`
			Short   string `json:"short_name"`
			Related []struct {
				Platform string `json:"platform"`
				ID       string `json:"id"`
				URL      string `json:"url"`
			} `json:"related_applications"`
		}
		if json.Unmarshal([]byte(mb), &mf) == nil {
			if mf.Name != "" {
				d["web app name"] = mf.Name
			}
			var apps []string
			for _, r := range mf.Related {
				id := strings.TrimSpace(r.ID)
				if id == "" || len(apps) >= 6 {
					continue
				}
				apps = append(apps, r.Platform+":"+id)
				links = append(links, models.InfraLink{A: self, B: "app:" + r.Platform + ":" + id, Kind: "app-package", Key: id, Weight: models.InfraKindWeight("app-package"),
					Sources: []string{"web app manifest"}, Caveat: "the site declares the app; the app store listing was not read, so this does not show who publishes it"})
			}
			if len(apps) > 0 {
				d["related apps (manifest)"] = strings.Join(apps, ", ")
			}
		}
	}

	// crossdomain.xml: domains the site lets read its data
	if cb := readSmall(ctx, c, base+"/crossdomain.xml", 128<<10, false); cb != "" {
		seen := map[string]bool{}
		var trusted []string
		for _, m := range allowAccess.FindAllStringSubmatch(cb, 40) {
			h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(m[1]), "*."))
			r := registrable(h)
			if h == "*" || !hostRe.MatchString(h) || r == self || seen[r] || models.IsSharedPlatform(r) {
				continue
			}
			seen[r] = true
			trusted = append(trusted, r)
			links = append(links, models.InfraLink{A: self, B: r, Kind: "crossdomain-trust", Key: "crossdomain.xml", Weight: models.InfraKindWeight("crossdomain-trust"),
				Sources: []string{"crossdomain.xml"}, Caveat: "a site may trust a partner, a vendor or an unrelated service; one-way and weak"})
		}
		if len(trusted) > 0 {
			sort.Strings(trusted)
			d["trusts (crossdomain.xml)"] = list(trusted, 20)
		}
	}

	// sitemap: the hosts it names (one level of index only, at most 3 children, 200 addresses)
	smap := base + "/sitemap.xml"
	if rb := readSmall(ctx, c, base+"/robots.txt", 128<<10, false); rb != "" {
		for _, l := range strings.Split(rb, "\n") {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(l)), "sitemap:") {
				if u := strings.TrimSpace(l[strings.Index(l, ":")+1:]); strings.HasPrefix(u, "http") {
					if pu, err := url.Parse(u); err == nil && sameSite(pu.Hostname(), domain) {
						// the file is read from the mocked/typed origin, keeping its path
						smap = base + pu.RequestURI()
					}
				}
				break
			}
		}
	}
	hosts := map[string]int{}
	var read func(u string, depth int)
	budget := 200
	read = func(u string, depth int) {
		sb := readSmall(ctx, c, u, 2<<20, false)
		if sb == "" {
			return
		}
		locs := locTag.FindAllStringSubmatch(sb, -1)
		index := strings.Contains(strings.ToLower(sb[:min(len(sb), 500)]), "<sitemapindex")
		for i, m := range locs {
			if index {
				// children are read only from the typed site itself (never a host the file names elsewhere)
				if pu, err := url.Parse(strings.TrimSpace(m[1])); depth == 0 && i < 3 && err == nil &&
					(strings.EqualFold(pu.Hostname(), domain) || strings.EqualFold(pu.Hostname(), "www."+domain)) {
					read(base+pu.RequestURI(), 1)
				}
				continue
			}
			if budget <= 0 {
				return
			}
			budget--
			if pu, err := url.Parse(strings.TrimSpace(m[1])); err == nil && pu.Hostname() != "" {
				hosts[strings.ToLower(pu.Hostname())]++
			}
		}
	}
	read(smap, 0)
	if len(hosts) > 0 {
		var inside, outside []string
		for h, n := range hosts {
			e := fmt.Sprintf("%s (%d)", h, n)
			if sameSite(h, domain) {
				inside = append(inside, e)
			} else {
				outside = append(outside, e)
			}
		}
		sort.Strings(inside)
		sort.Strings(outside)
		d["sitemap hosts"] = list(inside, 15)
		if len(outside) > 0 {
			d["sitemap names other hosts"] = list(outside, 10)
		}
	}

	if len(d) == 1 && len(links) == 0 {
		return
	}
	f := fnd("Operator facts", "web", base+"/", 0.75, d, ents...)
	models.EncodeInfraLinks(&f, links)
	emit(f)
}
