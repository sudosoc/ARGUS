// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package pagecheck decides whether a fetched public page is really somebody's profile.
//
// Many sites answer a profile address that has no account with a sign-up page, a log-in page, a marketing landing page
// or a parked page, all with HTTP 200 and the typed handle echoed in the address. Nothing read from such a page may
// become a person's name, a picture, a candidate or an account. Every collector that turns a page into a name or a
// picture asks this package first, so the rule lives in one place.
package pagecheck

import (
	"html"
	"net/url"
	"regexp"
	"strings"

	"github.com/sudosoc/argus/internal/extract"
)

// Reason names why a page was rejected ("" means it looks like a profile).
type Reason string

const (
	OK       Reason = ""
	Signup   Reason = "sign-up page"
	Login    Reason = "log-in page"
	Landing  Reason = "marketing landing page"
	Missing  Reason = "no such account (soft 404)"
	Parked   Reason = "parked or unavailable page"
	Wall     Reason = "bot check or suspension page"
	SiteOnly Reason = "title is only the site's own name"
)

var (
	// A title that is only an action or a navigation label, with an optional "| Site" tail.
	actionTitle = regexp.MustCompile(`(?i)^\s*(sign ?up|sign ?in|log ?in|log ?on|register|registration|create (an |your )?(free )?(account|profile)|join( now| us| today)?|get started|welcome( back)?|home(page)?|index|untitled( document)?|forgot (your )?password|reset (your )?password|вход|регистрация|iniciar sesi[oó]n|registrarse|connexion|inscription|anmelden|registrieren)\s*([|\-–—·:•].*)?$`)
	loginWords  = regexp.MustCompile(`(?i)\b(log ?in|sign ?in)\b`)
	signupWords = regexp.MustCompile(`(?i)\b(sign ?up|register|create (an |your )?(free )?account|join (now|us|today))\b`)
	// Marketing copy of the platform itself.
	landing = regexp.MustCompile(`(?i)(landing page|drives your sales|link[- ]in[- ]bio (tool|page builder)|create your (own |free )?(page|profile|site|website|account)|build your (own |free )?(page|site|website|brand)|one link for everything|all (of )?your links in one|start (for free|your free)|get your (own |free )?(page|link)|free (website|page) builder|sell (your )?(products|music|merch)|grow your (audience|business|brand)|join (millions|thousands)|download the app)`)
	// The site says the account or page is not there.
	missing = regexp.MustCompile(`(?i)((user|profile|page|account|member|player|channel|artist|store|shop)s? (was |is |has )?(not found|doesn.?t exist|does not exist|unavailable|no longer available|not available|been (deleted|removed|suspended))|no such (user|profile|member|account)|^\s*404\b|\b404\b\s*[-–|·:]|[-–|·:]\s*404\s*$|page not found|not found\s*[-–|·]|can.?t be found|couldn.?t find|could not be found|isn.?t available|n.existe pas|não existe|no existe|nicht gefunden|available for registration|claim this (name|username|handle)|username (is )?available)`)
	parked  = regexp.MustCompile(`(?i)(domain (is )?(for sale|parked)|buy this domain|this domain (is|may be) for sale|parked (domain|page)|coming soon|under construction|website (is )?(expired|suspended)|account (has been )?suspended|default web ?site page|index of /|it works!|welcome to nginx|apache2 (ubuntu )?default)`)
	wall    = regexp.MustCompile(`(?i)(just a moment|making sure you.?re not a bot|security verification|attention required|access denied|ddos-guard|crowdsec|verify you are (a )?human|are you a robot|captcha|checking your browser|403 forbidden|error 1020|request blocked)`)
)

// clean turns a title into plain text.
func clean(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(strings.TrimSpace(s))), " ")
}

// stripSite removes the site's own name from either end of a title ("Jane Roe | Medium").
func stripSite(t, site string) string {
	t = clean(t)
	site = strings.ToLower(strings.TrimSpace(site))
	if site == "" {
		return t
	}
	for _, sep := range []string{" | ", " – ", " - ", " — ", " · ", " • ", ": "} {
		if i := strings.Index(t, sep); i > 0 {
			head, tail := t[:i], t[i+len(sep):]
			switch {
			case strings.Contains(strings.ToLower(tail), site):
				return strings.TrimSpace(head)
			case strings.Contains(strings.ToLower(head), site):
				return strings.TrimSpace(tail)
			}
		}
	}
	return t
}

// Title judges a page title (and optionally its description) for the given site. A title that is only an action
// ("Sign Up", "Login"), the site's own name, an error or marketing copy never describes a person.
func Title(title, desc, site string) Reason {
	t := clean(title)
	d := clean(desc)
	if t == "" && d == "" {
		return OK // nothing to judge by; callers still require a name before they use it
	}
	for _, s := range []string{t, stripSite(t, site)} {
		if s == "" {
			continue
		}
		switch {
		case wall.MatchString(s):
			return Wall
		case actionTitle.MatchString(s):
			if loginWords.MatchString(s) && !signupWords.MatchString(s) {
				return Login
			}
			return Signup
		case missing.MatchString(s):
			return Missing
		case parked.MatchString(s):
			return Parked
		}
	}
	if st := stripSite(t, site); st != "" && site != "" && strings.EqualFold(st, strings.TrimSpace(site)) {
		return SiteOnly
	}
	if landing.MatchString(t) || landing.MatchString(d) {
		return Landing
	}
	if len(d) > 0 && len(d) < 400 && (parked.MatchString(d) || missing.MatchString(d)) {
		if parked.MatchString(d) {
			return Parked
		}
		return Missing
	}
	return OK
}

// Page judges a whole document: title, Open Graph title, description and the page's visible headline.
func Page(doc, site string) Reason {
	m := extract.ParseMeta(doc)
	for _, t := range []string{m.Title, m.OGTitle} {
		if r := Title(t, m.Description, site); r != OK {
			return r
		}
	}
	if h := firstHeading(doc); h != "" && m.OGTitle == "" {
		if r := Title(h, "", site); r != OK && r != Landing {
			return r
		}
	}
	return OK
}

// ownerPath marks addresses that name a user's own upload.
var ownerPath = regexp.MustCompile(`(?i)(avatar|profile|user|photo|picture|portrait|pfp|member|headshot|upload)`)

var h1Re = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)

func firstHeading(doc string) string {
	if m := h1Re.FindStringSubmatch(doc); m != nil {
		return clean(tagRe.ReplaceAllString(m[1], " "))
	}
	return ""
}

// PersonName reports whether a string can be somebody's display name. It rejects action labels, error text, marketing
// lines and the site's own name, which a careless reader would otherwise record as a person.
func PersonName(name, site string) bool {
	n := clean(name)
	if n == "" || len([]rune(n)) > 80 {
		return false
	}
	if Title(n, "", site) != OK {
		return false
	}
	if strings.EqualFold(n, strings.TrimSpace(site)) {
		return false
	}
	return true
}

// ---------------------------------------------------------------- pictures

// NotPortrait matches picture addresses that are a site's logo, icon, banner, placeholder or share card, never a person.
var NotPortrait = regexp.MustCompile(`(?i)(logo|favicon|sprite|banner|placeholder|blank|default|no[-_]?avatar|no-title|missing\.|open-?graph|og-image|letter_avatar|noimage|avatar-other|identicon|share\.png|/og/|social[-_]?share|twitter[-_]?card|user-default|/users/thumbs/|tile|icon-\d|/icons?/|\.svg(\?|$)|\.ico(\?|$)|ttv-static|/metadata/|/brand|/static/(img|images|media)/|/assets/(img|images)/|apple-touch|touch-icon|splash|hero[-_]|cover[-_]default|generic|silhouette|unknown[-_]user|anonymous|ghost\.)`)

// Brand reports whether a picture is the site's own artwork rather than a user's: a logo-like address, or an image that
// the site serves from its own static asset paths.
func Brand(img, pageURL string) bool {
	img = strings.TrimSpace(html.UnescapeString(img))
	if img == "" {
		return false
	}
	if NotPortrait.MatchString(img) {
		return true
	}
	iu, err := url.Parse(img)
	if err != nil {
		return false
	}
	pu, err := url.Parse(pageURL)
	if err != nil || pu.Hostname() == "" {
		return false
	}
	ih, ph := strings.TrimPrefix(strings.ToLower(iu.Hostname()), "www."), strings.TrimPrefix(strings.ToLower(pu.Hostname()), "www.")
	if ih == "" || ih != ph {
		return false
	}
	// the site's own host serving /static, /assets, /images that carry no user id
	p := strings.ToLower(iu.Path)
	return (strings.Contains(p, "/static/") || strings.Contains(p, "/assets/")) && !ownerPath.MatchString(p)
}
