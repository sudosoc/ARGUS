// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package posts copies what an account has published in public, from the four places that show it to anyone
// without an account: Mastodon, Bluesky, GitHub and Reddit. It never signs in and never uses a key or a cookie.
//
// It is opt-in: it runs only when named (the plan step in the web UI, or -modules on the command line), and only
// for the username and nickname the operator typed, never for guessed or followed ones. An account that asked not
// to be shown to people without an account is skipped, and so is one that cannot be read without signing in.
// Each source is limited to a small number of requests, spaced out, and stops at the first refusal.
package posts

import (
	"context"
	"html"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

const (
	maxPosts           = 150  // per account and place
	maxText            = 1200 // characters kept per item
	maxMedia           = 6    // pictures kept per item
	maxPictureEntities = 8    // pictures handed to the picture stage per account (the rest stay as addresses)
)

// pause is the least time between two requests to the same place (tests shorten it).
var pause = 1100 * time.Millisecond

// collector is one place to copy from.
type collector struct {
	module   string // module name, for example postsmastodon
	platform string
	desc     string
	// fetch copies the account's public items.
	fetch func(ctx context.Context, c *httpx.Client, handle string) result
	// atHost: the name may be written name@server (Mastodon, Lemmy, Wikipedia); other places never take it.
	atHost bool
}

// result is what one place gave for one account.
type result struct {
	Items    []models.Post
	URL      string
	Note     string            // explains an empty or partial result
	Platform string            // the place, when it is not the collector's own (a Pixelfed account read by the Mastodon collector)
	Record   *models.Record    // the profile, when the place gave it
	Details  map[string]string // facts about the profile (followers, verified…)
	Evidence []models.Evidence // what was fetched to produce it
}

// noRetry makes a posts read one attempt only: "the first refusal or rate limit stops that place" must not be undone by the client's
// automatic repeat of a 429 or 5xx.
func noRetry(r *httpx.Request) { r.NoRetry = true }

// legacy adapts a fetcher that returns (items, profile URL, note).
func legacy(f func(context.Context, *httpx.Client, string) ([]models.Post, string, string)) func(context.Context, *httpx.Client, string) result {
	return func(ctx context.Context, c *httpx.Client, h string) result {
		items, u, note := f(ctx, c, h)
		return result{Items: items, URL: u, Note: note}
	}
}

// Scanner runs one collector for the typed usernames.
type Scanner struct {
	c collector
}

var _ scanner.Scanner = (*Scanner)(nil)

// OptIn marks the module as off unless it is named.
func (s *Scanner) OptIn() bool { return true }

func (s *Scanner) Name() string        { return s.c.module }
func (s *Scanner) Description() string { return s.c.desc }

// handles returns the usernames this module may use: only what the operator typed (username and nickname).
func handles(t models.Target) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range []string{t.Username, t.Alias} {
		h = strings.TrimPrefix(strings.TrimSpace(h), "@")
		if h == "" || strings.ContainsAny(h, " /\\") || strings.Count(h, "@") > 1 || seen[strings.ToLower(h)] {
			continue
		}
		seen[strings.ToLower(h)] = true
		out = append(out, h)
	}
	return out
}

func (s *Scanner) CanRun(t models.Target) bool {
	for _, h := range handles(t) {
		if s.c.atHost || !strings.Contains(h, "@") { // user@host names a server, so only places that have servers can use it
			return true
		}
	}
	return false
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var wg sync.WaitGroup
	for _, h := range handles(t) {
		if !s.c.atHost && strings.Contains(h, "@") {
			continue
		}
		h := h
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			res := s.c.fetch(ctx, d.HTTP, h)
			if d.Progress != nil {
				d.Progress(s.Name(), 1, 1)
			}
			emit(finding(s.c, h, res))
		}); err != nil {
			wg.Done()
			return err
		}
	}
	wg.Wait()
	return nil
}

// finding turns a collection into one finding that carries the items.
func finding(c collector, handle string, res result) models.Finding {
	items, profileURL, note := res.Items, res.URL, res.Note
	if res.Platform != "" {
		c.platform = res.Platform
	}
	src := &models.PostSource{Platform: c.platform, Handle: handle, URL: profileURL, Count: len(items), Note: note}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time > items[j].Time })
	for _, p := range items {
		if p.Time == "" {
			continue
		}
		if src.Newest == "" || p.Time > src.Newest {
			src.Newest = p.Time
		}
		if src.Oldest == "" || p.Time < src.Oldest {
			src.Oldest = p.Time
		}
	}
	f := models.Finding{Source: c.platform + " public posts", Category: "posts", URL: profileURL, Confidence: 0.9, PostSource: src, Posts: items, Evidence: res.Evidence,
		Details: map[string]string{"account": handle}}
	switch {
	case len(items) > 0:
		f.Status = models.StatusFound
		f.Details["items copied"] = itoa(len(items))
		if src.Oldest != "" {
			f.Details["range"] = day(src.Oldest) + " → " + day(src.Newest)
		}
		if note != "" {
			f.Details["note"] = note
		}
		seen := map[string]bool{}
		for _, p := range items {
			for _, m := range p.Media {
				if len(f.Entities) >= maxPictureEntities {
					break
				}
				if !seen[m] {
					seen[m] = true
					f.Entities = append(f.Entities, models.Entity{Type: models.EntImage, Value: m})
				}
			}
		}
	case note != "" && strings.HasPrefix(note, "no ") && strings.Contains(note, " with this name"): // account, channel, user…
		f.Status = models.StatusNotFound
		f.Details["note"] = note
	case note != "":
		// Nothing was copied and the account may well exist (noindex, private, refused, unreachable, not installed):
		// say so as a visible gap instead of a silent "0 found".
		f.Status = models.StatusError
		f.Details["error"] = note
	default:
		f.Status = models.StatusNotFound
		f.Details["note"] = "no public items were found"
	}
	if res.Record != nil { // the profile itself (name, bio, picture, link) enters identity resolution
		rec := *res.Record
		rec.Stats = models.MergeStats(models.MergeStats(nil, rec.Stats), models.StatsFromDetails(res.Details)) // followers, following, posts… under stable keys
		rec.Verified = rec.Verified || res.Details["verified"] == "yes"
		rec.Private = rec.Private || strings.HasPrefix(res.Details["private"], "yes")
		f.Record = &rec
		if f.Status == models.StatusError { // the profile was read, only its posts were not: keep the card, say why
			f.Details["note"] = note
			delete(f.Details, "error")
		}
		f.Status = models.StatusFound
		for k, v := range res.Details {
			f.Details[k] = v
		}
		if res.Record.Photo != "" {
			f.Entities = append(f.Entities, models.Entity{Type: models.EntImage, Value: res.Record.Photo})
		}
		for _, w := range res.Record.Websites {
			f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: w})
		}
		for _, e := range res.Record.Emails {
			f.Entities = append(f.Entities, models.Entity{Type: models.EntEmail, Value: e})
		}
	}
	// A refusal or a limit is a gap in coverage, not proof that nothing exists.
	if len(items) == 0 && res.Record == nil && (strings.Contains(note, "refused") || strings.Contains(note, "did not show") || strings.Contains(note, "stopped") || strings.Contains(note, "asked to sign in") || strings.Contains(note, "could not be reached") || strings.Contains(note, "not installed")) {
		f.Status = models.StatusError
		f.Details["error"] = note
	}
	return f
}

// failNote words a read that did not work, so an outage or an unreadable answer is never taken for "no account".
func failNote(place string, code int, partial bool) string {
	var s string
	switch {
	case code == 0:
		s = place + " could not be reached"
	case code == 200:
		s = place + " answered with something unreadable"
	default:
		s = place + " answered HTTP " + itoa(code)
	}
	if partial {
		return s + "; partial"
	}
	return s + ": not collected"
}

func day(t string) string {
	if len(t) >= 10 {
		return t[:10]
	}
	return t
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// ------------------------------------------------------------------- shared helpers

var (
	tagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	breakRe = regexp.MustCompile(`(?i)<br\s*/?>|</p>\s*<p[^>]*>`)
	hashRe  = regexp.MustCompile(`(?:^|[\s(])#([\p{L}\p{N}_]{2,64})`)
	urlRe   = regexp.MustCompile(`https?://[^\s<>"')\]]+`)
)

// plain turns the HTML Mastodon sends into text.
func plain(s string) string {
	s = breakRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

// clip keeps the first max characters.
func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

// links returns the distinct web addresses in text.
func links(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range urlRe.FindAllString(text, -1) {
		u = strings.TrimRight(u, ".,;:!?")
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// hashtags returns the distinct hashtags in text, lower-cased.
func hashtags(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range hashRe.FindAllStringSubmatch(text, -1) {
		t := strings.ToLower(m[1])
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func uniq(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	return out
}

func utc(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// spacer spaces a source's requests out, so nothing is requested faster than once a second.
type spacer struct {
	last time.Time
}

func (s *spacer) wait(ctx context.Context) bool {
	if !s.last.IsZero() {
		if d := pause - time.Since(s.last); d > 0 {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return false
			}
		}
	}
	s.last = time.Now()
	return ctx.Err() == nil
}

// New returns every posts collector.
func New() []*Scanner {
	list := []*Scanner{
		{c: collector{module: "postsmastodon", platform: "Mastodon", desc: "public posts of a Mastodon account, copied without signing in (opt-in)", fetch: fediverse, atHost: true}},
		{c: collector{module: "postsbluesky", platform: "Bluesky", desc: "public posts of a Bluesky account, copied without signing in (opt-in)", fetch: legacy(bluesky)}},
		{c: collector{module: "postsgithub", platform: "GitHub", desc: "public activity and repositories of a GitHub account (opt-in)", fetch: legacy(github)}},
		{c: collector{module: "postsinstagram", platform: "Instagram", desc: "public profile and posts of an Instagram account read with Instaloader, never signed in (opt-in; Instagram often refuses visitors)", fetch: instagram}},
		{c: collector{module: "poststelegram", platform: "Telegram", desc: "latest posts of a public Telegram channel from its public web preview, no account needed (opt-in; only channels that publish a preview)", fetch: telegram}},
		{c: collector{module: "postsreddit", platform: "Reddit", desc: "public posts and comments of a Reddit account, when Reddit shows them to people without an account (opt-in)", fetch: legacy(reddit)}},
		{c: collector{module: "postshackernews", platform: "Hacker News", desc: "comments and submissions of a Hacker News account from the public search index (opt-in)", fetch: hackerNews}},
		{c: collector{module: "poststackoverflow", platform: "Stack Overflow", desc: "answers and questions of a Stack Overflow user, given the numeric user id (opt-in)", fetch: stackOverflow}},
		{c: collector{module: "postslemmy", platform: "Lemmy", desc: "posts and comments of a Lemmy account written name@server (opt-in)", fetch: lemmy, atHost: true}},
		{c: collector{module: "postswikipedia", platform: "Wikipedia", desc: "recent public edits of a Wikipedia editor (opt-in)", fetch: wikipedia, atHost: true}},
		{c: collector{module: "postsyoutube", platform: "YouTube", desc: "latest videos of a YouTube channel from its public feed; needs the channel id UC… (opt-in)", fetch: youtube}},
	}
	for _, fs := range feedSources {
		list = append(list, &Scanner{c: collector{module: fs.module, platform: fs.platform, desc: fs.desc, fetch: fs.fetch}})
	}
	return list
}
