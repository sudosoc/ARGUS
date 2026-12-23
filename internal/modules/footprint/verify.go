// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"context"
	"html"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
)

var (
	scriptRe = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	styleRe  = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe  = regexp.MustCompile(`\s+`)
)

// publicHost reports whether raw is an http(s) URL to a host we are willing to
// fetch. Search results are untrusted, so loopback, private, link-local and
// internal names are refused (basic SSRF guard; fetch checks again, including every redirect).
func publicHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".localhost") {
		return false
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
	}
	return true
}

// pageRead is one result page, read through the shared fetcher.
type pageRead struct {
	page fetch.Page
	raw  string // the HTML as served (UTF-8, Arabic-Indic digits written as ASCII)
	text string // its visible text
}

// readPage downloads a result page. ok is false when the page is unsuitable (unsafe host, not read, not text); the page still
// carries the access outcome so the caller can report why it could not be checked.
func readPage(ctx context.Context, c *httpx.Client, raw string) (pageRead, bool) {
	if !publicHost(raw) {
		return pageRead{page: fetch.Page{Access: fetch.Unsafe}}, false
	}
	p := fetch.For(c).Get(ctx, raw, fetch.Options{Timeout: 15 * time.Second, MaxBody: 2 << 20, Module: "footprint"})
	if !p.OKPage() {
		return pageRead{page: p}, false
	}
	if ct := strings.ToLower(p.Header.Get("Content-Type")); ct != "" &&
		!strings.Contains(ct, "text/") && !strings.Contains(ct, "xml") && !strings.Contains(ct, "json") {
		return pageRead{page: p}, false
	}
	body := plainMarks(asciiDigits(string(p.Body)))
	return pageRead{page: p, raw: body, text: visibleText(body)}, true
}

// visibleText strips scripts, styles and tags.
func visibleText(s string) string {
	s = scriptRe.ReplaceAllString(s, " ")
	s = styleRe.ReplaceAllString(s, " ")
	s = commentRe.ReplaceAllString(s, " ")
	s = tagRe.ReplaceAllString(s, " ")
	s = plainMarks(asciiDigits(html.UnescapeString(s))) // entities such as &#1632; and &nbsp; are only plain after unescaping
	return spaceRe.ReplaceAllString(s, " ")
}

var commentRe = regexp.MustCompile(`(?s)<!--.*?-->`)

// plainMarks turns no-break spaces and typographic dashes into plain ones and drops invisible direction marks.
func plainMarks(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == 0xA0, r >= 0x2000 && r <= 0x200A, r == 0x202F:
			return ' '
		case r >= 0x2010 && r <= 0x2015, r == 0x2212:
			return '-'
		case r == 0x200B, r == 0x200E, r == 0x200F, r == 0x061C, r == 0xFEFF, r == 0xAD, r == 0x2060, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// asciiDigits writes Arabic-Indic and Persian digits as ASCII so a number printed on an Arabic page is still found.
func asciiDigits(s string) string {
	if !strings.ContainsAny(s, "٠١٢٣٤٥٦٧٨٩۰۱۲۳۴۵۶۷۸۹") {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		}
		return r
	}, s)
}

// matcher finds one identifier (in any of its variants) inside page text.
// If reject > 0, a match is discarded when that capture group participated
// (used to refuse "john@example.com.evil.net"-style continuations, which RE2
// cannot express as a look-ahead).
type matcher struct {
	re     *regexp.Regexp
	conf   func(match string) float64
	reject int
}

// locate returns the byte range of the first acceptable match and its confidence.
func (m matcher) locate(text string) (lo, hi int, conf float64, ok bool) {
	for _, loc := range m.re.FindAllStringSubmatchIndex(text, -1) {
		if m.reject > 0 && loc[2*m.reject] >= 0 {
			continue
		}
		return loc[0], loc[1], m.conf(text[loc[0]:loc[1]]), true
	}
	return 0, 0, 0, false
}

// find returns a short context window around the first acceptable match.
func (m matcher) find(text string) (ctxSnippet string, conf float64, ok bool) {
	lo, hi, conf, ok := m.locate(text)
	if !ok {
		return "", 0, false
	}
	a, b := max(0, lo-70), min(len(text), hi+70)
	return strings.TrimSpace(text[a:b]), conf, true
}
