// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/probe"
	"github.com/sudosoc/argus/internal/util"
)

var contactPage = regexp.MustCompile(`(?i)/(contact|contact-us|contactus|about|about-us|team|impressum|legal|imprint|kontakt|company)(/|\.html?|\.php)?$`)

var interestingPath = regexp.MustCompile(`(?i)(admin|login|backup|private|secret|staging|internal|\.git|config|upload|api|dashboard|wp-admin|phpmyadmin|cgi-bin|install|test|old|tmp|dev)`)

func fetch(ctx context.Context, c *httpx.Client, u string, timeout time.Duration) (*httpx.Response, bool) {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: timeout})
	if err != nil || resp.StatusCode != 200 {
		return resp, false
	}
	return resp, true
}

func webJob(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	w, err := probe.FetchWeb(ctx, c, domain)
	if err != nil {
		// Many domains only serve www.
		if w, err = probe.FetchWeb(ctx, c, "www."+domain); err != nil {
			if ctx.Err() == nil {
				emit(errFinding("Website", "web", err))
			}
			return
		}
	}

	host := domain
	if u, err := url.Parse(w.FinalURL); err == nil && u.Host != "" {
		host = u.Hostname()
	}
	site := map[string]string{"requested": w.URL, "final URL": w.FinalURL, "status": strconv.Itoa(w.Status)}
	util.Put(site, "title", w.Meta.Title)
	util.Put(site, "description", w.Meta.Description)
	util.Put(site, "og:site_name", w.Meta.OGSiteName)
	util.Put(site, "author", w.Meta.Author)
	util.Put(site, "keywords", w.Meta.Keywords)
	util.Put(site, "canonical", w.Meta.Canonical)
	util.Put(site, "server", w.Header.Get("Server"))
	offSite := !sameSite(host, domain)
	parked := !offSite && pagecheck.Page(w.Body, "") == pagecheck.Parked
	if offSite {
		site["note"] = "redirects to another site (" + host + "); its contents were not attributed to " + domain
	} else if parked {
		site["note"] = "the page looks parked or unavailable; its contents were not attributed to " + domain
	}
	emit(fnd("Website", "web", w.FinalURL, 0.95, site))
	if offSite || parked {
		return
	}

	if tech := extract.Tech(w.Header, w.Body); len(tech) > 0 {
		emit(fnd("Technology stack", "tech", "", 0.7, map[string]string{"detected": strings.Join(tech, ", ")}))
	}

	https := strings.HasPrefix(w.FinalURL, "https://")
	present, missing := probe.SecurityHeaders(w.Header, https)
	sec := map[string]string{}
	util.Put(sec, "present", strings.Join(present, ", "))
	util.Put(sec, "missing", strings.Join(missing, ", "))
	if !https {
		sec["transport"] = "site does not redirect to HTTPS"
	}
	if len(sec) > 0 {
		emit(fnd("Security headers", "security", "", 0.9, sec))
	}

	if cookies := cookieSummary(w.Header); cookies != "" {
		emit(fnd("Cookies set on first request", "web", "", 0.8, map[string]string{"cookies": cookies}))
	}

	faviconFinding(ctx, c, w.FinalURL, w.Body, emit)

	if ids := extract.TrackingIDs(w.Body); len(ids) > 0 {
		d := map[string]string{"note": "the same tracking ID on another site suggests the same owner"}
		for k, v := range ids {
			d[k] = strings.Join(v, ", ")
		}
		emit(fnd("Analytics / tracking IDs", "tracking", "", 0.85, d))
	}

	// ---- gather text from the home page and a few contact-style pages ----
	pages := map[string]string{w.FinalURL: w.Body}
	links := extract.Links(w.Body, w.FinalURL)
	extra := 0
	for _, l := range links {
		u, err := url.Parse(l)
		if err != nil || !sameSite(u.Hostname(), domain) || !contactPage.MatchString(u.Path) || extra >= 3 {
			continue
		}
		if _, dup := pages[l]; dup {
			continue
		}
		if r, ok := fetch(ctx, c, l, 10*time.Second); ok {
			pages[l] = string(r.Body)
			extra++
			links = append(links, extract.Links(string(r.Body), l)...)
		}
	}

	emails := map[string]string{} // email -> page
	phones := map[string]string{}
	for p, body := range pages {
		for _, e := range extract.Emails(body) {
			emails[e] = p
		}
		for _, ph := range extract.Phones(body) {
			phones[ph] = p
		}
	}
	if len(emails) > 0 || len(phones) > 0 {
		d := map[string]string{"pages scanned": strconv.Itoa(len(pages))}
		var ents []models.Entity
		var el, pl []string
		for e := range emails {
			el = append(el, e)
			at := strings.LastIndexByte(e, '@')
			ents = append(ents, models.Entity{Type: models.EntEmail, Value: e, Strong: at > 0 && sameSite(e[at+1:], domain)})
		}
		for p := range phones {
			pl = append(pl, p)
			ents = append(ents, models.Entity{Type: models.EntPhone, Value: p})
		}
		sort.Strings(el)
		sort.Strings(pl)
		util.Put(d, "emails", strings.Join(el, ", "))
		util.Put(d, "phones", strings.Join(pl, ", "))
		emit(fnd("Contact details on the website", "contact", w.FinalURL, 0.85, d, ents...))
	}

	for _, p := range extract.Social(links) {
		// On a social platform's own site, every navigation link would match.
		if pu, err := url.Parse(p.URL); err == nil && sameSite(pu.Hostname(), domain) {
			continue
		}
		d := map[string]string{"platform": p.Platform, "handle": p.Handle}
		emit(fnd(p.Platform+": "+p.Handle, "social-links", p.URL, 0.8, d,
			models.Entity{Type: models.EntUsername, Value: p.Handle}))
	}

	personData(ctx, c, w, links, emit)

	// ---- well-known files ------------------------------------------------
	base := "https://" + host
	if !https {
		base = "http://" + host
	}
	if r, ok := fetch(ctx, c, base+"/robots.txt", 8*time.Second); ok && !strings.Contains(strings.ToLower(string(r.Body[:min(len(r.Body), 200)])), "<html") {
		var dis, maps []string
		for _, line := range strings.Split(string(r.Body), "\n") {
			line = strings.TrimSpace(line)
			low := strings.ToLower(line)
			switch {
			case strings.HasPrefix(low, "disallow:"):
				p := strings.TrimSpace(line[len("disallow:"):])
				if p != "" && p != "/" && interestingPath.MatchString(p) {
					dis = append(dis, p)
				}
			case strings.HasPrefix(low, "sitemap:"):
				maps = append(maps, strings.TrimSpace(line[len("sitemap:"):]))
			}
		}
		d := map[string]string{}
		util.Put(d, "interesting Disallow paths", list(dis, 30))
		util.Put(d, "sitemaps", strings.Join(maps, ", "))
		if len(d) > 0 {
			emit(fnd("robots.txt", "web", base+"/robots.txt", 0.8, d))
		}
	}
	for _, p := range []string{"/.well-known/security.txt", "/security.txt"} {
		r, ok := fetch(ctx, c, base+p, 8*time.Second)
		if !ok || strings.Contains(strings.ToLower(string(r.Body[:min(len(r.Body), 200)])), "<html") {
			continue
		}
		d := map[string]string{}
		var ents []models.Entity
		for _, line := range strings.Split(string(r.Body), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok {
				continue
			}
			k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
			switch k {
			case "contact", "policy", "expires", "encryption", "acknowledgments", "preferred-languages":
				if old := d[k]; old != "" {
					d[k] = old + ", " + v
				} else {
					d[k] = v
				}
				if k == "contact" && strings.HasPrefix(strings.ToLower(v), "mailto:") {
					addr := strings.ToLower(strings.TrimPrefix(v[7:], "//"))
					// a contact at another site (a disclosure service) is not the owner's own address
					at := strings.LastIndexByte(addr, '@')
					ents = append(ents, models.Entity{Type: models.EntEmail, Value: addr, Strong: at > 0 && sameSite(addr[at+1:], domain)})
				}
			}
		}
		if len(d) > 0 {
			emit(fnd("security.txt", "contact", base+p, 0.9, d, ents...))
		}
		break
	}
	if r, ok := fetch(ctx, c, base+"/humans.txt", 8*time.Second); ok && !strings.Contains(strings.ToLower(string(r.Body[:min(len(r.Body), 200)])), "<html") {
		txt := strings.TrimSpace(string(r.Body))
		if len(txt) > 5000 {
			txt = txt[:5000] + "…"
		}
		if txt != "" {
			emit(fnd("humans.txt", "contact", base+"/humans.txt", 0.6, map[string]string{"content": txt}))
		}
	}
}

func cookieSummary(h http.Header) string {
	var out []string
	for _, c := range (&http.Response{Header: h}).Cookies() {
		flags := []string{}
		if !c.Secure {
			flags = append(flags, "no-Secure")
		}
		if !c.HttpOnly {
			flags = append(flags, "no-HttpOnly")
		}
		s := c.Name
		if len(flags) > 0 {
			s += " (" + strings.Join(flags, ",") + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}
