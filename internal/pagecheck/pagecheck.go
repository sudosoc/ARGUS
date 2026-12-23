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
// hasSiteWord reports whether s holds site as a whole word ("Kick" is not in "Kicki Berg").
func hasSiteWord(s, site string) bool {
	s, site = strings.ToLower(s), strings.ToLower(site)
	for from := 0; ; {
		i := strings.Index(s[from:], site)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(site)
		before := i == 0 || !isWordRune(rune(s[i-1]))
		after := end >= len(s) || !isWordRune(rune(s[end]))
		if before && after {
			return true
		}
		from = i + 1
	}
}

func isWordRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x80
}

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
			case hasSiteWord(tail, site):
				return strings.TrimSpace(head)
			case hasSiteWord(head, site):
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
	if d != "" && NameFor(t, site) != "" {
		d = "" // the title names somebody: the description is that person's own bio ("coming soon", "grow your business")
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
	desc := m.Description
	if NameFor(m.Title, site) != "" || NameFor(m.OGTitle, site) != "" {
		desc = "" // a title that names somebody makes the description that person's own bio
	}
	for _, t := range []string{m.Title, m.OGTitle} {
		if r := Title(t, desc, site); r != OK {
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

// PersonName reports whether a string can be somebody's display name (see NameFor).
func PersonName(name, site string) bool { return NameFor(name, site) != "" }

var (
	// templates sites wrap a name in: "Jane Roe on DeviantArt", "Jane at Taplink", "Jane's profile", "Profile of Jane", "Jane (@jane) • Site"
	onSite        = regexp.MustCompile(`(?i)^(.+?)\s+(on|at|@|via|from|\|)\s+(.+)$`)
	possessive    = regexp.MustCompile(`(?i)^(.+?)['’]s\s+(profile|page|account|channel|space|bio|link ?page|linktree|campsite\.bio|[a-z0-9.]+)$`)
	profileOf     = regexp.MustCompile(`(?i)^(profile|page|account) (of|for)\s+(.+)$`)
	profileSuffix = regexp.MustCompile(`(?i)\s+[-–|]\s+profile$`)
	atHandle      = regexp.MustCompile(`\s*[(\[]@[^)\]]*[)\]]`)
	truncated     = regexp.MustCompile(`(\.\.\.|…)\s*$`)
	genericName   = regexp.MustCompile(`(?i)^(about( us)?|support|the best|best|top \d*|how to|why|what|make an?|create|alternatives?|blog|pricing|features|help( center)?|contact( us)?|terms|privacy|careers|jobs|download|welcome|explore|discover|news|press|team|company|products?|solutions?|resources?|community|forum|documentation|docs|api|status|store|shop|app|official|home|search|results?|error|page|profile|user|member|account|dashboard|settings)\b`)
)

// ambiguousGeneric are template words that are also real given or family names ("Page Turner", "Best Amoah", "Jobs", "Welcome").
var ambiguousGeneric = map[string]bool{"page": true, "best": true, "jobs": true, "welcome": true, "profile": true, "user": true, "member": true,
	"home": true, "news": true, "press": true, "team": true, "store": true, "shop": true, "official": true, "search": true, "status": true,
	"explore": true, "discover": true, "create": true, "help": true, "community": true, "company": true, "app": true, "api": true, "error": true, "docs": true}

// genericTitle reports whether n is a page template ("About - Linktree", "Sign Up", "Help Center") and not a person. A template word
// that is also a name ("Page Turner") only counts when the rest is generic too or follows a separator.
func genericTitle(n string) bool {
	loc := genericName.FindStringIndex(n)
	if loc == nil {
		return false
	}
	word := strings.ToLower(strings.TrimSpace(n[:loc[1]]))
	rest := strings.TrimSpace(n[loc[1]:])
	if rest == "" || strings.ContainsRune("-–—|:·•,", []rune(rest)[0]) || !ambiguousGeneric[word] {
		return true
	}
	for _, w := range strings.Fields(rest) {
		if !genericName.MatchString(w) {
			return false
		}
	}
	return true
}

// NameFor turns a page title or profile heading into a person's name, or returns "": no name is better than a title.
// It strips the site's own template ("X on DeviantArt", "X at Taplink", "X's profile", "X - Linktree"), and rejects
// handles, marketing and navigation titles ("About - Linktree", "Support Telegram Blog"), truncated titles ("The Internet i...")
// and anything that still contains the site's name. A handle given in handles is never a name.
func NameFor(name, site string, handles ...string) string {
	n := clean(name)
	if m := payTitle.FindStringSubmatch(n); m != nil {
		n = strings.TrimSpace(m[1]) // "Pay Jane Roe using PayPal.Me": the owner chose the name the payer sees
		if n == "" || genericTitle(n) {
			return ""
		}
		return nameTail(n, handles)
	}
	if n == "" || len([]rune(n)) > 80 || truncated.MatchString(n) || strings.HasPrefix(n, "@") {
		return ""
	}
	if Title(n, "", site) != OK {
		return ""
	}
	n = strings.TrimSpace(atHandle.ReplaceAllString(stripSite(n, site), ""))
	for _, h := range handles {
		if h = strings.TrimPrefix(h, "@"); h != "" { // "Layla Hassan (lhassan) - Profile"
			n = strings.TrimSpace(regexp.MustCompile(`(?i)\s*\(`+regexp.QuoteMeta(h)+`\)`).ReplaceAllString(n, ""))
		}
	}
	n = strings.TrimSpace(profileSuffix.ReplaceAllString(n, ""))
	if m := profileOf.FindStringSubmatch(n); m != nil {
		n = strings.TrimSpace(m[3])
	}
	if m := possessive.FindStringSubmatch(n); m != nil {
		n = strings.TrimSpace(m[1])
	}
	if m := onSite.FindStringSubmatch(n); m != nil && siteWord(m[3], site) {
		n = strings.TrimSpace(m[1])
	}
	n = strings.Trim(n, " |-–—·•:")
	if n == "" || strings.HasPrefix(n, "@") || genericTitle(n) || truncated.MatchString(n) {
		return ""
	}
	low := strings.ToLower(n)
	if site = strings.ToLower(strings.TrimSpace(site)); len(site) >= 4 && hasSiteWord(low, site) {
		return "" // still names the site: a title, not a person
	}
	if platformWord.MatchString(n) && platformOnly(n) {
		return ""
	}
	for _, h := range handles {
		if h != "" && strings.EqualFold(n, strings.TrimPrefix(h, "@")) {
			return ""
		}
	}
	// a single all-lowercase word is a handle, not a name ("telegram", "linktree")
	if !strings.ContainsAny(n, " ") && n == strings.ToLower(n) {
		return ""
	}
	return n
}

// payTitle matches the page titles payment and tip pages give to a person's page: "Pay Jane Roe using PayPal.Me".
var payTitle = regexp.MustCompile(`(?i)^(?:pay|send money to|tip|donate to|support)\s+(.+?)\s+(?:using|with|via|on)\s+(?:paypal\.?me|ko-?fi|buy ?me ?a ?coffee|cash ?app)\b.*$`)

// nameTail applies the last checks of NameFor to a name a template already isolated: no handle, no all-lowercase single word.
func nameTail(n string, handles []string) string {
	if strings.HasPrefix(n, "@") || len([]rune(n)) > 80 {
		return ""
	}
	for _, h := range handles {
		if h != "" && strings.EqualFold(n, strings.TrimPrefix(h, "@")) {
			return ""
		}
	}
	if !strings.ContainsAny(n, " ") && n == strings.ToLower(n) {
		return ""
	}
	return n
}

// StructuredName judges a name a collector read from a structured profile field (an API's "name", a registry entry), not from a page title.
// Short and single-word names, lower case included ("seif"), are real names there; only an empty value, a handle, a site name or an
// obvious placeholder is refused. Title templates are still stripped in case a collector passed one through.
func StructuredName(name, site string, handles ...string) string {
	n := clean(name)
	if n == "" || len([]rune(n)) > 80 || strings.HasPrefix(n, "@") || truncated.MatchString(n) {
		return ""
	}
	if t := NameFor(n, site, handles...); t != "" {
		return t
	}
	if Title(n, "", site) != OK || genericTitle(n) {
		return ""
	}
	if platformWord.MatchString(n) && platformOnly(n) {
		return ""
	}
	if s := strings.ToLower(strings.TrimSpace(site)); len(s) >= 4 && hasSiteWord(n, s) {
		return ""
	}
	for _, h := range handles {
		if h != "" && strings.EqualFold(n, strings.TrimPrefix(h, "@")) {
			return ""
		}
	}
	if strings.ContainsAny(n, "|•") || onSite.MatchString(n) || possessive.MatchString(n) || profileOf.MatchString(n) {
		return "" // still looks like a title template that NameFor could not reduce to a name
	}
	return n
}

// platformWord names services whose own name turns a title into marketing copy ("Support Telegram Blog").
var platformWord = regexp.MustCompile(`(?i)\b(linktree|taplink|instagram|telegram|deviantart|campsite|facebook|twitter|tiktok|youtube|github|reddit|medium|substack|patreon|twitch|discord|snapchat|pinterest|linkedin|whatsapp|beacons|carrd|bio\.link|gravatar|internet archive|wikipedia)\b`)

// platformOnly reports whether a name is made of a platform name and generic words only ("Support Telegram Blog").
func platformOnly(n string) bool {
	rest := strings.TrimSpace(platformWord.ReplaceAllString(n, ""))
	if rest == "" {
		return true
	}
	for _, w := range strings.Fields(rest) {
		if !genericName.MatchString(w) && !genericWord[strings.ToLower(w)] {
			return false
		}
	}
	return true
}

var genericWord = map[string]bool{"the": true, "a": true, "an": true, "and": true, "for": true, "of": true, "on": true, "at": true, "in": true, "to": true, "blog": true, "support": true, "help": true, "news": true, "official": true}

func siteWord(tail, site string) bool {
	t := strings.ToLower(clean(tail))
	return platformWord.MatchString(t) || (site != "" && strings.Contains(t, strings.ToLower(strings.TrimSpace(site))))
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
