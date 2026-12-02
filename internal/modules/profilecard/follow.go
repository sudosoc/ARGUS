// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/url"
	"strings"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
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
		if h == "" || isSocialHost(h) || strings.Contains(h, "carrd.co") {
			continue
		}
		doc, final, ok := fetchPublic(ctx, c, l)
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
			f.Entities = append(f.Entities, models.Entity{Type: models.EntDomain, Value: h, Strong: true})
			for _, p := range extract.Social(all) {
				if p.Handle != "" {
					f.Entities = append(f.Entities, models.Entity{Type: models.EntUsername, Value: p.Handle, Strong: true})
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

// fetchPublic gets a page from a public host, following up to three redirects by hand.
func fetchPublic(ctx context.Context, c *httpx.Client, raw string) (doc, final string, ok bool) {
	cur := raw
	for hop := 0; hop < 4; hop++ {
		if err := media.CheckURL(ctx, cur); err != nil {
			return "", "", false
		}
		resp, err := c.Do(ctx, httpx.Request{URL: rewrite(cur), NoRedirect: true, Timeout: 15e9, MaxBody: 1 << 20,
			Headers: map[string]string{"Accept": "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5"}})
		if err != nil {
			return "", "", false
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return "", "", false
			}
			next, err := url.Parse(cur)
			if err != nil {
				return "", "", false
			}
			ref, err := next.Parse(loc)
			if err != nil {
				return "", "", false
			}
			cur = ref.String()
			continue
		}
		if resp.StatusCode != 200 {
			return "", "", false
		}
		return string(resp.Body), cur, true
	}
	return "", "", false
}

// norm reduces an address to host and path for comparison.
func norm(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Hostname() == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.") + strings.TrimRight(strings.ToLower(p.EscapedPath()), "/")
}

// linksBack reports whether any of the page's links is this profile.
func linksBack(links []string, sp spec, handle, profileURL string) bool {
	want := norm(profileURL)
	h := strings.ToLower(handle)
	for _, l := range links {
		n := norm(l)
		if n == "" {
			continue
		}
		if n == want {
			return true
		}
		// the same network and the same handle (instagram.com/handle/, x.com/@handle, t.me/handle…)
		if strings.Contains(n, strings.ToLower(strings.SplitN(hostOf(profileURL), ".", 2)[0])) && (strings.HasSuffix(n, "/"+h) || strings.HasSuffix(n, "/@"+h)) {
			return true
		}
	}
	return false
}
