// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package ahmia searches Ahmia (ahmia.fi), the public clearnet index of .onion sites, for the username, e-mail or domain
// the run is about. It only reads Ahmia's own search page over the normal web: it never opens an .onion address and never
// uses Tor. A hit means a page in that index contains the term, nothing more: any page can mention a name, so every hit is
// a low-trust mention to look at by hand, never evidence of who someone is.
package ahmia

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// Base is Ahmia's address; tests point it at a local server.
var Base = "https://ahmia.fi"

const (
	maxTerms = 3  // usernames, e-mails and domains searched per run
	maxHits  = 15 // hits kept per term
	pause    = 3 * time.Second
)

type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "ahmia" }
func (s *Scanner) Description() string {
	return "mentions of the username, e-mail or domain in Ahmia's public index of .onion sites (read on the normal web, no Tor)"
}
func (s *Scanner) CanRun(t models.Target) bool { return len(terms(t)) > 0 }

// terms are the exact strings searched: long enough to mean something, at most maxTerms.
func terms(t models.Target) []string {
	var out []string
	add := func(v string) {
		v = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(v, "@")))
		if len(v) < 4 || len(out) >= maxTerms {
			return
		}
		for _, o := range out {
			if o == v {
				return
			}
		}
		out = append(out, v)
	}
	add(t.Email)
	if d := host(t.Domain); d != "" {
		add(d)
	}
	for _, u := range t.Usernames() {
		add(u)
	}
	return out
}

func host(d string) string {
	d = strings.TrimSpace(d)
	if d == "" {
		return ""
	}
	if !strings.Contains(d, "://") {
		d = "https://" + d
	}
	u, err := url.Parse(d)
	if err != nil || u.Path != "" && u.Path != "/" { // a profile URL, not a domain
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// Hit is one search result.
type Hit struct {
	Onion, Title, Snippet, LastSeen string
}

var (
	reHidden  = regexp.MustCompile(`(?is)<form[^>]*id=["']searchForm["'][^>]*>.*?</form>|<form[^>]*action=["'][^"']*/search/?["'][^>]*>.*?</form>`)
	reInput   = regexp.MustCompile(`(?is)<input[^>]*type=["']hidden["'][^>]*>`)
	reAttr    = regexp.MustCompile(`(?is)\b(name|value)=["']([^"']*)["']`)
	reResult  = regexp.MustCompile(`(?is)<li[^>]*class=["'][^"']*\bresult\b[^"']*["'][^>]*>(.*?)</li>`)
	reTitle   = regexp.MustCompile(`(?is)<h4[^>]*>(.*?)</h4>`)
	reSnippet = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	reCite    = regexp.MustCompile(`(?is)<cite[^>]*>(.*?)</cite>`)
	reRedir   = regexp.MustCompile(`(?is)redirect_url=([^"'&\s>]+)`)
	reSeen    = regexp.MustCompile(`(?is)class=["'][^"']*lastSeen[^"']*["'][^>]*data-timestamp=["']([0-9]+)["']`)
	reOnion   = regexp.MustCompile(`(?i)\b([a-z2-7]{56}|[a-z2-7]{16})\.onion\b`)
	reTag     = regexp.MustCompile(`(?s)<[^>]*>`)
)

func text(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(reTag.ReplaceAllString(s, " "))), " ")
}

// hiddenFields reads the hidden inputs of Ahmia's search form, as a browser submits them with the query.
func hiddenFields(page string) url.Values {
	q := url.Values{}
	form := reHidden.FindString(page)
	if form == "" {
		form = page
	}
	for _, in := range reInput.FindAllString(form, -1) {
		var name, value string
		for _, m := range reAttr.FindAllStringSubmatch(in, -1) {
			if strings.EqualFold(m[1], "name") {
				name = m[2]
			} else {
				value = m[2]
			}
		}
		if name != "" && name != "q" {
			q.Set(name, value)
		}
	}
	return q
}

// parse reads the result list of a search page.
func parse(page string) []Hit {
	var out []Hit
	for _, m := range reResult.FindAllStringSubmatch(page, -1) {
		b := m[1]
		var h Hit
		if t := reTitle.FindStringSubmatch(b); t != nil {
			h.Title = text(t[1])
		}
		if p := reSnippet.FindStringSubmatch(b); p != nil {
			h.Snippet = text(p[1])
		}
		for _, src := range []string{func() string {
			if r := reRedir.FindStringSubmatch(b); r != nil {
				v, _ := url.QueryUnescape(r[1])
				return v
			}
			return ""
		}(), func() string {
			if c := reCite.FindStringSubmatch(b); c != nil {
				return text(c[1])
			}
			return ""
		}()} {
			if o := reOnion.FindString(src); o != "" {
				h.Onion = strings.ToLower(o)
				break
			}
		}
		if s := reSeen.FindStringSubmatch(b); s != nil {
			var sec int64
			fmt.Sscan(s[1], &sec)
			if sec > 0 {
				h.LastSeen = time.Unix(sec, 0).UTC().Format("2006-01-02")
			}
		}
		if h.Onion != "" {
			out = append(out, h)
		}
	}
	return out
}

func get(ctx context.Context, c *httpx.Client, u string) (string, int, error) {
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 25 * time.Second, MaxBody: 2 << 20})
	if err != nil {
		return "", 0, err
	}
	return string(resp.Body), resp.StatusCode, nil
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	ts := terms(t)
	home, code, err := get(ctx, d.HTTP, Base+"/")
	if err != nil || code != 200 {
		emit(errFinding(fmt.Sprintf("Ahmia could not be reached (%s): nothing was searched", reason(code, err))))
		return nil
	}
	hidden := hiddenFields(home)
	for i, term := range ts {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
		q := url.Values{}
		for k, v := range hidden {
			q[k] = v
		}
		q.Set("q", `"`+term+`"`)
		page, code, err := get(ctx, d.HTTP, Base+"/search/?"+q.Encode())
		if err != nil || code != 200 {
			emit(errFinding(fmt.Sprintf("Ahmia refused the search for %q (%s): stopped, not retried", term, reason(code, err))))
			return nil
		}
		var kept []Hit
		for _, h := range parse(page) {
			// the term must be in what the index shows, not only somewhere Ahmia matched it
			if strings.Contains(strings.ToLower(h.Title+" "+h.Snippet+" "+h.Onion), term) {
				kept = append(kept, h)
			}
			if len(kept) >= maxHits {
				break
			}
		}
		if len(kept) == 0 {
			continue
		}
		var lines []string
		for _, h := range kept {
			line := h.Onion
			if h.Title != "" {
				line += " · " + util.Clip(h.Title, 90)
			}
			if h.LastSeen != "" {
				line += " · last seen " + h.LastSeen
			}
			if h.Snippet != "" {
				line += " · " + util.Clip(h.Snippet, 140)
			}
			lines = append(lines, line)
		}
		emit(models.Finding{Source: "Ahmia onion index", Category: "mentions", Status: models.StatusUncertain, Confidence: 0.3,
			URL: Base + "/search/?q=" + url.QueryEscape(`"`+term+`"`),
			Details: map[string]string{"term": term, "pages": fmt.Sprint(len(kept)), "results": strings.Join(lines, "; "),
				"note": "these .onion pages contain the term; anyone can write any name, so this is a lead to look at, not proof. ARGUS did not open them"}})
	}
	return nil
}

func reason(code int, err error) string {
	if err != nil {
		return util.Clip(err.Error(), 120)
	}
	return fmt.Sprintf("HTTP %d", code)
}

func errFinding(msg string) models.Finding {
	return models.Finding{Source: "Ahmia onion index", Category: "mentions", Status: models.StatusError, Details: map[string]string{"error": msg}}
}
