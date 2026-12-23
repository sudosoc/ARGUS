// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package account turns what the collectors found into one record per public account: its card, the links it lists
// (classified), the other accounts it claims, how active it is, what changed since the last time it was read, and the
// evidence every field came from. It reads the report; it fetches nothing.
package account

import (
	"github.com/sudosoc/argus/internal/pagecheck"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// Platform reduces a platform name to its key form: "Stack Overflow" -> "stackoverflow".
func Platform(p string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(p) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	switch s := b.String(); s {
	case "x":
		return "twitter"
	default:
		return s
	}
}

// Key is the account key: platform:handle, lower case, without "@".
func Key(platform, handle string) string {
	return Platform(platform) + ":" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
}

// Locator returns a function that finds the account a post, text or claim belongs to. A handle that states its server
// (fox@one.example) must match that account exactly; one that does not (fox) matches the account only when exactly one
// account of the platform has that name, so two accounts that differ only by server are never mixed. "" means none.
func Locator(keys []string) func(platform, handle string) string {
	set := map[string]bool{}
	base := map[string][]string{}
	for _, k := range keys {
		set[k] = true
		if p, h, ok := strings.Cut(k, ":"); ok {
			b := p + ":" + baseHandle(h)
			base[b] = append(base[b], k)
		}
	}
	return func(platform, handle string) string {
		full := Key(platform, handle)
		if set[full] {
			return full
		}
		if strings.Contains(strings.TrimPrefix(strings.TrimSpace(handle), "@"), "@") {
			return "" // names a server and no account has it
		}
		if c := base[Platform(platform)+":"+baseHandle(handle)]; len(c) == 1 {
			return c[0]
		}
		return ""
	}
}

var numberKeys = []string{"followers", "following", "posts", "likes", "videos", "threads", "subscribers", "friends", "audience", "long videos"}
var idKeys = map[string]string{"numeric id": "numeric id", "steam id": "steam id", "user id": "user id"}

// Build assembles the accounts of a finished report. hist may be nil (no history is kept or compared).
func Build(rep *models.Report, hist *history.Store, now time.Time) []models.Account {
	hashOf := map[string]string{}
	for _, p := range rep.Photos {
		if len(p.DHash) == 16 && p.Brand == "" {
			hashOf[p.URL] = p.DHash
		}
	}
	accts := map[string]*models.Account{}
	var order []string
	get := func(plat, handle string) *models.Account {
		k := Key(plat, handle)
		if a := accts[k]; a != nil {
			return a
		}
		a := &models.Account{Key: k, Platform: plat, Handle: strings.ToLower(strings.TrimPrefix(handle, "@"))}
		accts[k] = a
		order = append(order, k)
		return a
	}
	for _, f := range rep.Findings {
		if f.Status != models.StatusFound && f.Status != models.StatusUncertain {
			continue
		}
		handle, plat := "", ""
		switch {
		case f.Record != nil:
			plat = f.Record.Platform
			for _, u := range f.Record.Usernames {
				if p, h, ok := strings.Cut(u, ":"); ok && Platform(p) == Platform(plat) && h != "" {
					handle = h
					break
				}
			}
			if handle == "" {
				handle = f.Details["account"]
			}
		case f.PostSource != nil:
			plat, handle = f.PostSource.Platform, f.PostSource.Handle
		}
		if plat == "" || handle == "" {
			continue
		}
		if i := strings.IndexByte(handle, '@'); i > 0 && Platform(plat) == "mastodon" { // name@server
			handle = handle[:i] + "@" + handle[i+1:]
		}
		a := get(plat, handle)
		mergeFinding(a, f)
	}
	locate := Locator(order)
	byAccount := map[string][]models.Post{} // posts grouped once, so the work stays linear in the number of posts
	for _, p := range rep.Posts {
		if k := locate(p.Platform, p.Handle); k != "" {
			byAccount[k] = append(byAccount[k], p)
		}
	}
	var out []models.Account
	for _, k := range order {
		a := accts[k]
		a.Name = pagecheck.StructuredName(a.Name, a.Platform, a.Handle) // a page-title template is not a name; a short API display name is
		if org, why := pagecheck.Organisation(a.Name, a.Bio, a.Numbers); org {
			a.Org = why
		}
		classify(a)
		activity(a, byAccount[a.Key])
		if hist != nil {
			snapshot(a, hashOf, hist, now)
		}
		out = append(out, *a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Platform != out[j].Platform {
			return strings.ToLower(out[i].Platform) < strings.ToLower(out[j].Platform)
		}
		return out[i].Handle < out[j].Handle
	})
	return out
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func mergeFinding(a *models.Account, f models.Finding) {
	if r := f.Record; r != nil {
		a.URL = first(a.URL, r.URL)
		a.Name = first(a.Name, pagecheck.StructuredName(r.Name, a.Platform, a.Handle)) // a handle given as a name never blocks the real one
		if len(r.Bio) > len(a.Bio) {
			a.Bio = r.Bio
		}
		a.Photo = first(a.Photo, r.Photo)
		a.Emails = union(a.Emails, r.Emails)
		a.Phones = union(a.Phones, r.Phones)
		for _, w := range r.Websites {
			addLink(a, w, "profile")
		}
		for k, v := range r.IDs {
			if a.IDs == nil {
				a.IDs = map[string]string{}
			}
			a.IDs[k] = v
		}
		// the record's numbers under the names the account card already uses ("long videos", "public repos")
		for _, k := range models.StatKeys {
			v := r.Stats[k]
			if v == "" {
				continue
			}
			name := k
			if ns := models.StatDetailNames(k); len(ns) > 0 {
				name = ns[0]
			}
			if a.Numbers == nil {
				a.Numbers = map[string]string{}
			}
			if a.Numbers[name] == "" {
				a.Numbers[name] = v
			}
		}
		a.Verified = a.Verified || r.Verified
		a.Private = a.Private || r.Private
	}
	if f.PostSource != nil {
		a.URL = first(a.URL, f.PostSource.URL)
	}
	d := f.Details
	for _, k := range numberKeys {
		if v := d[k]; v != "" {
			if a.Numbers == nil {
				a.Numbers = map[string]string{}
			}
			if a.Numbers[k] == "" {
				a.Numbers[k] = v
			}
		}
	}
	for dk, ik := range idKeys {
		if v := d[dk]; v != "" {
			if a.IDs == nil {
				a.IDs = map[string]string{}
			}
			a.IDs[ik] = v
		}
	}
	if v := d["created"]; v != "" && a.Created == "" {
		a.Created = v
	}
	if d["verified"] == "yes" {
		a.Verified = true
	}
	if strings.HasPrefix(d["private"], "yes") {
		a.Private = true
	}
	for _, l := range strings.Split(d["links"], " · ") {
		addLink(a, l, "link page or bio")
	}
	// accounts the personal site(s) this profile links to say are the owner's
	confirmed := d["verified by their own site"] != ""
	siteKeys := make([]string, 0, 4)
	for k := range d {
		if strings.HasPrefix(k, "site ") && strings.HasSuffix(k, " links to") {
			siteKeys = append(siteKeys, k)
		}
	}
	sort.Strings(siteKeys) // claims are added in the same order on every run
	for _, k := range siteKeys {
		for _, item := range strings.Split(d[k], " · ") {
			if p, h, ok := strings.Cut(item, ": "); ok {
				via := "a personal site that does not link back (a lead only)"
				if confirmed {
					via = "a personal site that links back to this profile"
				}
				addClaim(a, models.Claimed{Platform: p, Handle: strings.ToLower(h), Via: via, Confirmed: confirmed})
			}
		}
	}
	a.Sources = union(a.Sources, []string{f.Source})
	a.Evidence = union(a.Evidence, f.EvidenceIDs)
}

func addLink(a *models.Account, u, source string) {
	u = strings.TrimSpace(u)
	if !strings.HasPrefix(u, "http") {
		return
	}
	for _, l := range a.Links {
		if strings.EqualFold(strings.TrimRight(l.URL, "/"), strings.TrimRight(u, "/")) {
			return
		}
	}
	a.Links = append(a.Links, models.Link{URL: u, Kind: LinkKind(u), Source: source})
}

func addClaim(a *models.Account, c models.Claimed) {
	if c.Handle == "" || (Platform(c.Platform) == Platform(a.Platform) && strings.EqualFold(c.Handle, strings.SplitN(a.Handle, "@", 2)[0])) {
		return
	}
	for i, x := range a.Claimed {
		if Platform(x.Platform) == Platform(c.Platform) && strings.EqualFold(x.Handle, c.Handle) {
			if c.Confirmed && !x.Confirmed {
				a.Claimed[i] = c
			}
			return
		}
	}
	a.Claimed = append(a.Claimed, c)
}

// classify fills the claimed accounts from the bio and the social links, and orders the links.
func classify(a *models.Account) {
	for _, c := range ClaimedFromText(a.Bio) {
		addClaim(a, c)
	}
	for _, l := range a.Links {
		if l.Kind == "social" || l.Kind == "link-page" {
			for _, p := range extract.Social([]string{l.URL}) {
				addClaim(a, models.Claimed{Platform: p.Platform, Handle: strings.ToLower(p.Handle), URL: p.URL, Via: "a link on the profile (" + l.Source + ")"})
			}
		}
	}
	sort.SliceStable(a.Links, func(i, j int) bool { return a.Links[i].Kind < a.Links[j].Kind })
	sort.SliceStable(a.Claimed, func(i, j int) bool { return a.Claimed[i].Platform < a.Claimed[j].Platform })
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	for _, x := range a {
		seen[strings.ToLower(x)] = true
	}
	for _, x := range b {
		if x != "" && !seen[strings.ToLower(x)] {
			seen[strings.ToLower(x)] = true
			a = append(a, x)
		}
	}
	return a
}

// ParseCount reads "1,234", "1.2K", "3.4M".
func ParseCount(s string) float64 {
	s = strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(s, " ", "")))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "K"):
		mult, s = 1e3, strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "M"):
		mult, s = 1e6, strings.TrimSuffix(s, "M")
	case strings.HasSuffix(s, "B"):
		mult, s = 1e9, strings.TrimSuffix(s, "B")
	}
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return f * mult
}

func baseHandle(h string) string {
	return strings.ToLower(strings.SplitN(strings.TrimPrefix(h, "@"), "@", 2)[0])
}

// activity summarises the posts of the account.
func activity(a *models.Account, own []models.Post) {
	if len(own) == 0 {
		return
	}
	act := &models.Activity{Posts: len(own)}
	var times []time.Time
	tags, men := map[string]int{}, map[string]int{}
	var likes, replies, counted int
	for _, p := range own {
		if t, err := time.Parse(time.RFC3339, p.Time); err == nil {
			if p.Kind != "boost" && p.Kind != "star" {
				times = append(times, t)
				act.Hours[t.UTC().Hour()]++
			}
		}
		for _, t := range p.Tags {
			tags[strings.ToLower(strings.TrimPrefix(t, "#"))]++
		}
		for _, m := range p.Mentions {
			men[strings.ToLower(strings.TrimPrefix(m, "@"))]++
		}
		if p.Likes > 0 || p.Replies > 0 {
			counted++
			likes += p.Likes
			replies += p.Replies
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	if n := len(times); n > 0 {
		act.First, act.Last = times[0].UTC().Format("2006-01-02"), times[n-1].UTC().Format("2006-01-02")
		if span := times[n-1].Sub(times[0]).Hours() / 24 / 7; span >= 1 {
			act.PerWeek = float64(int(float64(n)/span*10+0.5)) / 10
		}
		for i := 1; i < n; i++ {
			if g := int(times[i].Sub(times[i-1]).Hours() / 24); g > act.LongestGapDays {
				act.LongestGapDays = g
			}
		}
	}
	best := 0
	for h, c := range act.Hours {
		if c > act.Hours[best] {
			best = h
		}
	}
	act.PeakHourUTC = best
	if counted >= 3 {
		act.AvgLikes = float64(int(float64(likes)/float64(counted)*10+0.5)) / 10
		act.AvgReplies = float64(int(float64(replies)/float64(counted)*10+0.5)) / 10
		if f := ParseCount(a.Numbers["followers"]); f > 0 {
			act.EngagementRate = float64(int((act.AvgLikes+act.AvgReplies)/f*10000+0.5)) / 10000
		}
	}
	a.Activity = act
	a.TopTags = top(tags, 8, true)
	a.TopMen = top(men, 8, true)
}

// top returns the n most frequent keys; protected topics and names are left out (see package sensitive).
func top(m map[string]int, n int, filter bool) []models.Labelled {
	var out []models.Labelled
	for k, v := range m {
		if k != "" {
			out = append(out, models.Labelled{Label: k, N: v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Label < out[j].Label
	})
	if !filter {
		if len(out) > n {
			out = out[:n]
		}
		return out
	}
	// the word list is checked from the top only until n entries are kept, not for every key of a large map
	kept := out[:0]
	for _, l := range out {
		if len(kept) == n {
			break
		}
		if !sensitive.IsTag(l.Label) {
			kept = append(kept, l)
		}
	}
	return kept
}

// snapshot records the account in the history and fills in what changed since the last reading.
func snapshot(a *models.Account, hashOf map[string]string, hist *history.Store, now time.Time) {
	var links []string
	for _, l := range a.Links {
		if l.Kind == "shortener" {
			continue
		}
		if u, err := url.Parse(l.URL); err == nil && u.Hostname() != "" {
			links = append(links, strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")+strings.TrimRight(strings.ToLower(u.EscapedPath()), "/"))
		}
	}
	sort.Strings(links)
	snap := history.Snapshot{At: now.UTC(), Name: a.Name, Bio: a.Bio, PhotoHash: hashOf[a.Photo], Links: links, Numbers: a.Numbers, Private: a.Private}
	if a.Name == "" && a.Bio == "" && a.Photo == "" && len(links) == 0 {
		return // nothing readable: do not record an empty reading
	}
	changes, seen := hist.Observe(a.Key, snap)
	a.Changes, a.Seen = readChanges(changes, snap), seen
}

// readChanges keeps the changes a reading can really show. A reading that lacks something (a collector that returned only
// the name, a partly walled page) must not be reported as the owner removing it: a bio or link list only changes when both
// readings have one, and a profile only "became public" when the owner did something, which one reading cannot show.
func readChanges(in []models.Change, now history.Snapshot) []models.Change {
	var out []models.Change
	for _, c := range in {
		switch c.Field {
		case "bio":
			if strings.TrimSpace(c.Old) == "" || strings.TrimSpace(c.New) == "" {
				continue
			}
		case "links":
			if len(now.Links) == 0 || strings.TrimSpace(strings.TrimPrefix(c.Old, "removed:")) == "" {
				continue
			}
		case "visibility":
			if c.Old != "public" {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
