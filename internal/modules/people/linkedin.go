// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/jsonld"
	"github.com/sudosoc/argus/internal/models"
)

// linkedIn reads the *logged-out public view* of LinkedIn profiles: the same
// page anyone sees in a private browser window, which embeds schema.org
// Person data (headline, current and past employers, schools, location,
// photo, about). It reads at most a handful of specific profile URLs, slowly,
// and stops at the first sign of blocking: no login, no CAPTCHA solving, no
// evasion. LinkedIn's terms restrict automated access, so use it only where
// you are entitled to; when LinkedIn refuses, the report lists a manual link.
//
// Profile URLs come from links the operator pasted, plus a few vanity-slug
// guesses derived from the name ("first-last", "firstlast"). A guess is
// accepted only if the page's name matches, so a stranger's profile at the
// same slug is rejected.
func linkedIn(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding), useBrowser bool) {
	type target struct {
		url      string
		explicit bool
	}
	var todo []target
	seen := map[string]bool{}
	for _, l := range t.Links {
		if k := liKey(l); k != "" && !seen[k] {
			seen[k] = true
			todo = append(todo, target{"https://www.linkedin.com/in/" + k + "/", true})
		}
	}
	if w := identity.Words(t.FullName); len(w) >= 2 {
		f, l := w[0], w[len(w)-1]
		for _, slug := range []string{f + "-" + l, f + l} {
			if !seen[slug] {
				seen[slug] = true
				todo = append(todo, target{"https://www.linkedin.com/in/" + slug + "/", false})
			}
		}
	}

	blocked := 0
	var bin string
	if useBrowser {
		var err error
		if bin, err = liFind(); err != nil {
			emit(errFinding("LinkedIn public profile", err.Error()))
			useBrowser = false
		}
	}
	for _, tg := range todo {
		if ctx.Err() != nil {
			return
		}
		if !liWait(ctx) {
			return
		}
		r := readLinkedInPage(ctx, c, tg.url, useBrowser, bin)
		switch r.outcome {
		case liOK:
			blocked = 0
		case liWall:
			emit(wallFinding(tg.url))
			return // a sign-in wall answers every profile the same way: never insist
		case liRefused:
			if useBrowser {
				emit(errFinding("LinkedIn public profile", "headless browser: "+r.err+" ("+tg.url+"). argus does not log in or solve CAPTCHAs: paste the profile text into the Notes box instead"))
				return
			}
			blocked++
			if tg.explicit || blocked == 1 {
				emit(errFinding("LinkedIn public profile", "LinkedIn blocks automated access (HTTP "+strconv.Itoa(r.status)+", "+tg.url+"). argus does not evade this: open the profile yourself and paste its text into the Notes box, or use the manual link"))
			}
			if blocked >= 2 {
				return // never hammer a service that is saying no
			}
			continue
		default:
			if tg.explicit && ctx.Err() == nil { // a link the operator typed that gave nothing must not vanish silently
				msg := "the LinkedIn address you gave could not be read (" + tg.url + ")"
				if r.status != 0 {
					msg += ": HTTP " + strconv.Itoa(r.status)
				} else if r.err != "" {
					msg += ": " + r.err
				}
				emit(errFinding("LinkedIn public profile", msg))
			}
			continue
		}
		persons := jsonld.Persons(r.body)
		if len(persons) == 0 {
			continue
		}
		p := persons[0]
		if !tg.explicit && !nameMatches(p.Name, t.FullName) {
			continue // a guessed slug that belongs to someone else
		}
		rec := linkedInRecord(p, extract.ParseMeta(r.body), r.final, tg.url)
		emit(finding("LinkedIn public profile", "identity", 0.9, rec, t))
	}
}

// Seams for tests: how a LinkedIn page is fetched, how the browser is found and how it renders a page. Production uses the HTTP
// client and the operator's own browser (browser package: fresh empty profile, no cookies, never signed in).
var (
	liGet = func(ctx context.Context, c *httpx.Client, u string) (int, string, string, error) {
		resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second, MaxBody: 3 << 20, Headers: map[string]string{"Accept-Language": "en-US,en;q=0.9"}})
		if err != nil {
			return 0, "", "", err
		}
		return resp.StatusCode, string(resp.Body), resp.FinalURL, nil
	}
	liFind  = browser.Find
	liDump  = browser.DumpDOM
	liPause = 1500 * time.Millisecond
)

// Outcomes of reading one LinkedIn page.
const (
	liOK      = "ok"      // a page was read (it may still hold no profile)
	liWall    = "sign_in" // LinkedIn answered with its sign-in wall
	liRefused = "refused" // LinkedIn refused the request (999, 429, 403) and no browser could read it
	liOther   = "other"   // not found, network error, another status
)

type liPage struct {
	outcome, body, final, err string
	status                    int
}

// readLinkedInPage reads one public profile page: with the HTTP client first, and, when LinkedIn refuses it and the operator chose the
// browser option, with the operator's own browser (logged out, default settings). A sign-in wall is reported as such, never bypassed.
func readLinkedInPage(ctx context.Context, c *httpx.Client, u string, useBrowser bool, bin string) liPage {
	status, body, final, err := liGet(ctx, c, u)
	if err != nil {
		return liPage{outcome: liOther, err: err.Error()}
	}
	if final == "" {
		final = u
	}
	switch status {
	case 200:
		if authWall(final, body) {
			return liPage{outcome: liWall, status: status}
		}
		return liPage{outcome: liOK, body: body, final: final, status: status}
	case 429:
		// "too many requests" is a limit: asking again with another client would go around it
		return liPage{outcome: liRefused, status: status, err: "LinkedIn answered: too many requests"}
	case 999, 403:
		// The Go client is refused by TLS fingerprint. With the browser option, ask the operator's own real browser for the same
		// public page (default settings, no login, no stealth). A sign-in wall ends it.
		if useBrowser && bin != "" {
			dom, berr := liDump(ctx, bin, u)
			if berr == nil {
				return liPage{outcome: liOK, body: dom, final: u, status: 200}
			}
			if errors.Is(berr, browser.ErrBlocked) {
				return liPage{outcome: liWall, status: status}
			}
			return liPage{outcome: liRefused, status: status, err: berr.Error()}
		}
		return liPage{outcome: liRefused, status: status}
	}
	return liPage{outcome: liOther, status: status}
}

// authWall reports whether LinkedIn answered with its sign-in wall instead of the public profile.
func authWall(final, body string) bool {
	f := strings.ToLower(final)
	if strings.Contains(f, "/authwall") || strings.Contains(f, "/login") || strings.Contains(f, "/signup") || strings.Contains(f, "/uas/") {
		return true
	}
	return browser.Blocked(body)
}

// wallFinding is the gap a LinkedIn sign-in wall leaves. The sentence is fixed (the interface translates it); the address is a value.
func wallFinding(u string) models.Finding {
	f := errFinding("LinkedIn public profile", "LinkedIn showed a sign-in wall instead of the public profile ("+u+"): nothing was read. ARGUS never signs in or uses cookies; open the profile yourself and paste its text into the Notes box.")
	f.URL = u
	f.Details["access"] = "sign_in"
	f.Details["url"] = u
	return f
}

func linkedInRecord(p jsonld.Person, meta extract.Meta, finalURL, asked string) models.Record {
	u := finalURL
	if i := strings.IndexAny(u, "?#"); i > 0 {
		u = u[:i]
	}
	if !strings.Contains(u, "linkedin.com/in/") {
		u = asked
	}
	rec := models.Record{Platform: "LinkedIn", URL: u, Self: true, Name: p.Name, Roles: p.JobTitles, Location: p.Location,
		Photo: p.Image, Bio: p.Description, Interests: p.KnowsAbout, IDs: map[string]string{}}
	if rec.Name == "" {
		rec.Name = strings.TrimSpace(strings.SplitN(strings.TrimSuffix(meta.Title, " | LinkedIn"), " - ", 2)[0])
	}
	if parts := strings.SplitN(strings.TrimSuffix(meta.Title, " | LinkedIn"), " - ", 2); len(parts) == 2 {
		rec.Headline = strings.TrimSpace(parts[1])
	}
	for _, o := range p.WorksFor {
		rec.Employers = appendUniq(rec.Employers, o.Name)
		if rec.Location == "" && o.Location != "" {
			rec.Location = o.Location
		}
	}
	for _, o := range p.Alumni {
		if o.School {
			rec.Education = appendUniq(rec.Education, o.Name)
		} else {
			rec.Employers = appendUniq(rec.Employers, o.Name) // past employer
		}
	}
	for _, l := range p.Languages {
		rec.Interests = appendUniq(rec.Interests, "speaks "+l)
	}
	for _, s := range p.SameAs {
		if !strings.Contains(s, "linkedin.com") {
			rec.Websites = appendUniq(rec.Websites, s)
		}
	}
	if k := liKey(u); k != "" {
		rec.IDs["linkedin"] = k
	}
	return rec
}

// liKey extracts the vanity slug from a LinkedIn profile URL.
func liKey(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), "linkedin.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && parts[0] == "in" && parts[1] != "" {
		return strings.ToLower(parts[1])
	}
	return ""
}

func appendUniq(s []string, v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return s
	}
	for _, x := range s {
		if strings.EqualFold(x, v) {
			return s
		}
	}
	return append(s, v)
}
