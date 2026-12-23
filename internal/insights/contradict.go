// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/geo"
	"github.com/sudosoc/argus/internal/models"
)

// Contradictions are disagreements between two pieces of public evidence about the person's accounts, found by fixed rules. A
// contradiction is a question for the analyst, not a finding against anyone: every one names the harmless explanation first and what
// to look at. Nothing here is fetched, nothing changes a score, and language is a script tag only (never a claim about origin or belief).
//
// Codes (stable, for the interface): contra-creation-after-claim, contra-post-before-creation, contra-timezone-clash,
// contra-script-clash, contra-copresence, contra-name-handle-email.

var sinceRe = regexp.MustCompile(`(?i)\b(?:since|est\.?|established|member since|online since)\s+((?:19[89]\d|20[0-3]\d))\b`)

// contradictions runs every check over the accounts that belong to the best-matching person.
func contradictions(c *ctx) []models.Contradiction {
	rep, p := c.rep, c.primary
	if p == nil {
		return nil
	}
	own := map[string]bool{}
	for _, a := range p.Accounts {
		own[account.Key(a.Platform, a.Handle)] = true
	}
	var accts []models.Account
	for _, a := range rep.Accounts {
		if own[a.Key] && a.Org == "" {
			accts = append(accts, a)
		}
	}
	var out []models.Contradiction
	out = append(out, creationChecks(accts)...)
	out = append(out, timeZoneClash(accts)...)
	out = append(out, scriptClash(rep, accts)...)
	out = append(out, coPresence(rep, p)...)
	out = append(out, nameHandleEmail(p)...)
	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Severity] != rank[out[j].Severity] {
			return rank[out[i].Severity] < rank[out[j].Severity]
		}
		if out[i].Code != out[j].Code {
			return out[i].Code < out[j].Code
		}
		return out[i].A+out[i].B < out[j].A+out[j].B
	})
	return out
}

// creationChecks: an account created after the year its own bio says "since", and posts dated before the account was created.
func creationChecks(accts []models.Account) []models.Contradiction {
	var out []models.Contradiction
	for _, a := range accts {
		created, ok := parseDate(a.Created)
		if !ok {
			continue
		}
		if m := sinceRe.FindStringSubmatch(a.Bio); m != nil {
			if y, _ := strconv.Atoi(m[1]); y < created.Year() {
				out = append(out, models.Contradiction{Kind: "creation-date", Severity: "low", A: a.Key, Code: "contra-creation-after-claim",
					Args:     []string{a.Key, strconv.Itoa(created.Year()), m[1]},
					Why:      fmt.Sprintf("%s was created in %d, but its bio says “since %s”", a.Key, created.Year(), m[1]),
					Innocent: "the person moved here from an earlier account or handle, or “since” refers to their work, not to this account",
					Check:    "look at an archived copy of the profile or at the first post: an older account under another handle would explain it",
					Evidence: a.Evidence})
			}
		}
		if a.Activity != nil {
			if first, ok := parseDate(a.Activity.First); ok && first.Before(created.AddDate(0, 0, -1)) {
				out = append(out, models.Contradiction{Kind: "creation-date", Severity: "medium", A: a.Key, Code: "contra-post-before-creation",
					Args:     []string{a.Key, dayString(first), dayString(created)},
					Why:      fmt.Sprintf("%s has a post dated %s, before the account's creation date %s", a.Key, dayString(first), dayString(created)),
					Innocent: "an import of an older archive, a migrated account, or a creation date that the site shows differently (registration vs first public activity)",
					Check:    "open the earliest post and compare its date with the account's “joined” date",
					Evidence: a.Evidence})
			}
		}
	}
	return out
}

// timeZoneClash: two accounts of one person whose activity ranges cannot overlap even under the widest sleep assumption.
func timeZoneClash(accts []models.Account) []models.Contradiction {
	type rng struct {
		a      models.Account
		lo, hi float64
	}
	var rs []rng
	for _, a := range accts {
		if a.Activity == nil {
			continue
		}
		n := 0
		for _, h := range a.Activity.Hours {
			n += h
		}
		if n < geo.MinWeekEvents {
			continue
		}
		r, ok := geo.InferRange(a.Activity.Hours)
		if !ok || r.Wrapped {
			continue
		}
		rs = append(rs, rng{a, r.Lo, r.Hi})
	}
	var out []models.Contradiction
	for i := 0; i < len(rs); i++ {
		for j := i + 1; j < len(rs); j++ {
			if rangesMeet(rs[i].lo, rs[i].hi, rs[j].lo, rs[j].hi) {
				continue
			}
			x, y := rs[i], rs[j]
			out = append(out, models.Contradiction{Kind: "time-zone", Severity: "medium", A: x.a.Key, B: y.a.Key, Code: "contra-timezone-clash",
				Args:     []string{x.a.Key, geo.OffsetLabel(x.lo) + " to " + geo.OffsetLabel(x.hi), y.a.Key, geo.OffsetLabel(y.lo) + " to " + geo.OffsetLabel(y.hi)},
				Why:      fmt.Sprintf("the activity hours of %s fit UTC%s to UTC%s and those of %s fit UTC%s to UTC%s: the two ranges do not meet", x.a.Key, geo.OffsetLabel(x.lo)[3:], geo.OffsetLabel(x.hi)[3:], y.a.Key, geo.OffsetLabel(y.lo)[3:], geo.OffsetLabel(y.hi)[3:]),
				Innocent: "shift work, a scheduler or a cross-posting tool, travel, or the two accounts are not one person's",
				Check:    "compare the posting times of the two accounts on the same days; a scheduler posts at fixed minutes",
				Evidence: append(append([]string{}, x.a.Evidence...), y.a.Evidence...)})
		}
	}
	return out
}

// rangesMeet says whether two offset ranges share an offset, on a 24-hour circle.
func rangesMeet(lo1, hi1, lo2, hi2 float64) bool {
	for _, d := range []float64{-24, 0, 24} {
		if lo1 <= hi2+d && lo2+d <= hi1 {
			return true
		}
	}
	return false
}

// scriptClash: two accounts of one person written in different scripts only (each with enough text). It names a writing script, never a
// language community.
func scriptClash(rep *models.Report, accts []models.Account) []models.Contradiction {
	type sc struct {
		key, script string
		letters     int
	}
	var all []sc
	for _, a := range accts {
		counts := map[string]int{}
		total := 0
		add := func(s string) {
			for _, r := range s {
				if unicode.IsLetter(r) {
					if k := scriptOf(r); k != "" {
						counts[k]++
						total++
					}
				}
			}
		}
		add(a.Bio)
		for _, po := range rep.Posts {
			if account.Key(po.Platform, po.Handle) == a.Key && (po.Kind == "post" || po.Kind == "reply" || po.Kind == "comment") {
				add(po.Text)
			}
		}
		if total < 200 {
			continue
		}
		best, bn := "", 0
		for k, n := range counts {
			if n > bn || n == bn && k < best {
				best, bn = k, n
			}
		}
		if float64(bn) >= 0.9*float64(total) {
			all = append(all, sc{a.Key, best, total})
		}
	}
	var out []models.Contradiction
	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if all[i].script == all[j].script {
				continue
			}
			out = append(out, models.Contradiction{Kind: "language", Severity: "low", A: all[i].key, B: all[j].key, Code: "contra-script-clash",
				Args:     []string{all[i].key, all[i].script, all[j].key, all[j].script},
				Why:      fmt.Sprintf("%s is written almost only in %s script and %s almost only in %s script", all[i].key, all[i].script, all[j].key, all[j].script),
				Innocent: "people often keep a work account and a personal account in different languages; this says nothing about who they are",
				Check:    "check whether the two accounts share anything else (a link, a picture, an identifier) before reading this as a conflict"})
		}
	}
	return out
}

var takenLayouts = []string{"2006:01:02 15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC3339}

func parseTaken(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range takenLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, true
		}
		if len(s) > len(l) {
			if t, err := time.Parse(l, s[:len(l)]); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// coPresence: two pictures of the person with a GPS position and a capture time that are too far apart for the time between them
// (900 km/h, the speed of an airliner). The capture time has no zone, so the local-time difference of the two places (longitude / 15
// hours, plus two hours of slack for political zones) is taken off the interval before it is judged.
func coPresence(rep *models.Report, p *models.Identity) []models.Contradiction {
	type shot struct {
		url      string
		lat, lon float64
		t        time.Time
	}
	mine := map[string]bool{}
	for _, u := range p.Photos {
		mine[u] = true
	}
	var shots []shot
	for _, ph := range rep.Photos {
		if !mine[ph.URL] || ph.GPS == "" || ph.Taken == "" {
			continue
		}
		lat, lon, ok := parseLatLon(ph.GPS)
		t, ok2 := parseTaken(ph.Taken)
		if ok && ok2 {
			shots = append(shots, shot{ph.URL, lat, lon, t})
		}
	}
	sort.Slice(shots, func(i, j int) bool { return shots[i].t.Before(shots[j].t) })
	var out []models.Contradiction
	for i := 0; i < len(shots) && len(out) < 5; i++ {
		for j := i + 1; j < len(shots) && len(out) < 5; j++ {
			x, y := shots[i], shots[j]
			km := haversineKm(x.lat, x.lon, y.lat, y.lon)
			if km < 300 {
				continue
			}
			// UTC-ish difference: the local clock of each place runs ahead by longitude/15 hours
			dUTC := y.t.Sub(x.t) - time.Duration((y.lon-x.lon)/15*float64(time.Hour))
			gap := math.Abs(dUTC.Hours()) - 2
			if gap < 0 {
				gap = 0
			}
			if km/900 <= gap {
				continue
			}
			out = append(out, models.Contradiction{Kind: "co-presence", Severity: "medium", A: x.url, B: y.url, Code: "contra-copresence",
				Args:     []string{fmt.Sprintf("%.0f", km), fmt.Sprintf("%.1f", gap), x.t.Format("2006-01-02 15:04"), y.t.Format("2006-01-02 15:04")},
				Why:      fmt.Sprintf("two pictures taken %.0f km apart were stamped at most %.1f hours apart (%s and %s): faster than a flight", km, gap, x.t.Format("2006-01-02 15:04"), y.t.Format("2006-01-02 15:04")),
				Innocent: "a camera clock that was never set, a picture that was edited or re-saved later, or the pictures were taken by different people",
				Check:    "compare the files' other metadata (software, camera model) and look for the original upload date",
				Evidence: []string{x.url, y.url}})
		}
	}
	return out
}

// nameHandleEmail: a name, an e-mail address and a handle that pairwise share no word. Common (people use unrelated handles), so only low.
func nameHandleEmail(p *models.Identity) []models.Contradiction {
	if len(p.Names) == 0 || len(p.Emails) == 0 || len(p.Usernames) == 0 {
		return nil
	}
	name := wordSet(p.Names[0].Value)
	mail := p.Emails[0].Value
	local := mail
	if i := strings.IndexByte(mail, '@'); i > 0 {
		local = mail[:i]
	}
	user := p.Usernames[0].Value
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[i+1:]
	}
	touch := func(words map[string]bool, s string) bool {
		s = strings.ToLower(s)
		for w := range words {
			if len(w) >= 3 && strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	if len(name) == 0 || touch(name, local) || touch(name, user) {
		return nil
	}
	if a, b := strings.ToLower(local), strings.ToLower(user); len(a) >= 4 && len(b) >= 4 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return nil
	}
	return []models.Contradiction{{Kind: "name-handle-email", Severity: "low", A: p.Label, Code: "contra-name-handle-email",
		Args:     []string{p.Names[0].Value, mail, user},
		Why:      fmt.Sprintf("the name “%s”, the address %s and the handle %s share no word", p.Names[0].Value, mail, user),
		Innocent: "an address or handle chosen long ago, a nickname, or a shared mailbox; very common",
		Check:    "see which source ties the address and the handle to this person (the merge evidence on the person's card)"}}
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		out[w] = true
	}
	return out
}
