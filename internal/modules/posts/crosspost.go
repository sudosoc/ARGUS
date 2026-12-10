// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Cross-posting.
//
// People who keep accounts on several platforms often publish the same thing on each: the same words, or the same link, within
// a day or two. When two of the collected accounts, on different platforms, did that, it is recorded as one finding per pair of
// accounts (Category models.CrossPostCategory), with the posts that match on both sides, their addresses and their times. The
// correlation stage reads those findings as a supporting signal between the two accounts (correlate.go, "cross-post").
//
// It is never proof on its own: a quote, a news headline, a link that is going round or a post copied by someone else match too.
// So only original posts count (no boosts, no stars, no commits), the text must be long enough to say something once links,
// hashtags and mentions are taken out, a link must point to a page (not a bare site, not the platform itself), and both posts
// must be published within CrossPostWindow of each other.

// CrossPostWindow is the most time between two posts that count as one cross-post.
const CrossPostWindow = 48 * time.Hour

const (
	minCrossText     = 40 // characters of normalised text a post needs to be compared
	maxCrossExamples = 3  // matching posts kept per pair of accounts
	maxCrossPairs    = 30 // pairs of accounts reported
)

// CrossPostNote is said on every cross-posting finding.
const CrossPostNote = "the same text or link published on both accounts close in time is a supporting signal that one person runs both, never proof on its own: quotes, headlines, links going round and copied posts match too"

// CrossPostEnricher compares the posts the posts collectors copied, once they all ran. It runs when any posts collector ran.
func CrossPostEnricher() engine.Enricher {
	var mods []string
	for _, s := range New() {
		mods = append(mods, s.Name())
	}
	return engine.Enricher{Module: "posts", AnyOf: mods, Run: func(_ context.Context, _ *httpx.Client, rep *models.Report, emit func(models.Finding)) {
		for _, f := range CrossPosts(rep.Findings) {
			emit(f)
		}
	}}
}

// crossPost is one post with what it is compared on.
type crossPost struct {
	acct  string // account key (account.Key)
	label string // Platform @handle
	plat  string
	post  models.Post
	at    time.Time
	text  string   // normalised text, "" when too short
	links []string // normalised outbound links
}

// crossMatch is one matching pair of posts.
type crossMatch struct {
	a, b crossPost
	kind string // "text" or "link"
	link string
}

// CrossPosts finds the pairs of accounts, on different platforms, that published the same text or the same link close in time,
// among the findings that carry copied posts, and returns one finding per pair.
func CrossPosts(findings []models.Finding) []models.Finding {
	var all []crossPost
	for _, f := range findings {
		if f.PostSource == nil || len(f.Posts) == 0 || (f.Status != models.StatusFound && f.Status != models.StatusUncertain) {
			continue
		}
		src := f.PostSource
		key := account.Key(src.Platform, src.Handle)
		for _, p := range f.Posts {
			if !crossKind(p) {
				continue
			}
			at, err := time.Parse(time.RFC3339, p.Time)
			if err != nil {
				continue
			}
			cp := crossPost{acct: key, label: src.Platform + " @" + strings.TrimPrefix(src.Handle, "@"), plat: account.Platform(src.Platform), post: p, at: at, text: normaliseText(p.Text)}
			self := hostOnly(p.URL)
			for _, l := range append(append([]string(nil), p.Links...), links(p.Text)...) {
				if n := normaliseLink(l, self); n != "" && !contains(cp.links, n) {
					cp.links = append(cp.links, n)
				}
			}
			if cp.text != "" || len(cp.links) > 0 {
				all = append(all, cp)
			}
		}
	}
	byText, byLink := map[string][]int{}, map[string][]int{}
	for i, p := range all {
		if p.text != "" {
			byText[p.text] = append(byText[p.text], i)
		}
		for _, l := range p.links {
			byLink[l] = append(byLink[l], i)
		}
	}
	pairs := map[[2]string][]crossMatch{}
	seen := map[[2]int]bool{}
	note := func(i, j int, kind, link string) {
		a, b := all[i], all[j]
		if a.plat == b.plat || a.acct == b.acct || absDur(a.at.Sub(b.at)) > CrossPostWindow {
			return
		}
		if a.acct > b.acct {
			a, b = b, a
			i, j = j, i
		}
		if seen[[2]int{i, j}] { // the same two posts match on text and on a link: counted once, as text
			return
		}
		seen[[2]int{i, j}] = true
		k := [2]string{a.acct, b.acct}
		pairs[k] = append(pairs[k], crossMatch{a: a, b: b, kind: kind, link: link})
	}
	for _, t := range sortedKeys(byText) {
		eachPair(byText[t], func(i, j int) { note(i, j, "text", "") })
	}
	for _, l := range sortedKeys(byLink) {
		eachPair(byLink[l], func(i, j int) { note(i, j, "link", l) })
	}
	keys := make([][2]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(pairs[keys[i]]) != len(pairs[keys[j]]) {
			return len(pairs[keys[i]]) > len(pairs[keys[j]])
		}
		return keys[i][0]+keys[i][1] < keys[j][0]+keys[j][1]
	})
	if len(keys) > maxCrossPairs {
		keys = keys[:maxCrossPairs]
	}
	var out []models.Finding
	for _, k := range keys {
		out = append(out, crossFinding(pairs[k]))
	}
	return out
}

// crossFinding words one pair of accounts and the posts they share.
func crossFinding(ms []crossMatch) models.Finding {
	sort.SliceStable(ms, func(i, j int) bool {
		if (ms[i].kind == "text") != (ms[j].kind == "text") {
			return ms[i].kind == "text" // the same words say more than the same link
		}
		return ms[i].a.at.After(ms[j].a.at)
	})
	texts, linksN := 0, 0
	for _, m := range ms {
		if m.kind == "text" {
			texts++
		} else {
			linksN++
		}
	}
	a, b := ms[0].a, ms[0].b
	match := "link"
	if texts > 0 {
		match = "text"
	}
	conf := 0.35
	if texts > 0 {
		conf = 0.5
	}
	f := models.Finding{Source: "cross-posting: " + a.label + " and " + b.label, Category: models.CrossPostCategory, Status: models.StatusFound, URL: a.post.URL, Confidence: conf,
		Details: map[string]string{
			"account a": a.acct, "account b": b.acct,
			"match":     match,
			"same text": strconv.Itoa(texts),
			"same link": strconv.Itoa(linksN),
			"window":    "within " + strconv.Itoa(int(CrossPostWindow.Hours())) + " hours",
			"note":      CrossPostNote,
			"accounts":  a.label + " · " + b.label,
		}}
	for i, m := range ms {
		if i >= maxCrossExamples {
			break
		}
		n := strconv.Itoa(i + 1)
		what := "the same text"
		if m.kind == "link" {
			what = "the same link, " + m.link
		}
		f.Details["example "+n] = what + ": " + m.a.label + " at " + m.a.post.Time + " (" + m.a.post.URL + "), " + m.b.label + " at " + m.b.post.Time + " (" + m.b.post.URL + ")"
		if m.kind == "text" {
			f.Details["example "+n+" text"] = clip(strings.TrimSpace(m.a.post.Text), 280)
		}
	}
	return f
}

// crossKind says whether a post is the account's own words: boosts, stars, commits and repositories do not count.
func crossKind(p models.Post) bool {
	switch p.Kind {
	case "post", "reply", "comment", "video", "":
		return p.Author == ""
	}
	return false
}

var mentionRe = regexp.MustCompile(`(?:^|\s)@[\p{L}\p{N}_.\-]+(?:@[\p{L}\p{N}_.\-]+)?`)

// normaliseText reduces a post to what makes it the same post elsewhere: lower case, without links, hashtags and mentions,
// without punctuation, with single spaces. It returns "" when too little is left to compare.
func normaliseText(s string) string {
	s = strings.ToLower(s)
	s = urlRe.ReplaceAllString(s, " ")
	s = hashRe.ReplaceAllString(s, " ")
	s = mentionRe.ReplaceAllString(s, " ")
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) < minCrossText {
		return ""
	}
	return s
}

// trackingParams are dropped from a link before it is compared: they say where the link was shared, not where it points.
var trackingParams = []string{"utm_", "fbclid", "gclid", "igshid", "si", "ref_src", "mc_cid", "mc_eid"}

// normaliseLink reduces an outbound link to the page it points to. Links to the platform the post is on (self), links to a
// bare site and anything that is not a web address give "".
func normaliseLink(raw, self string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == self || host == "" {
		return ""
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if path == "" {
		return "" // a bare site is shared by many people for many reasons
	}
	q := u.Query()
	for k := range q {
		for _, t := range trackingParams {
			if k == t || (strings.HasSuffix(t, "_") && strings.HasPrefix(k, t)) {
				q.Del(k)
			}
		}
	}
	out := host + path
	if enc := q.Encode(); enc != "" {
		out += "?" + enc
	}
	return out
}

func hostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func sortedKeys(m map[string][]int) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		if len(v) > 1 {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// eachPair calls f for every two of the posts in idx, at most a bounded number of times: a text posted hundreds of times is
// not looked at pair by pair.
func eachPair(idx []int, f func(i, j int)) {
	if len(idx) > 40 {
		idx = idx[:40]
	}
	for x := 0; x < len(idx); x++ {
		for y := x + 1; y < len(idx); y++ {
			f(idx[x], idx[y])
		}
	}
}
