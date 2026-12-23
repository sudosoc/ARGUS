// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/models"
)

type acc struct {
	display   string
	platforms map[string]bool
	self      bool
	extra     int                        // tie-breaker: insertion order
	rank      int                        // for names: 0 profile name, 1 page or payment title, 2 commit author (lowest wins)
	forms     map[string]map[string]bool // the different spellings that were joined into this one, with the platforms that wrote each
}

type accList struct {
	items []*acc
	same  func(a, b string) bool
	pick  func(old, new string) string // which display value to keep when two merge
}

func (l *accList) add(val, platform string, self bool) { l.addRank(val, platform, self, 0) }

// addRank is add for names, remembering how trustworthy the kind of source is (see nameRank).
func (l *accList) addRank(val, platform string, self bool, rank int) {
	val = strings.TrimSpace(val)
	if val == "" {
		return
	}
	for _, it := range l.items {
		if l.same(it.display, val) {
			if !exact(it.display, val) {
				if it.forms == nil {
					it.forms = map[string]map[string]bool{it.display: {}}
					for p := range it.platforms {
						it.forms[it.display][p] = true
					}
				}
				if it.forms[val] == nil {
					it.forms[val] = map[string]bool{}
				}
				it.forms[val][platform] = true
			}
			it.platforms[platform] = true
			it.self = it.self || self
			if rank < it.rank {
				it.rank = rank
			}
			if l.pick != nil {
				it.display = l.pick(it.display, val)
			}
			return
		}
	}
	l.items = append(l.items, &acc{display: val, platforms: map[string]bool{platform: true}, self: self, extra: len(l.items), rank: rank})
}

// nameRank orders where a name was read: the owner's own name field, then a page or payment title, then a commit author line.
func nameRank(kind string) int {
	switch kind {
	case "title":
		return 1
	case "commit":
		return 2
	}
	return 0
}

var rankKind = [3]string{"profile", "title", "commit"}

func (l *accList) facts() []models.Fact {
	out := make([]models.Fact, 0, len(l.items))
	for _, it := range l.items {
		var src []string
		for p := range it.platforms {
			src = append(src, p)
		}
		sort.Strings(src)
		f := models.Fact{Value: it.display, Sources: src, Confirmed: len(src) >= 2, Self: it.self, Trust: factTrust(src, it.self), Kind: rankKind[min(it.rank, 2)]}
		if len(it.forms) > 1 && len(src) >= 2 {
			f.Note = formsNote(it)
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Confirmed != out[j].Confirmed {
			return out[i].Confirmed
		}
		if len(out[i].Sources) != len(out[j].Sources) {
			return len(out[i].Sources) > len(out[j].Sources)
		}
		return out[i].Self && !out[j].Self
	})
	return out
}

// longerName keeps the fuller spelling, but when one spelling is Arabic script and the other Latin the Latin one stays: the
// operator reads and searches it, and "longer" in letters says nothing across scripts.
func longerName(a, b string) string {
	if aa, ab := isArabic(a), isArabic(b); aa != ab {
		if aa {
			return b
		}
		return a
	}
	return longer(a, b)
}

func longer(a, b string) string {
	if utf8.RuneCountInString(b) > utf8.RuneCountInString(a) { // letters, not bytes: an Arabic name is not longer than a Latin one for it
		return b
	}
	return a
}

func exact(a, b string) bool { return fold(a) == fold(b) }

func sameHost(a, b string) bool { return normSite(a) == normSite(b) }

func normSite(s string) string {
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return strings.ToLower(s)
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + strings.TrimSuffix(u.Path, "/")
}

func sameDigits(a, b string) bool {
	da, db := digits(a), digits(b)
	if len(da) == 0 || len(db) == 0 {
		return false
	}
	if len(da) < 7 || len(db) < 7 {
		return da == db
	}
	n := min(len(da), len(db), 9)
	return da[len(da)-n:] == db[len(db)-n:]
}

func noisyOr(ws ...float64) float64 {
	p := 1.0
	for _, w := range ws {
		p *= 1 - w
	}
	return 1 - p
}

var authoritative = map[string]bool{"LinkedIn": true, "ORCID": true, "Wikidata": true, "GitHub": true, "Website": true, "CV": true, "Keybase": true}

// build merges one cluster of records into an Identity and scores it.
func build(nodes []*node, members []int, a Anchors, reasons []string, edges []edge) models.Identity {
	names := &accList{same: func(x, y string) bool { return MatchNames(x, y) == NameStrong }, pick: longer}
	heads := &accList{same: exact}
	emps := &accList{same: overlap, pick: longer}
	locs := &accList{same: overlap, pick: longer}
	edu := &accList{same: overlap, pick: longer}
	ints := &accList{same: exact}
	emails := &accList{same: exact}
	phones := &accList{same: sameDigits}
	users := &accList{same: exact}
	sites := &accList{same: sameHost}

	id := models.Identity{IDs: map[string]string{}}
	photoSeen := map[string]bool{}
	platforms := map[string]bool{}
	var bioBest string
	var bioSelf bool

	for _, i := range members {
		r := nodes[i].in.Rec
		src := nodes[i].in.Source
		platforms[r.Platform] = true
		id.Records = append(id.Records, models.RecordRef{Platform: r.Platform, URL: r.URL, Source: src, Self: r.Self, Key: recordKey(nodes[i].in)})
		names.addRank(r.Name, r.Platform, r.Self, nameRank(r.NameKind))
		for _, n := range r.AltNames {
			names.addRank(n, r.Platform, r.Self, 2) // an alternative spelling comes from a commit author list
		}
		heads.add(r.Headline, r.Platform, r.Self)
		for _, e := range r.Employers {
			emps.add(e, r.Platform, r.Self)
		}
		for _, e := range r.Roles {
			heads.add(e, r.Platform, r.Self)
		}
		locs.add(r.Location, r.Platform, r.Self)
		for _, e := range r.Education {
			edu.add(e, r.Platform, r.Self)
		}
		for _, e := range r.Interests {
			ints.add(e, r.Platform, r.Self)
		}
		for _, e := range r.Emails {
			emails.add(strings.ToLower(e), r.Platform, r.Self)
		}
		for _, e := range r.Phones {
			phones.add(e, r.Platform, r.Self)
		}
		for _, e := range r.Usernames {
			users.add(e, r.Platform, r.Self)
		}
		if r.Self && r.URL != "" {
			if k := acctKey(r.URL); k != "" {
				p := strings.SplitN(k, ":", 3)
				users.add(p[1]+":"+p[2], r.Platform, true)
			}
		}
		for _, w := range r.Websites {
			if acctKey(w) == "" {
				sites.add(w, r.Platform, r.Self)
			}
		}
		if r.Photo != "" && !photoSeen[r.Photo] {
			photoSeen[r.Photo] = true
			id.Photos = append(id.Photos, r.Photo)
		}
		if r.Platform == "CV" && r.URL != "" {
			id.Docs = append(id.Docs, r.URL)
		}
		if r.Bio != "" && (len(r.Bio) > len(bioBest) || (r.Self && !bioSelf)) {
			bioBest, bioSelf = r.Bio, r.Self
		}
		for k, v := range r.IDs {
			id.IDs[k] = v
		}
	}
	id.Names, id.Headlines, id.Employers, id.Locations = names.facts(), heads.facts(), emps.facts(), locs.facts()
	id.Education, id.Interests, id.Emails, id.Phones = edu.facts(), ints.facts(), emails.facts(), phones.facts()
	id.Usernames, id.Websites = users.facts(), sites.facts()
	id.Accounts = summarizeAccounts(nodes, members)
	corroborateNames(&id)
	orderNames(&id)
	id.Bio = bioBest
	id.Reasons = reasons
	pos := map[int]int{}
	for k, i := range members {
		pos[i] = k
	}
	kinds := map[string]bool{}
	for _, e := range edges {
		id.Merges = append(id.Merges, models.Merge{A: pos[e.a], B: pos[e.b], Kind: e.kind, Strength: e.strength, Reason: e.reason, Code: e.code, Args: e.args})
		kinds[e.kind] = true
	}
	if len(id.IDs) == 0 {
		id.IDs = nil
	}

	score, matched := scoreIdentity(&id, a, len(platforms))
	id.Score, id.Matched = score, matched
	id.Conflicts = conflicts(&id)
	id.Label = label(&id)
	return id
}

// orderNames puts the best name first: the owner's own name field, then a page or payment title, then a commit author. Within one
// kind the fuller name (more words) leads, then the order the sources came in. A handle shown as a name goes last and never leads.
func orderNames(id *models.Identity) {
	rk := func(f models.Fact) int {
		for i, k := range rankKind {
			if f.Kind == k {
				return i
			}
		}
		return 0
	}
	sort.SliceStable(id.Names, func(i, j int) bool {
		a, b := id.Names[i], id.Names[j]
		if ha, hb := handleLike(a.Value, id), handleLike(b.Value, id); ha != hb {
			return hb
		}
		if rk(a) != rk(b) {
			return rk(a) < rk(b)
		}
		if wa, wb := len(strings.Fields(a.Value)), len(strings.Fields(b.Value)); wa != wb {
			return wa > wb
		}
		return false
	})
}

func label(id *models.Identity) string {
	name := "Unnamed profile"
	if len(id.Names) > 0 && !handleLike(id.Names[0].Value, id) {
		name = id.Names[0].Value
	}
	var tail []string
	if len(id.Headlines) > 0 {
		tail = append(tail, id.Headlines[0].Value)
	} else if len(id.Employers) > 0 {
		tail = append(tail, id.Employers[0].Value)
	}
	if len(id.Locations) > 0 {
		tail = append(tail, id.Locations[0].Value)
	}
	if len(tail) == 0 {
		return name
	}
	return name + " — " + strings.Join(tail, ", ")
}

func conflicts(id *models.Identity) []string {
	var out []string
	if len(id.Locations) > 1 {
		disjoint := true
		for i := 0; i < len(id.Locations) && disjoint; i++ {
			for j := i + 1; j < len(id.Locations); j++ {
				if overlap(id.Locations[i].Value, id.Locations[j].Value) {
					disjoint = false
					break
				}
			}
		}
		if disjoint {
			var v []string
			for _, l := range id.Locations {
				v = append(v, l.Value)
			}
			out = append(out, "sources place this person in different locations: "+strings.Join(v, " | ")+" (they may have moved, or these may be different people)")
		}
	}
	// a handle shown as a "name" ("sudosoc" next to "Seif Alsayed") is not a different name, so it is not compared
	var people []string
	for _, n := range id.Names {
		if !handleLike(n.Value, id) {
			people = append(people, n.Value)
		}
	}
	for i := 1; i < len(people); i++ {
		if MatchNames(people[0], people[i]) == NameNone {
			out = append(out, "names differ across sources: "+people[0]+" vs "+people[i])
			break
		}
	}
	return out
}

// handleLike reports whether a "name" is really one of the identity's handles: a single word that equals a username it uses.
func handleLike(n string, id *models.Identity) bool {
	n = strings.ToLower(strings.TrimSpace(n))
	if n == "" || strings.ContainsAny(n, " \t") {
		return false
	}
	for _, u := range id.Usernames {
		h := strings.ToLower(u.Value)
		if _, rest, ok := strings.Cut(h, ":"); ok {
			h = rest
		}
		if h == n {
			return true
		}
	}
	return false
}

// scoreIdentity rates how well an identity matches the supplied anchors.
func scoreIdentity(id *models.Identity, a Anchors, platformCount int) (float64, []string) {
	var ws []float64
	var matched []string
	hit := func(name string, w float64) { ws = append(ws, w); matched = append(matched, name) }
	anchored := false

	if a.Name != "" {
		anchored = true
		best := NameNone
		for _, n := range id.Names {
			if m := MatchNames(a.Name, n.Value); m > best {
				best = m
			}
		}
		switch best {
		case NameStrong:
			hit("name", 0.30)
		case NamePartial:
			hit("name (partial)", 0.12)
		}
	}
	if a.Email != "" {
		anchored = true
		for _, e := range id.Emails {
			if strings.EqualFold(e.Value, a.Email) {
				hit("e-mail", 0.60)
				break
			}
		}
	}
	if a.Phone != "" {
		anchored = true
		for _, p := range id.Phones {
			if sameDigits(p.Value, a.Phone) {
				hit("phone", 0.60)
				break
			}
		}
	}
	if a.Username != "" {
		anchored = true
		for _, u := range id.Usernames {
			if _, h, ok := strings.Cut(u.Value, ":"); ok && strings.EqualFold(strings.TrimPrefix(h, "@"), a.Username) {
				// The handle is what the records were searched by, so every candidate shares it. It is worth little on a
				// single unconfirmed account and more once other evidence (a link, a picture, an e-mail) ties accounts together.
				if len(id.Merges) == 0 {
					hit("username", 0.15)
				} else {
					hit("username", 0.35)
				}
				break
			}
		}
	}
	if a.Alias != "" {
		anchored = true
		fa := strings.ReplaceAll(fold(a.Alias), " ", "")
		found := false
		for _, u := range id.Usernames {
			if _, h, ok := strings.Cut(u.Value, ":"); ok && strings.ReplaceAll(fold(h), " ", "") == fa {
				found = true
			}
		}
		for _, n := range id.Names {
			if strings.ReplaceAll(fold(n.Value), " ", "") == fa {
				found = true
			}
		}
		if found {
			hit("alias", 0.18)
		}
	}
	if a.Domain != "" {
		anchored = true
		d := strings.ToLower(a.Domain)
		ok := false
		for _, s := range id.Websites {
			h := strings.SplitN(normSite(s.Value), "/", 2)[0]
			if h == d || strings.HasSuffix(h, "."+d) {
				ok = true
			}
		}
		for _, e := range id.Emails {
			if _, dom, cut := strings.Cut(e.Value, "@"); cut && (dom == d || strings.HasSuffix(dom, "."+d)) {
				ok = true
			}
		}
		if ok {
			hit("domain", 0.40)
		}
	}
	if a.Company != "" {
		anchored = true
		for _, e := range id.Employers {
			if overlap(e.Value, a.Company) {
				hit("company", 0.22)
				break
			}
		}
	}
	if a.Location != "" {
		anchored = true
		for _, l := range id.Locations {
			if overlap(l.Value, a.Location) {
				hit("location", 0.15)
				break
			}
		}
	}
	for _, link := range a.Links {
		anchored = true
		want := acctKey(link)
		for _, r := range id.Records {
			if r.URL != "" && (strings.EqualFold(strings.TrimSuffix(r.URL, "/"), strings.TrimSuffix(link, "/")) || (want != "" && acctKey(r.URL) == want)) {
				hit("profile link", 0.70)
				break
			}
		}
	}

	// the evidence that tied records together: each kind counts once, by its strongest piece
	best := map[string]float64{}
	for _, m := range id.Merges {
		if m.Strength > best[m.Kind] {
			best[m.Kind] = m.Strength
		}
	}
	kindNames := make([]string, 0, len(best))
	for kind := range best {
		kindNames = append(kindNames, kind)
	}
	sort.Strings(kindNames)
	for _, kind := range kindNames {
		st := best[kind]
		switch kind {
		case "identifier":
			hit("linked by "+kind, 0.30*st/0.9)
		case "picture":
			hit("linked by a shared picture", 0.20*st/0.6)
		case "name":
			hit("linked by name and details", 0.12*st/0.45)
		}
	}
	// independent corroboration: the more platforms agree, the likelier it is one real person
	if platformCount > 1 {
		ws = append(ws, minF(0.2, 0.05*float64(platformCount-1)))
	}
	// a profile with many independently stated facts is likelier to be a real,
	// well-documented person than a thin stub (also breaks ties between candidates)
	facts := len(id.Employers) + len(id.Locations) + len(id.Education) + len(id.Interests) + len(id.Emails) +
		len(id.Phones) + len(id.Websites) + len(id.Usernames) + len(id.Headlines)
	if facts > 0 {
		ws = append(ws, minF(0.15, 0.012*float64(facts)))
	}
	score := noisyOr(ws...)
	if !anchored {
		score = noisyOr(0.2, score)
	}

	// contradictions with what the operator said
	if a.Name != "" && !containsPrefix(matched, "name") {
		for _, n := range id.Names {
			if !handleLike(n.Value, id) { // only a handle stated as a name says nothing against the name the operator typed
				score *= 0.5
				break
			}
		}
	}
	if a.Location != "" && len(id.Locations) > 0 && !contains(matched, "location") {
		score *= 0.8
	}
	if a.Company != "" && len(id.Employers) > 0 && !contains(matched, "company") {
		score *= 0.88
	}
	return minF(score, 0.99), matched
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func containsPrefix(s []string, p string) bool {
	for _, x := range s {
		if strings.HasPrefix(x, p) {
			return true
		}
	}
	return false
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// corroborateNames joins names two independent platforms state in different lengths when the shorter is the first words of the
// longer ("Seif Alsayed" on a payment page, "Seif Alsayed Ali" on a profile): a first name and family name that agree. The longer form
// is kept, the sources of both count, the fact says which platform gave which form, and it is marked as stated by several platforms.
// A name is never joined with one from the same platform (that is a variant, not a second source), nor with a handle.
func corroborateNames(id *models.Identity) {
	toks := func(s string) []string { return strings.Fields(fold(s)) }
	prefix := func(short, long []string) bool {
		if len(short) < 2 || len(long) <= len(short) {
			return false
		}
		for i := range short {
			if short[i] != long[i] {
				return false
			}
		}
		return true
	}
	disjoint := func(a, b []string) bool {
		for _, x := range a {
			for _, y := range b {
				if x == y {
					return false
				}
			}
		}
		return true
	}
	rk := func(k string) int {
		for i, r := range rankKind {
			if k == r {
				return i
			}
		}
		return 0
	}
	drop := map[int]bool{}
	for i := range id.Names {
		for j := range id.Names {
			if i == j || drop[i] || drop[j] {
				continue
			}
			s, l := &id.Names[i], &id.Names[j]
			if handleLike(s.Value, id) || handleLike(l.Value, id) || !prefix(toks(s.Value), toks(l.Value)) || !disjoint(s.Sources, l.Sources) {
				continue
			}
			own := append([]string{}, l.Sources...)
			l.Sources = append(append([]string{}, l.Sources...), s.Sources...)
			sort.Strings(l.Sources)
			l.Confirmed, l.Self = true, l.Self || s.Self
			l.Trust = factTrust(l.Sources, l.Self)
			if rk(s.Kind) < rk(l.Kind) {
				l.Kind = s.Kind
			}
			l.Note = fmt.Sprintf("stated by %d platforms: %s as “%s”, %s as “%s”; the longer form is shown",
				len(l.Sources), strings.Join(s.Sources, "/"), s.Value, strings.Join(own, "/"), l.Value)
			drop[i] = true
		}
	}
	if len(drop) == 0 {
		return
	}
	kept := id.Names[:0:0]
	for i, f := range id.Names {
		if !drop[i] {
			kept = append(kept, f)
		}
	}
	id.Names = kept
}

// formsNote says which platform wrote which spelling of a name that several platforms stated in different lengths.
func formsNote(it *acc) string {
	var forms []string
	for v := range it.forms {
		forms = append(forms, v)
	}
	sort.Slice(forms, func(i, j int) bool {
		if len(forms[i]) != len(forms[j]) {
			return len(forms[i]) < len(forms[j])
		}
		return forms[i] < forms[j]
	})
	var parts []string
	for _, v := range forms {
		var ps []string
		for p := range it.forms[v] {
			ps = append(ps, p)
		}
		sort.Strings(ps)
		parts = append(parts, fmt.Sprintf("%s as “%s”", strings.Join(ps, "/"), v))
	}
	return fmt.Sprintf("stated by %d platforms: %s; the longer form is shown", len(it.platforms), strings.Join(parts, ", "))
}
