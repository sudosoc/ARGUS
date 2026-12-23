// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
)

// Enrich is the "intelligence" step that runs before dispatch: it validates
// and normalises the inputs and derives extra pivots from them (candidate
// usernames, the e-mail's own domain). It mutates t in place.
func Enrich(t *models.Target, deriveFromName bool, maxAliases int) error {
	for _, f := range []*string{&t.FullName, &t.Username, &t.Email, &t.Phone, &t.Alias, &t.Domain, &t.ASN, &t.Wallet, &t.IP, &t.Company, &t.Location, &t.Coords, &t.DateFrom, &t.DateTo} {
		*f = intel.CleanInput(*f) // direction marks, zero-width characters, Arabic digits
	}
	t.Username = strings.TrimSpace(t.Username)
	if strings.Contains(t.Username, "/") && t.Domain == "" { // a profile link typed as the username
		if _, _, ok := profileInfo(t.Username); ok {
			t.Domain, t.Username = t.Username, ""
		}
	}
	t.Username = strings.TrimLeft(t.Username, "@")
	t.FullName = strings.Join(strings.Fields(t.FullName), " ")
	t.Company = strings.Join(strings.Fields(t.Company), " ")
	t.Location = strings.Join(strings.Fields(t.Location), " ")
	t.Phone = normalisePhone(t.Phone)

	if t.Email != "" {
		addr, err := mail.ParseAddress(strings.TrimSpace(t.Email))
		if err != nil {
			return fmt.Errorf("email: %w", err)
		}
		t.Email = strings.ToLower(addr.Address)
	}
	t.Alias = strings.Join(strings.Fields(t.Alias), " ")
	t.Notes = strings.TrimSpace(t.Notes)
	if len(t.Notes) > 30000 {
		t.Notes = strings.ToValidUTF8(t.Notes[:30000], "") // never cut a character in half
	}
	if t.Domain != "" {
		// A pasted profile link (twitter.com/x, github.com/x, …) is a username,
		// not a domain to investigate.
		if plat, prof, ok := profileInfo(t.Domain); ok {
			link := strings.TrimSpace(t.Domain)
			if !strings.Contains(link, "://") {
				link = "https://" + link
			}
			t.Links = appendLink(t.Links, link)
			switch {
			case plat == "whatsapp":
				if t.Phone == "" {
					t.Phone = "+" + prof
				}
			case plat == "linkedin" && !strings.HasPrefix(prof, "in/"):
				if t.Company == "" {
					t.Company = companyFromSlug(prof)
				}
			case plat == "linkedin":
				// A LinkedIn vanity slug is rarely the handle used elsewhere, so it is
				// not probed as a username; its name part is a usable full name.
				if t.FullName == "" {
					t.FullName = nameFromSlug(strings.TrimPrefix(prof, "in/"))
				}
			case t.Username == "":
				t.Username = prof
			case !strings.EqualFold(t.Username, prof):
				t.Aliases = append(t.Aliases, prof)
			}
			t.Domain = ""
		} else if platformLink(t.Domain) {
			return fmt.Errorf("domain: no account name found in %q; give the profile link with the account name, or the account name as the username", t.Domain)
		} else {
			d, ok := intel.NormalizeDomain(t.Domain)
			if !ok {
				return fmt.Errorf("domain: %q is not a valid domain or URL", t.Domain)
			}
			t.Domain = d
		}
	}
	if t.Coords != "" {
		c, ok := NormaliseCoords(t.Coords)
		if !ok {
			return fmt.Errorf("coordinates: %q is not a latitude,longitude pair (for example 30.0444,31.2357)", t.Coords)
		}
		t.Coords = c
	}
	if t.DateFrom != "" || t.DateTo != "" {
		from, to, err := NormaliseDates(t.DateFrom, t.DateTo)
		if err != nil {
			return err
		}
		t.DateFrom, t.DateTo = from, to
	}
	if t.ASN != "" {
		asn, ok := normaliseASN(t.ASN)
		if !ok {
			return fmt.Errorf("asn: %q is not an AS number (e.g. AS13335)", t.ASN)
		}
		t.ASN = asn
	}
	if t.Wallet != "" {
		t.Wallet = strings.TrimSpace(t.Wallet)
		if !validWallet(t.Wallet) {
			return fmt.Errorf("wallet: %q is not a Bitcoin or Ethereum address", t.Wallet)
		}
	}
	if t.IP != "" {
		a, ok := intel.NormalizeIP(t.IP)
		if !ok {
			return fmt.Errorf("ip: %q is not a valid IP address", t.IP)
		}
		t.IP = a.String()
	}

	// An e-mail on a non-public domain points at the person's employer or own
	// site: investigate that domain too.
	if at := strings.LastIndexByte(t.Email, '@'); at > 0 && t.Domain == "" {
		if d := t.Email[at+1:]; !intel.IsFreeMail(d) && !intel.IsDisposable(d) {
			if nd, ok := intel.NormalizeDomain(d); ok {
				t.Domain = nd
			}
		}
	}

	var aliases []string
	if at := strings.LastIndexByte(t.Email, '@'); at > 0 {
		local := t.Email[:at]
		if plus := strings.IndexByte(local, '+'); plus > 0 {
			local = local[:plus] // drop +tag
		}
		aliases = append(aliases, localVariants(local)...)
	}
	if deriveFromName {
		aliases = append(aliases, namePermutations(t.FullName)...)
	}
	aliases = append(aliases, aliasVariants(t.Alias)...)

	seen := map[string]bool{strings.ToLower(t.Username): true}
	kept := append([]string(nil), t.Aliases...) // aliases already present (e.g. from a pasted profile URL)
	t.Aliases = t.Aliases[:0]
	for _, a := range append(kept, aliases...) {
		a = strings.TrimSpace(a)
		if len(a) < 3 || seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		t.Aliases = append(t.Aliases, a)
		if maxAliases > 0 && len(t.Aliases) >= maxAliases {
			break
		}
	}
	return nil
}

var phoneExt = regexp.MustCompile(`(?i)[\s,;]*(?:ext(?:ension)?\.?|x|#)\s*:?\s*\d{1,7}\s*$`)

// normalisePhone keeps digits and a single leading '+'.
func normalisePhone(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = phoneExt.ReplaceAllString(p, "") // "ext. 45" / "x4" is not part of the number
	var b strings.Builder
	for _, r := range p {
		switch {
		case r >= '\u0660' && r <= '\u0669': // Arabic-Indic digits, as typed on an Arabic keyboard
			b.WriteRune('0' + (r - '\u0660'))
		case r >= '\u06F0' && r <= '\u06F9': // Persian / Urdu digits
			b.WriteRune('0' + (r - '\u06F0'))
		case unicode.IsDigit(r):
			b.WriteRune(r)
		case (r == '+' || r == '\uFF0B') && b.Len() == 0: // "(+20) 10…", "tel:+20…", direction marks before the plus
			b.WriteRune('+')
		}
	}
	if b.String() == "+" {
		return ""
	}
	return b.String()
}

// namePermutations produces the handful of username shapes people most often
// pick for a "First [Middle] Last" name.
func namePermutations(full string) []string {
	parts := identity.HandleParts(full)
	if len(parts) < 2 {
		return nil
	}
	f, l := parts[0], parts[len(parts)-1]
	return []string{
		f + l, f + "." + l, f + "_" + l, f + "-" + l,
		f[:1] + l, f + l[:1], l + f, l + "." + f,
	}
}

func asciiLower(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var (
	asnRe = regexp.MustCompile(`(?i)^(?:AS)?(\d{1,10})$`)
	btcRe = regexp.MustCompile(`^(?:[13][a-km-zA-HJ-NP-Z1-9]{25,34}|bc1[a-z0-9]{25,87})$`)
	ethRe = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
)

func normaliseASN(s string) (string, bool) {
	m := asnRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	return "AS" + m[1], true
}

func validWallet(s string) bool { return btcRe.MatchString(s) || ethRe.MatchString(s) }

// aliasVariants turns a nickname into the handles people derive from it:
// "Dark Knight" -> darkknight, dark.knight, dark_knight, dark-knight.
func aliasVariants(alias string) []string {
	words := strings.Fields(strings.ToLower(alias))
	for i, w := range words {
		words[i] = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, w)
	}
	var clean []string
	for _, w := range words {
		if w != "" {
			clean = append(clean, w)
		}
	}
	switch len(clean) {
	case 0:
		return nil
	case 1:
		// the handle as typed first (dark_knight), then the flat form (darkknight); Enrich drops duplicates
		typed := strings.Trim(strings.ToLower(strings.TrimSpace(alias)), "@")
		return []string{typed, clean[0]}
	}
	return []string{strings.Join(clean, ""), strings.Join(clean, "."), strings.Join(clean, "_"), strings.Join(clean, "-")}
}

var platformHosts = map[string]string{
	"github.com": "github", "gitlab.com": "gitlab", "x.com": "twitter", "twitter.com": "twitter", "instagram.com": "instagram",
	"facebook.com": "facebook", "linkedin.com": "linkedin", "t.me": "telegram", "telegram.me": "telegram", "tiktok.com": "tiktok",
	"youtube.com": "youtube", "reddit.com": "reddit", "wa.me": "whatsapp", "api.whatsapp.com": "whatsapp", "bsky.app": "bluesky",
	"snapchat.com": "snapchat", "medium.com": "medium", "pinterest.com": "pinterest",
}

// reservedPaths are first path segments that are not account names.
var reservedPaths = map[string]bool{"p": true, "reel": true, "reels": true, "explore": true, "orgs": true, "i": true, "home": true, "search": true,
	"settings": true, "login": true, "about": true, "topics": true, "marketplace": true, "sponsors": true, "features": true, "pricing": true,
	"watch": true, "groups": true, "pages": true, "events": true, "hashtag": true, "stories": true, "share": true, "intent": true, "notifications": true, "messages": true}

// parseProfileLink canonicalises a pasted link: tracking query, fragment and the full stop of the sentence it was copied from are
// dropped (except in a WhatsApp send link). It returns the URL and the lower-case host without "www.".
func parseProfileLink(raw string) (*url.URL, string, bool) {
	raw = strings.TrimRight(strings.TrimSpace(raw), ".,;:!?)]}>\"'")
	if raw == "" || strings.ContainsAny(raw, " \t") {
		return nil, "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil, "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(strings.TrimPrefix(host, "m."), "mobile.")
	return u, host, true
}

// platformLink reports whether raw is a link to a known platform with a path (so it must not be investigated as the platform's domain).
func platformLink(raw string) bool {
	u, host, ok := parseProfileLink(raw)
	if !ok {
		return false
	}
	if _, known := platformHosts[host]; !known {
		return false
	}
	return strings.Trim(u.Path, "/") != "" || u.RawQuery != ""
}

// profileInfo recognises social-network profile links and returns the platform and the handle (for WhatsApp the number).
func profileInfo(raw string) (platform, handle string, ok bool) {
	u, host, good := parseProfileLink(raw)
	if !good {
		return "", "", false
	}
	plat, known := platformHosts[host]
	if !known {
		// other hosts (Mastodon servers, ...) go through the generic recogniser on the cleaned link
		u.RawQuery, u.Fragment = "", ""
		ps := extract.Social([]string{u.String()})
		if len(ps) == 0 {
			return "", "", false
		}
		h := strings.Trim(ps[0].Handle, "/@ ")
		return ps[0].Platform, h, h != ""
	}
	segs := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	switch plat {
	case "whatsapp":
		d := intel.CleanInput(strings.Trim(strings.TrimPrefix(u.Path, "/"), "/"))
		if q := u.Query().Get("phone"); q != "" {
			d = q
		}
		var digits strings.Builder
		for _, r := range d {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			}
		}
		if n := digits.Len(); n >= 7 && n <= 15 {
			return plat, digits.String(), true
		}
		return "", "", false
	case "bluesky":
		if len(segs) >= 2 && strings.EqualFold(segs[0], "profile") {
			return plat, segs[1], true
		}
		return "", "", false
	case "snapchat":
		if len(segs) >= 2 && strings.EqualFold(segs[0], "add") {
			return plat, segs[1], true
		}
		return "", "", false
	case "facebook":
		if len(segs) == 0 || strings.EqualFold(segs[0], "profile.php") || reservedPaths[strings.ToLower(segs[0])] {
			return "", "", false
		}
	case "twitter", "instagram", "github", "gitlab":
		if len(segs) == 0 || reservedPaths[strings.ToLower(segs[0])] {
			return "", "", false
		}
		// a deeper link (a post, a repository, a reels tab) still names the account in its first segment
		u.Path = "/" + segs[0]
	case "linkedin":
		if len(segs) < 2 {
			return "", "", false
		}
	}
	u.RawQuery, u.Fragment = "", ""
	ps := extract.Social([]string{u.String()})
	if len(ps) == 0 {
		return "", "", false
	}
	h := ps[0].Handle
	if plat != "linkedin" {
		for _, pre := range []string{"c/", "channel/", "user/"} {
			h = strings.TrimPrefix(h, pre)
		}
	}
	h = strings.Trim(h, "/@ ")
	return plat, h, h != ""
}

// companyFromSlug turns "company/acme-corp" into "Acme Corp".
func companyFromSlug(slug string) string {
	slug = slug[strings.IndexByte(slug, '/')+1:]
	var parts []string
	for _, w := range strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
		rs := []rune(w)
		parts = append(parts, strings.ToUpper(string(rs[0]))+string(rs[1:]))
	}
	return strings.Join(parts, " ")
}

func appendLink(links []string, l string) []string {
	for _, x := range links {
		if strings.EqualFold(strings.TrimSuffix(x, "/"), strings.TrimSuffix(l, "/")) {
			return links
		}
	}
	return append(links, l)
}

func isLinkedIn(link string) bool { return strings.Contains(strings.ToLower(link), "linkedin.com/") }

// nameFromSlug turns "jane-roe-1a2b3c" into "Jane Roe" (a trailing token that
// contains digits is LinkedIn's disambiguation suffix, not part of the name).
func nameFromSlug(slug string) string {
	var parts []string
	for _, w := range strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
		if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			continue
		}
		rs := []rune(w)
		parts = append(parts, strings.ToUpper(string(rs[0]))+string(rs[1:]))
	}
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts, " ")
}

// localVariants returns the e-mail local part and the handles people commonly
// build from the same stem: "vindiesel2791978" is usually "vindiesel" elsewhere,
// and "john.doe" is "johndoe" or "john_doe".
func localVariants(local string) []string {
	out := []string{local}
	stem := strings.TrimRight(local, "0123456789")
	if len(local)-len(stem) >= 2 && len(stem) >= 4 {
		out = append(out, stem)
	}
	if strings.ContainsAny(local, "._-") {
		flat := strings.NewReplacer(".", "", "_", "", "-", "").Replace(local)
		out = append(out, flat, strings.ReplaceAll(local, ".", "_"), strings.ReplaceAll(strings.ReplaceAll(local, "_", "."), "-", "."))
	}
	return out
}

// NormaliseCoords accepts "lat,lon" or "lat lon" in decimal degrees and returns "lat,lon" with five decimals.
func NormaliseCoords(s string) (string, bool) {
	f := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool { return r == ',' || r == ';' || r == ' ' })
	if len(f) != 2 {
		return "", false
	}
	la, e1 := strconv.ParseFloat(f[0], 64)
	lo, e2 := strconv.ParseFloat(f[1], 64)
	if e1 != nil || e2 != nil || !(la >= -90 && la <= 90) || !(lo >= -180 && lo <= 180) {
		return "", false
	}
	return fmt.Sprintf("%.5f,%.5f", la, lo), true
}

// NormaliseDates checks a YYYY-MM-DD period. A single date becomes a one-day period; an end before the start is an error.
func NormaliseDates(from, to string) (string, string, error) {
	parse := func(label, v string) (time.Time, error) {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(v))
		if err != nil {
			return t, fmt.Errorf("%s: %q is not a date (use YYYY-MM-DD)", label, v)
		}
		return t, nil
	}
	if strings.TrimSpace(from) == "" {
		from = to
	}
	if strings.TrimSpace(to) == "" {
		to = from
	}
	f, err := parse("date from", from)
	if err != nil {
		return "", "", err
	}
	e, err := parse("date to", to)
	if err != nil {
		return "", "", err
	}
	if e.Before(f) {
		return "", "", fmt.Errorf("the end date is before the start date")
	}
	return f.Format("2006-01-02"), e.Format("2006-01-02"), nil
}
