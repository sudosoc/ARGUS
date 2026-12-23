// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// ProjectDiscovery wrappers (MIT, Go). The command lines were taken from each program's own --help; the parsers are tested on
// sample lines written from the programs' documented JSON field names, not on a live run.

const (
	crawlMaxPages = 100 // the most addresses kept from one crawl
	crawlDepth    = "2"
)

func discoveryTools() []*Tool {
	return []*Tool{
		{
			// dnsx resolves the typed domain only: A, AAAA, CNAME, MX, NS, TXT.
			Name: "dnsx", Binary: "dnsx", Requires: []string{"domain"}, Timeout: 90 * time.Second,
			Args: func(in Inputs) [][]string {
				return [][]string{{"-silent", "-json", "-nc", "-a", "-aaaa", "-cname", "-mx", "-ns", "-txt", "-resp", "-retry", "2", "-l", in.Domain}}
			},
			Parse: parseDnsx,
		},
		{
			// amass enum: passive is Amass v4's default (the -passive flag is deprecated), so no active probing, zone transfers or
			// brute force is requested. It reads public data sources for subdomains of the typed domain, for at most 3 minutes.
			Name: "amass", Binary: "amass", Requires: []string{"domain"}, Timeout: 240 * time.Second,
			Args: func(in Inputs) [][]string {
				return [][]string{{"enum", "-d", in.Domain, "-nocolor", "-timeout", "3"}}
			},
			Parse: parseAmass,
		},
		{
			// httpx probes the typed domain's web front: status, title, server, technologies.
			Name: "httpx", Binary: "httpx", Requires: []string{"domain"}, Timeout: 120 * time.Second,
			Args: func(in Inputs) [][]string {
				return [][]string{{"-silent", "-json", "-nc", "-sc", "-title", "-server", "-td", "-ip", "-cdn", "-fr", "-timeout", "10", "-retries", "1", "-rl", "5", "-u", in.Domain}}
			},
			Parse: parseHttpx,
		},
		{
			// katana: a small crawl of the typed domain only (depth 2, host-only scope, 2 fetchers, 5 requests a second, one
			// minute). It is skipped when the site's robots.txt asks all crawlers to stay out.
			Name: "katana", Binary: "katana", Requires: []string{"domain"}, Timeout: 100 * time.Second,
			Args: func(in Inputs) [][]string {
				return [][]string{{"-u", "https://" + in.Domain, "-d", crawlDepth, "-fs", "fqdn", "-c", "2", "-rl", "5", "-ct", "60s", "-timeout", "10", "-retry", "1", "-silent", "-nc"}}
			},
			Guard: robotsGuard,
			Parse: parseKatana,
		},
	}
}

// robotsGuard returns why a crawl must not run: robots.txt closes the whole site to every crawler.
func robotsGuard(ctx context.Context, c *httpx.Client, in Inputs) string {
	if c == nil {
		return ""
	}
	resp, err := c.Do(ctx, httpx.Request{URL: "https://" + in.Domain + "/robots.txt", Timeout: 10 * time.Second, MaxBody: 256 << 10})
	if err != nil || resp.StatusCode != 200 {
		return ""
	}
	if robotsClosesAll(string(resp.Body)) {
		return "robots.txt asks all crawlers to stay out of the whole site: not crawled"
	}
	return ""
}

// robotsClosesAll reports whether the "User-agent: *" group disallows "/".
func robotsClosesAll(txt string) bool {
	star, inRules := false, false // consecutive User-agent lines form one group; a rule line closes the list of agents
	for _, l := range strings.Split(txt, "\n") {
		if i := strings.Index(l, "#"); i >= 0 {
			l = l[:i]
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if inRules {
				star, inRules = false, false
			}
			star = star || v == "*"
		case "disallow":
			inRules = true
			if star && v == "/" {
				return true
			}
		case "allow", "crawl-delay":
			inRules = true
		}
	}
	return false
}

func parseDnsx(in Inputs, _ []string, out string) []models.Finding {
	type rec struct {
		Host  string   `json:"host"`
		A     []string `json:"a"`
		AAAA  []string `json:"aaaa"`
		CNAME []string `json:"cname"`
		MX    []string `json:"mx"`
		NS    []string `json:"ns"`
		TXT   []string `json:"txt"`
	}
	d := map[string]string{}
	add := func(k string, v []string) {
		if len(v) > 0 {
			d[k] = strings.Join(v, ", ")
		}
	}
	var n int
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var r rec
		if json.Unmarshal([]byte(l), &r) != nil || !strings.EqualFold(strings.TrimSuffix(r.Host, "."), in.Domain) {
			continue
		}
		n++
		add("A", r.A)
		add("AAAA", r.AAAA)
		add("CNAME", r.CNAME)
		add("MX", r.MX)
		add("NS", r.NS)
		add("TXT", r.TXT)
	}
	if n == 0 || len(d) == 0 {
		return nil
	}
	return []models.Finding{finding("dnsx "+in.Domain, "network", "", 0.85, d)}
}

func parseHttpx(in Inputs, _ []string, out string) []models.Finding {
	type rec struct {
		URL       string      `json:"url"`
		Title     string      `json:"title"`
		Status    int         `json:"status_code"`
		Webserver string      `json:"webserver"`
		Tech      []string    `json:"tech"`
		Host      string      `json:"host"`
		A         []string    `json:"a"`
		CDN       interface{} `json:"cdn"`
		CDNName   string      `json:"cdn_name"`
		Location  string      `json:"location"`
	}
	var fs []models.Finding
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var r rec
		if json.Unmarshal([]byte(l), &r) != nil || r.URL == "" {
			continue
		}
		d := map[string]string{}
		set := func(k, v string) {
			if v = strings.TrimSpace(v); v != "" {
				d[k] = v
			}
		}
		if r.Status > 0 {
			set("status", strconv.Itoa(r.Status))
		}
		set("title", r.Title)
		set("server", r.Webserver)
		set("technologies", strings.Join(r.Tech, ", "))
		set("address", strings.Join(append([]string{}, r.A...), ", "))
		if r.Host != "" && len(r.A) == 0 {
			set("address", r.Host)
		}
		set("cdn", r.CDNName)
		set("redirects to", r.Location)
		fs = append(fs, finding("httpx "+r.URL, "web", r.URL, 0.85, d))
	}
	return fs
}

// fileExt are the kinds of files a crawl lists on their own: documents, archives, backups and configuration.
var fileExt = map[string]bool{"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true, "csv": true, "txt": true, "zip": true, "gz": true,
	"tar": true, "7z": true, "rar": true, "sql": true, "bak": true, "old": true, "log": true, "xml": true, "json": true, "env": true, "conf": true, "cfg": true, "ini": true, "yml": true, "yaml": true}

func parseKatana(in Inputs, _ []string, out string) []models.Finding {
	seen := map[string]bool{}
	var pages, files []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		u, err := url.Parse(l)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(strings.TrimPrefix(u.Hostname(), "www."), strings.TrimPrefix(in.Domain, "www.")) || seen[l] {
			continue
		}
		seen[l] = true
		if len(pages) >= crawlMaxPages {
			break
		}
		pages = append(pages, l)
		if i := strings.LastIndex(u.Path, "."); i >= 0 && fileExt[strings.ToLower(u.Path[i+1:])] {
			files = append(files, l)
		}
	}
	if len(pages) == 0 {
		return nil
	}
	sort.Strings(files)
	d := map[string]string{"addresses": strconv.Itoa(len(pages)), "limit": "at most " + strconv.Itoa(crawlMaxPages) + " addresses kept, depth " + crawlDepth + ", this host only",
		"pages": util.Clip(strings.Join(pages, "\n"), 20000)}
	if len(files) > 0 {
		d["files"] = strings.Join(files, "\n")
		d["files found"] = strconv.Itoa(len(files))
	}
	return []models.Finding{finding("katana "+in.Domain, "web", "https://"+in.Domain, 0.8, d)}
}

// parseAmass keeps the host names under the typed domain. Amass prints one finding per line with the name first, optionally followed
// by record data, so every token that ends in ".<domain>" (or is the domain) is taken, whatever the exact layout of the line.
func parseAmass(in Inputs, _ []string, out string) []models.Finding {
	dom := strings.ToLower(in.Domain)
	seen := map[string]bool{}
	var hosts []string
	for _, tok := range strings.FieldsFunc(strings.ToLower(out), func(r rune) bool {
		return !(r == '.' || r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z'))
	}) {
		tok = strings.Trim(tok, ".")
		if (tok == dom || strings.HasSuffix(tok, "."+dom)) && !seen[tok] && len(hosts) < maxItems {
			seen[tok] = true
			hosts = append(hosts, tok)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	sort.Strings(hosts)
	return []models.Finding{finding("amass "+in.Domain, "subdomain", "", 0.75,
		map[string]string{"count": strconv.Itoa(len(hosts)), "subdomains": strings.Join(hosts, ", "), "mode": "passive (public data sources only)"})}
}
