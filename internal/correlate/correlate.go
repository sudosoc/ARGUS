// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package correlate weighs the public evidence that two accounts belong to one person, and finds the public connections
// between accounts.
//
// Every signal has a weight (how convincing it would be alone), a source (what each side was read from, with evidence ids)
// and a reason in words. Independent signals combine; contrary evidence lowers the result. Two things are never done:
// similarity alone never makes a pair "likely" or "the same" (a copied picture, name and bio is also what an impersonation
// looks like), a shared username with no picture, link, mention or identifier behind it is not listed at all, and writing
// style never counts for more than a little. The strongest signal is the owners' own statement: each account
// pointing at the other.
package correlate

import (
	"fmt"
	"math/bits"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
)

// Caveat is attached to every correlation.
const Caveat = "Similarity is not proof of identity: a copied picture, name and bio is also what an impersonation looks like. Cross-references that each account makes to the other are the strongest signal here; writing style is the weakest."

// crossWindow is how close in time cross-posts are (posts.CrossPostWindow), as the reasons say it.
const crossWindow = "48 hours"

const (
	minListed = 0.3 // a pair is listed from this score
	maxPairs  = 300
)

// Run computes the correlations and relations of a report that already has its accounts.
func Run(rep *models.Report) ([]models.Correlation, []models.Relation) {
	acc := rep.Accounts
	if len(acc) == 0 {
		return nil, nil
	}
	idx := newIndex(rep)
	var out []models.Correlation
	for i := 0; i < len(acc); i++ {
		for j := i + 1; j < len(acc); j++ {
			if acc[i].Org != "" || acc[j].Org != "" || !idx.related(i, j) {
				continue // an organisation's page is an account that exists, never one that is linked to a person
			}
			if c, ok := pair(idx, acc[i], acc[j]); ok {
				out = append(out, c)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].A+out[i].B < out[j].A+out[j].B
	})
	if len(out) > maxPairs {
		out = out[:maxPairs]
	}
	return out, relations(rep)
}

type index struct {
	hash      map[string]uint64 // photo url -> dhash
	hashUsed  map[uint64]int    // how many accounts use exactly this picture (a default avatar is used by many)
	texts     map[string][]string
	style     map[string]*Style // computed on demand, only for accounts that are already candidates
	styled    map[string]bool
	byKey     map[string]models.Account
	per       []accInfo // cheap facts about each account, parallel to Report.Accounts
	keysOrder []string
	tokenDF   map[string]int // how many accounts carry each name word: a word on many accounts says nothing
	nameCount map[string]int // how many accounts of this scan carry exactly this full name (a namesake storm says nothing)
	cross     map[[2]string]crossPosts
	nameMatch map[[2]string]identity.NameMatch // MatchNames by pair, remembered for one run
}

// crossPosts is what the posts collectors' cross-posting check found for one pair of accounts (models.CrossPostCategory).
type crossPosts struct {
	text, link int
	source     string
}

// crossKey orders two account keys so a pair has one key.
func crossKey(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

// accInfo holds what is needed to decide quickly whether two accounts have anything in common.
type accInfo struct {
	norm   string
	grams  map[string]bool
	tokens map[string]bool // name words of four letters or more
	keys   map[string]bool // e-mails, phones, ids, own-site and link-page addresses
	hash   uint64
	hasH   bool
	claims map[string]bool // platform:handle of the accounts it names
}

func (ix *index) matchNames(a, b string) identity.NameMatch {
	k := [2]string{a, b}
	if m, ok := ix.nameMatch[k]; ok {
		return m
	}
	if ix.nameMatch == nil {
		ix.nameMatch = map[[2]string]identity.NameMatch{}
	}
	m := identity.MatchNames(a, b)
	ix.nameMatch[k] = m
	return m
}

func newIndex(rep *models.Report) *index {
	ix := &index{hash: map[string]uint64{}, hashUsed: map[uint64]int{}, style: map[string]*Style{}, styled: map[string]bool{}, byKey: map[string]models.Account{}}
	for _, p := range rep.Photos {
		if len(p.DHash) == 16 && p.Brand == "" {
			if v, err := strconv.ParseUint(p.DHash, 16, 64); err == nil {
				ix.hash[p.URL] = v
			}
		}
	}
	ix.texts = map[string][]string{}
	accKeys := make([]string, 0, len(rep.Accounts))
	for _, a := range rep.Accounts {
		accKeys = append(accKeys, a.Key)
	}
	locate := account.Locator(accKeys)
	for _, p := range rep.Posts {
		switch p.Kind {
		case "post", "reply", "comment":
			if len(strings.TrimSpace(p.Text)) > 20 {
				k := locate(p.Platform, p.Handle)     // the account itself: name@server accounts are not mixed
				if k != "" && len(ix.texts[k]) < 80 { // 80 items are plenty to measure a habit
					ix.texts[k] = append(ix.texts[k], p.Text)
				}
			}
		}
	}
	ix.cross = map[[2]string]crossPosts{}
	for _, f := range rep.Findings {
		if f.Category != models.CrossPostCategory || (f.Status != models.StatusFound && f.Status != models.StatusUncertain) {
			continue
		}
		a, b := f.Details["account a"], f.Details["account b"]
		if a == "" || b == "" || a == b {
			continue
		}
		cp := ix.cross[crossKey(a, b)]
		t, _ := strconv.Atoi(f.Details["same text"])
		l, _ := strconv.Atoi(f.Details["same link"])
		cp.text, cp.link = cp.text+t, cp.link+l
		if cp.source == "" {
			cp.source = f.Source
		}
		ix.cross[crossKey(a, b)] = cp
	}
	ix.tokenDF = map[string]int{}
	ix.nameCount = map[string]int{}
	for _, a := range rep.Accounts {
		if k := nameKey(a.Name); k != "" {
			ix.nameCount[k]++
		}
	}
	for _, a := range rep.Accounts {
		seen := map[string]bool{}
		for _, w := range strings.Fields(strings.ToLower(a.Name)) {
			if len([]rune(w)) >= 4 && !seen[w] {
				seen[w] = true
				ix.tokenDF[w]++
			}
		}
	}
	for _, a := range rep.Accounts {
		ix.byKey[a.Key] = a
		inf := accInfo{norm: norm(a.Handle), tokens: map[string]bool{}, keys: map[string]bool{}, claims: map[string]bool{}}
		if len(inf.norm) >= 5 {
			inf.grams = trigrams(inf.norm)
		}
		if h, ok := ix.hash[a.Photo]; ok {
			ix.hashUsed[h]++
			inf.hash, inf.hasH = h, true
		}
		for _, w := range strings.Fields(strings.ToLower(a.Name)) {
			if len([]rune(w)) >= 4 {
				inf.tokens[w] = true
			}
		}
		for _, x := range a.Emails {
			inf.keys["e:"+strings.ToLower(x)] = true
		}
		for _, x := range a.Phones {
			if d := phoneDigits(x); d != "" {
				inf.keys["p:"+d] = true
			}
		}
		for k, v := range a.IDs {
			inf.keys["i:"+k+"="+strings.ToLower(v)] = true
		}
		for _, l := range a.Links {
			if l.Kind == "own-site" || l.Kind == "link-page" || l.Kind == "store" {
				inf.keys["l:"+account.Host(l.URL)] = true
			}
		}
		for _, c := range a.Claimed {
			inf.claims[account.Key(c.Platform, baseOf(c.Handle))] = true // only a prefilter: claims() checks the server
		}
		ix.per = append(ix.per, inf)
		ix.keysOrder = append(ix.keysOrder, a.Key)
	}
	// a default avatar re-encoded a few times differs by a bit or two: count every account within 6 bits, not only exact copies
	exact := make([]uint64, 0, len(ix.hashUsed))
	for h := range ix.hashUsed {
		exact = append(exact, h)
	}
	sort.Slice(exact, func(i, j int) bool { return exact[i] < exact[j] })
	near := make(map[uint64]int, len(exact))
	for _, h := range exact {
		for _, g := range exact {
			if bits.OnesCount64(h^g) <= 6 {
				near[h] += ix.hashUsed[g]
			}
		}
	}
	ix.hashUsed = near
	return ix
}

// styleFor measures an account's writing the first time it is needed.
func (ix *index) styleFor(k string) *Style {
	if ix.styled[k] {
		return ix.style[k]
	}
	ix.styled[k] = true
	if len(ix.texts[k]) >= minItems {
		ix.style[k] = StyleOf(ix.texts[k])
	}
	return ix.style[k]
}

// related is the cheap test: do these two accounts have anything in common worth weighing?
func (ix *index) related(i, j int) bool {
	a, b := ix.per[i], ix.per[j]
	if a.claims[ix.baseKey(j)] || b.claims[ix.baseKey(i)] {
		return true
	}
	if _, ok := ix.cross[crossKey(ix.accKey(i), ix.accKey(j))]; ok {
		return true
	}
	for k := range a.keys {
		if b.keys[k] {
			return true
		}
	}
	if a.norm != "" && a.norm == b.norm {
		return true
	}
	if a.hasH && b.hasH && bits.OnesCount64(a.hash^b.hash) <= 12 {
		return true
	}
	for t := range a.tokens {
		if b.tokens[t] && ix.tokenDF[t] <= 25 { // a common word (a first name, “official”) does not make a pair worth weighing
			return true
		}
	}
	if a.grams != nil && b.grams != nil {
		if strings.Contains(a.norm, b.norm) || strings.Contains(b.norm, a.norm) {
			return true
		}
		inter := 0
		for g := range a.grams {
			if b.grams[g] {
				inter++
			}
		}
		if u := len(a.grams) + len(b.grams) - inter; u > 0 && float64(inter)/float64(u) >= 0.6 {
			return true
		}
	}
	return false
}

// nameKey is a full name in one spelling for counting: lower case, single spaces, two words or more ("" otherwise).
func nameKey(n string) string {
	f := strings.Fields(strings.ToLower(n))
	if len(f) < 2 {
		return ""
	}
	return strings.Join(f, " ")
}

// nameWeight is what two matching full names are worth. A name that many accounts of the same scan carry, or that is common by shape
// (package intel), says little: the same weight is never raised for a rare name, only lowered for a common one.
func (ix *index) nameWeight(a, b models.Account) (float64, string) {
	w, note := 0.3, ""
	n := ix.nameCount[nameKey(a.Name)]
	if m := ix.nameCount[nameKey(b.Name)]; m > n {
		n = m
	}
	switch {
	case n >= 6:
		w, note = 0.1, fmt.Sprintf(": this name is carried by %d accounts in this scan, so it counts for little", n)
	case n >= 3:
		w, note = 0.2, fmt.Sprintf(": this name is carried by %d accounts in this scan", n)
	}
	if common, _ := intel.CommonName(a.Name); common && w > 0.2 {
		w, note = 0.2, ": a very common name"
	}
	return w, note
}

func (ix *index) accKey(i int) string { return ix.keysOrder[i] }

// baseKey is the account key without a name@server server part: the form a claim is indexed by.
func (ix *index) baseKey(i int) string {
	p, h, _ := strings.Cut(ix.keysOrder[i], ":")
	return p + ":" + baseOf(h)
}

func baseOf(h string) string {
	return strings.ToLower(strings.SplitN(strings.TrimPrefix(strings.TrimSpace(h), "@"), "@", 2)[0])
}

// serverOf is the server a handle or claim names (name@server, or the host of the claimed address), or "".
func serverOf(handle, rawURL string) string {
	if _, s, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(handle), "@"), "@"); ok {
		return strings.ToLower(s)
	}
	if rawURL != "" {
		return strings.ToLower(account.Host(rawURL))
	}
	return ""
}

func norm(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.SplitN(h, "@", 2)[0]) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// alnum lower-cases s and keeps only letters and digits.
func alnum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func trigrams(s string) map[string]bool {
	out := map[string]bool{}
	r := []rune(s)
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

func src(a models.Account) string {
	s := strings.Join(a.Sources, ", ")
	if len(a.Evidence) > 0 {
		s += " [" + strings.Join(a.Evidence, ", ") + "]"
	}
	return a.Platform + " @" + a.Handle + ": " + s
}

// pair scores two accounts; ok is false when the pair is not worth listing.
func pair(ix *index, a, b models.Account) (models.Correlation, bool) {
	c, d := evaluate(ix, a, b)
	return c, d == dropNone
}

// dropReason says why a scored pair is not listed.
type dropReason int

const (
	dropNone      dropReason = iota // listed
	dropNoSignals                   // nothing in common
	dropBelow                       // scored under minListed with no cross-reference
	dropHandle                      // only a shared username behind it
)

// evaluate scores a pair and says whether, and why not, it is listed. The score is computed by combine, which the near-miss
// ledger runs again with a hypothetical signal added, so the counterfactual cannot drift from the real rules.
func evaluate(ix *index, a, b models.Account) (models.Correlation, dropReason) {
	c := models.Correlation{A: a.Key, B: b.Key, Caveat: Caveat}
	var source string
	add := func(kind string, w float64, reason string) {
		if source == "" {
			source = src(a) + " | " + src(b)
		}
		c.Signals = append(c.Signals, models.CorrSignal{Kind: kind, Weight: w, Class: models.SignalClass(kind), Source: source, Reason: reason})
	}

	// ---- the owners' own statements
	ab, abConfirmed := claims(a, b)
	ba, baConfirmed := claims(b, a)
	switch {
	case ab != "" && ba != "":
		add("cross-reference", 0.95, "each account points to the other ("+ab+"; "+ba+"): the owner stated both")
	case ab != "" || ba != "":
		w, how := 0.55, "mentioned in the profile text or a link on it"
		if abConfirmed || baConfirmed {
			w, how = 0.8, "listed on a personal site that links back to the profile"
		}
		add("cross-reference", w, strings.TrimSpace(ab+ba)+": "+how)
	}

	// ---- shared public identifiers
	if v := shared(a.Emails, b.Emails); v != "" {
		add("identifier", 0.85, "the same e-mail address, "+v+", is on both")
	}
	if v := sharedPhone(a.Phones, b.Phones); v != "" {
		add("identifier", 0.85, "the same phone number, "+v+", is on both")
	}
	idKinds := make([]string, 0, len(a.IDs))
	for k := range a.IDs {
		idKinds = append(idKinds, k)
	}
	sort.Strings(idKinds) // signals come out in the same order on every run
	for _, k := range idKinds {
		v := a.IDs[k]
		if w, ok := b.IDs[k]; ok && strings.EqualFold(v, w) && v != "" {
			if strings.HasPrefix(k, models.SSHKeyKind) {
				// a key pair lives on its owner's machines and only the owner can add its public half to an account
				add("identifier", 0.95, "the same public SSH key ("+v+") is on both; only the key's owner can add it to an account")
				continue
			}
			add("identifier", 0.9, "the same "+k+" ("+v+") is on both")
		}
	}

	// ---- shared profile image
	if ha, ok1 := ix.hash[a.Photo]; ok1 {
		if hb, ok2 := ix.hash[b.Photo]; ok2 {
			d := bits.OnesCount64(ha ^ hb)
			switch {
			case ix.hashUsed[ha] >= 4 || ix.hashUsed[hb] >= 4:
				// a picture shared by many accounts is a default avatar, not a person's choice
			case d <= 6:
				add("image", 0.5, fmt.Sprintf("the profile pictures are the same (%d of 64 fingerprint bits differ)", d))
			case d <= 12:
				add("image", 0.3, fmt.Sprintf("the profile pictures are very similar: a crop, a resize or a recolour (%d of 64 bits differ)", d))
			}
		}
	}

	// ---- shared username
	na, nb := norm(a.Handle), norm(b.Handle)
	if na != "" && nb != "" {
		switch {
		case na == nb && account.Platform(a.Platform) != account.Platform(b.Platform):
			w := 0.05
			switch {
			case len(na) >= 8:
				w = 0.4
			case len(na) >= 6:
				w = 0.3
			case len(na) >= 4:
				w = 0.15
			}
			add("username", w, fmt.Sprintf("both use the handle “%s”%s", na, map[bool]string{true: "", false: " (short handles are common, so this counts for little)"}[len(na) >= 6]))
		case len(na) >= 5 && len(nb) >= 5 && na != nb && (strings.Contains(na, nb) || strings.Contains(nb, na)):
			add("related-username", 0.15, fmt.Sprintf("“%s” and “%s”: one contains the other", a.Handle, b.Handle))
		case len(na) >= 5 && len(nb) >= 5 && na != nb:
			ta, tb := trigrams(na), trigrams(nb)
			inter := 0
			for g := range ta {
				if tb[g] {
					inter++
				}
			}
			if u := len(ta) + len(tb) - inter; u > 0 && float64(inter)/float64(u) >= 0.6 {
				add("related-username", 0.15, fmt.Sprintf("“%s” and “%s” are mostly the same letters", a.Handle, b.Handle))
			}
		}
	}

	// ---- shared external links
	if l := sharedLink(a, b); l.url != "" {
		switch l.kind {
		case "own-site":
			add("link", 0.5, "both list the personal site "+l.url)
		case "link-page":
			add("link", 0.6, "both list the same link page, "+l.url)
		case "store":
			add("link", 0.2, "both list the same shop or support page, "+l.url)
		}
	}

	// ---- the same posts on both: a habit of the owner, but quotes, headlines and links going round match too
	if cp, ok := ix.cross[crossKey(a.Key, b.Key)]; ok {
		switch {
		case cp.text >= 2:
			add("cross-post", 0.45, fmt.Sprintf("%d posts with the same text were published on both within %s of each other (and %d shared links): supporting evidence, not proof", cp.text, crossWindow, cp.link))
		case cp.text == 1:
			add("cross-post", 0.35, fmt.Sprintf("a post with the same text was published on both within %s (and %d shared links): supporting evidence, not proof", crossWindow, cp.link))
		case cp.link >= 2:
			add("cross-post", 0.25, fmt.Sprintf("%d of the same links were shared on both within %s of each other: weak evidence, links go round", cp.link, crossWindow))
		case cp.link == 1:
			add("cross-post", 0.15, "the same link was shared on both within "+crossWindow+": weak evidence, links go round")
		}
	}

	// ---- names
	// Two names that both merely contain the shared handle ("telegram's Campsite", "Telegram on DeviantArt") match through
	// the handle, which is already counted above: they say nothing about the person.
	viaHandle := na != "" && na == nb && strings.Contains(alnum(a.Name), na) && strings.Contains(alnum(b.Name), na)
	if a.Name != "" && b.Name != "" && !viaHandle {
		switch m := ix.matchNames(a.Name, b.Name); {
		case m == identity.NameStrong:
			w, note := ix.nameWeight(a, b)
			add("name", w, fmt.Sprintf("the names match (“%s”, “%s”)%s", a.Name, b.Name, note))
		case m == identity.NamePartial:
			add("name", 0.15, fmt.Sprintf("the names partly match (“%s”, “%s”)", a.Name, b.Name))
		case len(strings.Fields(a.Name)) >= 2 && len(strings.Fields(b.Name)) >= 2 && !crossRefOf(c.Signals):
			add("against", 0.2, fmt.Sprintf("each states a full name and they share no part (“%s”, “%s”)", a.Name, b.Name))
		}
	}

	// ---- writing style: only ever a small addition to other evidence
	if sa, sb := ix.styleFor(a.Key), ix.styleFor(b.Key); sa != nil && sb != nil {
		if s := Similarity(sa, sb); s >= 0.92 {
			add("writing", 0.25, fmt.Sprintf("their public writing is very alike (style similarity %.2f over %d and %d words): weak evidence, many people write alike", s, sa.nWords, sb.nWords))
		} else if s >= 0.86 {
			add("writing", 0.1, fmt.Sprintf("their public writing is alike (style similarity %.2f): weak evidence", s))
		}
	}

	if len(c.Signals) == 0 {
		return c, dropNoSignals
	}
	c.Score, c.Caps = combine(c.Signals)
	c.Verdict = verdictFor(c.Score, c.Signals)
	if c.Score < minListed && !crossRefOf(c.Signals) {
		return c, dropBelow
	}
	// A shared username with nothing else behind it is not a lead: the same handle belongs to different people on many sites.
	if handleOnly(c.Signals) {
		return c, dropHandle
	}
	sort.SliceStable(c.Signals, func(i, j int) bool {
		if (c.Signals[i].Kind == "against") != (c.Signals[j].Kind == "against") {
			return c.Signals[j].Kind == "against"
		}
		return c.Signals[i].Weight > c.Signals[j].Weight
	})
	return c, dropNone
}

// Ceilings for the groups of signals a copier can also produce. The weights themselves are unchanged; the ceilings only stop several
// copyable likenesses from stacking as if they were independent. They were set against the labelled corpus in
// testdata/calib (docs/ACCOUNTS.md, "Dependence-aware scoring").
const (
	copyCap      = 0.55 // name + picture + handle + link to a public page: all of it can be duplicated in a minute
	behaviourCap = 0.5  // writing, cross-posting: habits that a repost bot or a copier reproduces together
)

// combine turns the signals of a pair into its score. Signals are first grouped by what it takes to produce them: what only the
// owner can set up (owner), what anyone can copy (copyable), what a habit shows (behaviour). Inside a group they combine as
// independent evidence (noisy-OR); the copyable and behaviour groups are then held at a ceiling, because they usually come from
// one fact; the groups combine and contrary evidence lowers the result. Caps says which ceilings applied.
func combine(sigs []models.CorrSignal) (float64, []models.ScoreCap) {
	owner, copyP, behP, against := 1.0, 1.0, 1.0, 1.0
	var copyKinds, behKinds []string
	seenCopy, seenBeh := map[string]bool{}, map[string]bool{}
	for _, s := range sigs {
		class := s.Class
		if class == "" {
			class = models.SignalClass(s.Kind)
		}
		switch {
		case s.Kind == "against":
			against *= 1 - s.Weight
		case class == models.ClassOwner:
			owner *= 1 - s.Weight
		case class == models.ClassCopyable:
			copyP *= 1 - s.Weight
			if !seenCopy[s.Kind] {
				seenCopy[s.Kind] = true
				copyKinds = append(copyKinds, s.Kind)
			}
		default:
			behP *= 1 - s.Weight
			if !seenBeh[s.Kind] {
				seenBeh[s.Kind] = true
				behKinds = append(behKinds, s.Kind)
			}
		}
	}
	var caps []models.ScoreCap
	capGroup := func(group string, p, limit float64, kinds []string) float64 {
		raw := 1 - p
		if raw <= limit+1e-9 {
			return raw
		}
		code := "copy-cap"
		if group == models.ClassBehaviour {
			code = "behaviour-cap"
		}
		sort.Strings(kinds)
		caps = append(caps, models.ScoreCap{Code: code, Group: group, Raw: round2(raw), Capped: limit,
			Args:    []string{strings.Join(kinds, ", "), pct(raw), pct(limit)},
			English: fmt.Sprintf("%s (%s) can all be copied or reproduced together, so together they count for at most %s, not %s", groupWords(group), strings.Join(kinds, ", "), pct(limit), pct(raw))})
		return limit
	}
	cp := capGroup(models.ClassCopyable, copyP, copyCap, copyKinds)
	bp := capGroup(models.ClassBehaviour, behP, behaviourCap, behKinds)
	score := (1 - (owner * (1 - cp) * (1 - bp))) * against
	score = float64(int(score*100+0.5)) / 100
	if score > 0.99 { // certainty is not on offer: public evidence can make a link very likely, never 100%
		score = 0.99
	}
	return score, caps
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
func pct(f float64) string     { return fmt.Sprintf("%d%%", int(f*100+0.5)) }
func groupWords(group string) string {
	if group == models.ClassBehaviour {
		return "habits that a reposting account reproduces"
	}
	return "likenesses anyone can copy"
}

// crossRefOf says whether one of the signals is the owner's own statement that the other account is theirs.
func crossRefOf(sigs []models.CorrSignal) bool {
	for _, s := range sigs {
		if s.Kind == "cross-reference" {
			return true
		}
	}
	return false
}

// verdictFor names a score. Without something the owner stated (a cross-reference, a shared identifier, a shared personal site or link
// page), a likeness (a handle, a picture, a name, a writing style) can raise a lead but never make a pair "likely" or "the same".
func verdictFor(score float64, sigs []models.CorrSignal) string {
	strong := false
	for _, s := range sigs {
		if s.Kind == "cross-reference" || s.Kind == "identifier" || s.Kind == "link" {
			strong = true
		}
	}
	switch {
	case score >= 0.85 && strong:
		return "same"
	case score >= 0.6 && strong:
		return "likely"
	case score >= 0.35:
		return "possible"
	}
	return "weak"
}

// handleOnly says that a pair shares a username and nothing that ties it to one owner: no picture, link, explicit mention or
// identifier. A name or a writing habit does not make up for that.
func handleOnly(sig []models.CorrSignal) bool {
	handle := false
	for _, s := range sig {
		switch s.Kind {
		case "cross-reference", "identifier", "image", "link", "cross-post":
			return false
		case "username", "related-username":
			handle = true
		}
	}
	return handle
}

// claims reports whether x names y among the accounts it says are the owner's, and whether that claim is confirmed.
func claims(x, y models.Account) (string, bool) {
	for _, c := range x.Claimed {
		if account.Platform(c.Platform) == account.Platform(y.Platform) && baseOf(c.Handle) == baseOf(y.Handle) && sameServer(c, y) {
			return fmt.Sprintf("@%s on %s names @%s", x.Handle, x.Platform, y.Handle), c.Confirmed
		}
	}
	return "", false
}

// sameServer is false only when both sides name a server and it is not the same one (fox@one.example is not fox@two.example).
func sameServer(c models.Claimed, y models.Account) bool {
	ys := serverOf(y.Handle, "")
	cs := serverOf(c.Handle, c.URL)
	return ys == "" || cs == "" || ys == cs
}

// phoneDigits keeps the digits of a number (+20 100 123 4567 and +201001234567 are the same number); too short to mean anything = "".
func phoneDigits(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r >= '٠' && r <= '٩' {
			b.WriteRune('0' + (r - '٠'))
		}
	}
	if b.Len() < 6 {
		return ""
	}
	return b.String()
}

func sharedPhone(a, b []string) string {
	set := map[string]bool{}
	for _, x := range a {
		if d := phoneDigits(x); d != "" {
			set[d] = true
		}
	}
	for _, y := range b {
		if d := phoneDigits(y); d != "" && set[d] {
			return y
		}
	}
	return ""
}

func shared(a, b []string) string {
	set := map[string]bool{}
	for _, x := range a {
		set[strings.ToLower(strings.TrimSpace(x))] = true
	}
	for _, y := range b {
		if set[strings.ToLower(strings.TrimSpace(y))] {
			return y
		}
	}
	return ""
}

type linkHit struct{ url, kind string }

func sharedLink(a, b models.Account) linkHit {
	key := func(l models.Link) string {
		return strings.ToLower(account.Host(l.URL)) + strings.TrimRight(strings.ToLower(pathOf(l.URL)), "/")
	}
	set := map[string]models.Link{}
	for _, l := range a.Links {
		if l.Kind == "own-site" || l.Kind == "link-page" || l.Kind == "store" {
			set[key(l)] = l
		}
	}
	best := linkHit{}
	rank := map[string]int{"link-page": 3, "own-site": 2, "store": 1}
	for _, l := range b.Links {
		if m, ok := set[key(l)]; ok && rank[m.Kind] > rank[best.kind] {
			best = linkHit{m.URL, m.Kind}
		}
		// the same own-site host on different pages (layla.example/about and layla.example/blog)
		if l.Kind == "own-site" {
			for _, o := range a.Links {
				// only when one of them is the site's front page: two different pages of a public site (two profiles on
				// stackoverflow.com) are not one personal site
				if o.Kind == "own-site" && account.Host(o.URL) == account.Host(l.URL) && (isRoot(o.URL) || isRoot(l.URL)) && rank["own-site"] > rank[best.kind] {
					best = linkHit{"https://" + account.Host(l.URL), "own-site"}
				}
			}
		}
	}
	return best
}

func isRoot(u string) bool { return strings.Trim(pathOf(u), "/") == "" }

func pathOf(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/"); i >= 0 {
		return u[i:]
	}
	return ""
}

// relations lists who mentions, replies to, forwards or tags whom, from the copied posts, plus the accounts each profile names.
func relations(rep *models.Report) []models.Relation {
	type rk struct{ from, to, kind string }
	agg := map[rk]*models.Relation{}
	bump := func(from, to, kind, time, via string) {
		if from == to || to == "" || strings.HasSuffix(to, ":") {
			return
		}
		k := rk{from, to, kind}
		r := agg[k]
		if r == nil {
			r = &models.Relation{From: from, To: to, Kind: kind}
			agg[k] = r
		}
		r.Count++
		if time > r.Last {
			r.Last, r.Via = time, via
		}
		if r.Via == "" {
			r.Via = via
		}
	}
	accKeys := make([]string, 0, len(rep.Accounts))
	for _, a := range rep.Accounts {
		accKeys = append(accKeys, a.Key)
	}
	locate := account.Locator(accKeys)
	// resolve names an account of the case when it can; otherwise the plain key
	keyOf := func(platform, handle string) string {
		if k := locate(platform, handle); k != "" {
			return k
		}
		return account.Key(platform, handle)
	}
	for _, p := range rep.Posts {
		from := keyOf(p.Platform, p.Handle)
		day := p.Time
		if len(day) > 10 {
			day = day[:10]
		}
		switch p.Kind {
		case "reply":
			if p.ReplyTo != "" {
				bump(from, keyOf(p.Platform, p.ReplyTo), "reply", day, p.URL)
			}
		case "boost":
			if p.Author != "" {
				bump(from, keyOf(p.Platform, p.Author), "forward", day, p.URL)
			}
		}
		for _, m := range p.Mentions {
			bump(from, keyOf(p.Platform, m), "mention", day, p.URL)
		}
	}
	for _, a := range rep.Accounts {
		for _, c := range a.Claimed {
			h := c.Handle
			if !strings.Contains(h, "@") || strings.HasPrefix(h, "@") && strings.Count(h, "@") == 1 {
				if s := serverOf(h, c.URL); s != "" && account.Platform(c.Platform) == "mastodon" {
					h = strings.TrimPrefix(h, "@") + "@" + s
				}
			}
			bump(a.Key, keyOf(c.Platform, h), "link", "", a.URL)
		}
	}
	var out []models.Relation
	for _, r := range agg {
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].From+out[i].To+out[i].Kind < out[j].From+out[j].To+out[j].Kind
	})
	if len(out) > 400 {
		out = out[:400]
	}
	return out
}
