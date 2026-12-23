// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// maxSites is how many of the sites a profile links to are read (one page each).
const maxSites = 2

// followLinks reads the personal site(s) a profile links to, and checks whether the site links back to the profile.
//
// A profile can link to anyone's site, so what the site says is only trusted when it points back to the profile
// ("verified both ways", the way rel="me" works): then its other accounts and its contact addresses are added to the
// record. Otherwise they are listed as leads only. Every address is checked to be a public host before it is asked for, and
// redirects are followed by hand with the same check, so a bio cannot make ARGUS read an internal address.
func followLinks(ctx context.Context, c *httpx.Client, f *models.Finding, sp spec, handle string, links []string) {
	if f.Record == nil {
		return
	}
	read := 0
	for _, l := range links {
		if read >= maxSites {
			break
		}
		h := hostOf(l)
		if h == "" || isSocialHost(h) || hostedPage(h) {
			continue // a platform page or a shortener is not the person's own site: its domain and footer links are the platform's
		}
		doc, final, ev, ok := fetchPublic(ctx, c, l)
		f.Evidence = append(f.Evidence, ev)
		read++
		if !ok {
			continue
		}
		meta := extract.ParseMeta(doc)
		all := append(extract.Links(doc, final), relMe(doc)...)
		back := linksBack(all, sp, handle, f.URL)
		d := f.Details
		label := "site " + h
		if meta.Title != "" {
			d[label] = strings.TrimSpace(meta.Title)
			if meta.Description != "" {
				d[label] += " — " + clip(meta.Description, 160)
			}
		} else {
			d[label] = "read"
		}
		var socials []string
		for _, p := range extract.Social(all) {
			socials = append(socials, p.Platform+": "+p.Handle)
			f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: p.URL})
		}
		if len(socials) > 0 {
			d[label+" links to"] = strings.Join(first(socials, 10), " · ")
		}
		emails := extract.Emails(extract.Text(doc))
		if back {
			d["verified by their own site"] = "yes: " + h + " links back to this profile"
			f.Confidence = 0.9
			for _, e := range emails {
				f.Record.Emails = append(f.Record.Emails, e)
				f.Entities = append(f.Entities, models.Entity{Type: models.EntEmail, Value: e})
			}
			for _, p := range extract.Social(all) {
				f.Record.Websites = append(f.Record.Websites, p.URL)
			}
			f.Record.Websites = append(f.Record.Websites, l)
			// What a verified site declares is worth following: its domain, and the handles of its accounts.
			f.Entities = append(f.Entities, models.Entity{Type: models.EntDomain, Value: h, Strong: true, Basis: "a bio site that links back to the profile"})
			for _, p := range extract.Social(all) {
				if p.Handle != "" {
					f.Entities = append(f.Entities, models.Entity{Type: models.EntUsername, Value: p.Handle, Strong: true, Basis: "an account listed on a bio site that links back to the profile"})
				}
			}
		} else {
			if len(emails) > 0 {
				d[label+" e-mail (not confirmed)"] = strings.Join(first(emails, 4), ", ")
			}
			d[label+" back-link"] = "the site does not link back to this profile, so what it says is not attributed to it"
		}
	}
}

// fetchPublic reads a page from a public host through the shared fetcher and returns its evidence.
func fetchPublic(ctx context.Context, c *httpx.Client, raw string) (doc, final string, ev models.Evidence, ok bool) {
	pg := fetch.For(c).Get(ctx, raw, fetch.Options{Timeout: 15 * time.Second, MaxBody: 1 << 20, Module: "profilecard"})
	return string(pg.Body), pg.Final, pg.Evidence, pg.Access == fetch.OK
}

// norm reduces an address to host and path for comparison.
func norm(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Hostname() == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.") + strings.TrimRight(strings.ToLower(p.EscapedPath()), "/")
}

// netAlias maps hosts of one network to a single name.
var netAlias = map[string]string{"twitter.com": "x.com", "threads.com": "threads.net", "telegram.me": "t.me", "fb.com": "facebook.com", "mobile.twitter.com": "x.com"}

func netOf(host string) string {
	if a, ok := netAlias[host]; ok {
		return a
	}
	return registrable(host)
}

// linksBack reports whether any of the page's links is this profile: the same address (with the same query when the profile's
// own address has one), or the same handle on the same network. A handle on another site, or another member number on a
// forum, is not a link back.
func linksBack(links []string, sp spec, handle, profileURL string) bool {
	pu, err := url.Parse(profileURL)
	if err != nil || pu.Hostname() == "" {
		return false
	}
	h, host := strings.ToLower(handle), hostOf(profileURL)
	ownHost := h != "" && strings.HasPrefix(host, h+".") // handle.tumblr.com: the host is the account
	for _, l := range links {
		u, err := url.Parse(l)
		if err != nil || u.Hostname() == "" {
			continue
		}
		if ownHost {
			if hostOf(l) == host {
				return true
			}
			continue
		}
		n := norm(l)
		if n == norm(profileURL) && (pu.RawQuery == "" || u.RawQuery == pu.RawQuery) {
			return true
		}
		if pu.RawQuery == "" && h != "" && netOf(hostOf(l)) == netOf(host) && (strings.HasSuffix(n, "/"+h) || strings.HasSuffix(n, "/@"+h)) {
			return true
		}
	}
	return false
}

// hostedPage reports whether a host is a link-in-bio platform or a shortener: the person's page on it is not "their own site",
// and the platform's own domain and footer accounts must never become leads.
func hostedPage(h string) bool {
	if shorteners[h] {
		return true
	}
	for _, s := range []string{"beacons.ai", "bio.link", "about.me", "lnk.bio", "solo.to", "taplink.cc", "campsite.bio", "patreon.com", "ko-fi.com", "linktr.ee", "carrd.co", "bit.ly"} {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}
