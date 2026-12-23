// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"fmt"
	"math/bits"
	"net/url"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
)

// Input is one record plus where it came from.
type Input struct {
	Rec       models.Record
	Source    string // "module: finding source"
	PhotoHash uint64 // perceptual hash of Rec.Photo, when it was downloaded
	HasHash   bool
}

// Anchors are the identifiers the operator supplied; identities are scored by
// how many of them they match.
type Anchors struct {
	Name, Username, Alias, Email, Phone, Domain, Company, Location string
	Links                                                          []string
}

// FromTarget extracts the anchors of a target.
func FromTarget(t models.Target) Anchors {
	return Anchors{Name: t.FullName, Username: t.Username, Alias: t.Alias, Email: t.Email, Phone: t.Phone,
		Domain: t.Domain, Company: t.Company, Location: t.Location, Links: t.Links}
}

// Result is the outcome of a resolution.
type Result struct {
	Identities []models.Identity
	Ambiguous  bool
	SameName   int    // identities whose name matches the supplied one
	Note       string // human-readable ambiguity explanation
}

type node struct {
	in    Input
	keys  []string
	uniq  map[string]string // unique-ID kind -> value (an identity has at most one of each)
	names []string
}

// platform sites that identify an account, not a person's own website.
var platformHosts = map[string]bool{
	"twitter.com": true, "x.com": true, "github.com": true, "gitlab.com": true, "linkedin.com": true, "facebook.com": true,
	"instagram.com": true, "youtube.com": true, "youtu.be": true, "medium.com": true, "t.me": true, "reddit.com": true,
	"keybase.io": true, "mastodon.social": true, "tiktok.com": true, "pinterest.com": true, "orcid.org": true,
	"wikipedia.org": true, "wikidata.org": true, "google.com": true, "bsky.app": true, "stackoverflow.com": true,
}

var uniqueKinds = map[string]bool{"orcid": true, "wikidata": true, "openalex": true}

func hostOf(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// acctKey turns a profile URL into "acct:platform:handle".
func acctKey(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	for _, p := range extract.Social([]string{raw}) {
		h := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(p.Handle, "in/"), "@"))
		return "acct:" + p.Platform + ":" + h
	}
	return ""
}

func newNode(in Input) *node {
	r := in.Rec
	n := &node{in: in, uniq: map[string]string{}}
	add := func(k string) {
		if k != "" {
			n.keys = append(n.keys, k)
		}
	}
	for _, e := range r.Emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			add("email:" + e)
		}
	}
	for _, p := range r.Phones {
		if d := digits(p); len(d) >= 7 {
			add("phone:" + d)
		}
	}
	idKinds := make([]string, 0, len(r.IDs))
	for k := range r.IDs {
		idKinds = append(idKinds, k)
	}
	sort.Strings(idKinds) // map order must not decide which record becomes the first holder of a key
	for _, k := range idKinds {
		v := r.IDs[k]
		k, v = strings.ToLower(k), strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		if uniqueKinds[k] {
			n.uniq[k] = v
			add("id:" + k + ":" + v)
		} else {
			add("acct:" + k + ":" + v)
		}
	}
	for _, u := range r.Usernames {
		if plat, handle, ok := strings.Cut(u, ":"); ok && handle != "" {
			add("acct:" + strings.ToLower(plat) + ":" + strings.ToLower(strings.TrimPrefix(handle, "@")))
		}
	}
	if r.URL != "" {
		add(acctKey(r.URL))
	}
	for _, w := range r.Websites {
		if k := acctKey(w); k != "" {
			add(k)
			continue
		}
		if h := hostOf(w); h != "" && !platformHosts[h] {
			add(siteKey(w, h))
		}
	}
	if r.Platform == "Website" && r.URL != "" {
		if h := hostOf(r.URL); h != "" && !platformHosts[h] {
			add(siteKey(r.URL, h))
		}
	}
	if r.Name != "" {
		n.names = append(n.names, r.Name)
	}
	return n
}

// ---------------------------------------------------------------- union-find

type uf struct{ p []int }

func newUF(n int) *uf {
	u := &uf{p: make([]int, n)}
	for i := range u.p {
		u.p[i] = i
	}
	return u
}
func (u *uf) find(x int) int {
	for u.p[x] != x {
		u.p[x] = u.p[u.p[x]]
		x = u.p[x]
	}
	return x
}

// Resolve clusters records into identities and ranks them against the anchors.
func Resolve(inputs []Input, a Anchors) Result { return ResolveWith(inputs, a, Options{}) }

// Options tune a resolution.
type Options struct {
	// Never lists pairs of record keys the operator split: they are never put in one person again.
	Never []models.Split
}

// edge is one piece of evidence that joined two records.
type edge struct {
	a, b     int
	reason   string
	kind     string // identifier | picture | name
	strength float64
	code     string   // the reason as a code (MergeCodes)
	args     []string // its values
}

// ResolveWith is Resolve with the operator's undone merges applied.
func ResolveWith(inputs []Input, a Anchors, opt Options) Result {
	n := len(inputs)
	if n == 0 {
		return Result{}
	}
	// the order collectors answered in is network timing: sort so the same records give the same people every time
	inputs = append([]Input(nil), inputs...)
	sort.SliceStable(inputs, func(i, j int) bool {
		if ki, kj := recordKey(inputs[i]), recordKey(inputs[j]); ki != kj {
			return ki < kj
		}
		return inputs[i].Source < inputs[j].Source
	})
	nodes := make([]*node, n)
	for i, in := range inputs {
		nodes[i] = newNode(in)
	}
	u := newUF(n)
	reasons := map[int][]string{} // root -> reasons (re-keyed after all unions)
	var edges []edge
	never := map[[2]string]bool{}
	for _, sp := range opt.Never {
		never[[2]string{sp.A, sp.B}], never[[2]string{sp.B, sp.A}] = true, true
	}
	keyOf := func(i int) string { return recordKey(nodes[i].in) }
	// undone reports whether the operator split a record of x's cluster from a record of y's
	undone := func(x, y int) bool {
		if len(never) == 0 {
			return false
		}
		rx, ry := u.find(x), u.find(y)
		for i := range nodes {
			if u.find(i) != rx {
				continue
			}
			for j := range nodes {
				if u.find(j) == ry && never[[2]string{keyOf(i), keyOf(j)}] {
					return true
				}
			}
		}
		return false
	}

	// clusterUniq returns the unique-ID values present in the cluster of x.
	clusterUniq := func(x int) map[string]string {
		out := map[string]string{}
		r := u.find(x)
		for i := range nodes {
			if u.find(i) == r {
				for k, v := range nodes[i].uniq {
					out[k] = v
				}
			}
		}
		return out
	}
	conflict := func(x, y int) bool {
		ux, uy := clusterUniq(x), clusterUniq(y)
		for k, v := range ux {
			if w, ok := uy[k]; ok && w != v {
				return true
			}
		}
		return false
	}
	var blocked [][2]int // same-platform duplicates that some evidence tried to join
	union := func(x, y int, why, kind string, strength float64, enforcePlatform bool, code string, args []string) {
		rx, ry := u.find(x), u.find(y)
		if rx == ry || conflict(x, y) || undone(x, y) {
			return
		}
		// Two different accounts on the same platform are two accounts (a person has
		// one GitHub, one LinkedIn…). Impersonators copy a name, place, employer and
		// even an e-mail, so only a unique ID (ORCID, Wikidata…) may join them.
		if enforcePlatform && platformConflict(nodes, u, x, y) {
			blocked = append(blocked, [2]int{x, y})
			return
		}
		u.p[rx] = ry
		edges = append(edges, edge{x, y, why, kind, strength, code, args})
	}

	// 1. strong keys
	first := map[string]int{}
	for i, nd := range nodes {
		for _, k := range nd.keys {
			if j, ok := first[k]; ok {
				if thirdParty(k, nodes[j], nd) {
					continue
				}
				pa, pb := nodes[j].in.Rec.Platform, nd.in.Rec.Platform
				union(i, j, pairWhy(pa, pb, "share "+describeKey(k), "agree"), "identifier", keyStrength(k), !strings.HasPrefix(k, "id:"), pairCode(pa, pb, "shared_key"), append([]string{pa, pb}, keyArgs(k)...))
			} else {
				first[k] = i
			}
		}
	}
	// 2. the same profile picture. A picture that many records share (a stock image, a default avatar the filters did not
	// know) says nothing about one person, so a picture counts only while at most four records carry it.
	near := func(i, j int) bool {
		return nodes[i].in.HasHash && nodes[j].in.HasHash && bits.OnesCount64(nodes[i].in.PhotoHash^nodes[j].in.PhotoHash) <= 6
	}
	groupOf := make([]int, n)
	for i := 0; i < n; i++ {
		groupOf[i] = 1
		for j := 0; j < n; j++ {
			if j != i && near(i, j) {
				groupOf[i]++
			}
		}
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			// both pictures must be rare: a stock image on one side is no evidence even if the other side looks unique
			if groupOf[i] <= 4 && groupOf[j] <= 4 && near(i, j) {
				pa, pb := nodes[i].in.Rec.Platform, nodes[j].in.Rec.Platform
				union(i, j, pairWhy(pa, pb, "use the same profile picture", "agree"), "picture", 0.6, true, pairCode(pa, pb, "same_picture"), []string{pa, pb})
			}
		}
	}
	// 3. same name plus several independent matching attributes
	memo := nameMemo{}
	for pass := 0; pass < 2; pass++ {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if u.find(i) == u.find(j) {
					continue
				}
				nm := memo.best(nodes[i].names, nodes[j].names)
				if nm == NameNone {
					continue
				}
				sup, what := supports(nodes[i].in.Rec, nodes[j].in.Rec)
				if (nm == NameStrong && sup >= 2) || (nm == NamePartial && sup >= 3) {
					why := fmt.Sprintf("%s and %s: same name and same %s", nodes[i].in.Rec.Platform, nodes[j].in.Rec.Platform, strings.Join(what, ", "))
					code := "same_name"
					if sameHandleAcrossPlatforms(nodes[i].in.Rec, nodes[j].in.Rec) {
						why += " (the same handle on both is not counted as evidence)"
						code = "same_name_handle"
					}
					union(i, j, why, "name", 0.45, true, code, append([]string{nodes[i].in.Rec.Platform, nodes[j].in.Rec.Platform}, what...))
				}
			}
		}
	}
	edgesOf := map[int][]edge{}
	for _, e := range edges {
		r := u.find(e.a)
		reasons[r] = append(reasons[r], e.reason)
		edgesOf[r] = append(edgesOf[r], e)
	}

	// clusters
	members := map[int][]int{}
	var roots []int // in order of first member, so equal scores never depend on map order
	for i := range nodes {
		r := u.find(i)
		if _, ok := members[r]; !ok {
			roots = append(roots, r)
		}
		members[r] = append(members[r], i)
	}
	type built struct {
		id      models.Identity
		members []int
	}
	var bs []built
	for _, root := range roots {
		m := members[root]
		bs = append(bs, built{build(nodes, m, a, reasons[root], edgesOf[root]), m})
	}
	sort.SliceStable(bs, func(i, j int) bool {
		if bs[i].id.Score != bs[j].id.Score {
			return bs[i].id.Score > bs[j].id.Score
		}
		return len(bs[i].id.Records) > len(bs[j].id.Records)
	})
	if len(bs) > 60 {
		bs = bs[:60]
	}
	ids := make([]models.Identity, len(bs))
	nodeIdx := map[int]int{}
	for i, b := range bs {
		b.id.ID = i + 1
		ids[i] = b.id
		for _, m := range b.members {
			nodeIdx[m] = i
		}
	}

	for i := range ids {
		ids[i].Weak = isWeak(ids[i])
	}
	// An identity that shares a name/e-mail/place with a better-matching one but
	// sits on the same platforms as *different accounts* is a duplicate or a copy
	// (alias, impersonator), not a second person: demote it.
	for _, p := range blocked {
		ia, ok1 := nodeIdx[p[0]]
		ib, ok2 := nodeIdx[p[1]]
		if !ok1 || !ok2 || ia == ib {
			continue
		}
		hi, lo := ia, ib
		if lo < hi {
			hi, lo = lo, hi
		}
		if !ids[lo].Weak {
			ids[lo].Weak = true
			ids[lo].Reasons = append(ids[lo].Reasons, fmt.Sprintf("looks like a duplicate or copy of the better-matching identity #%d (same platform, same details)", ids[hi].ID))
			ids[lo].Notes = append(ids[lo].Notes, models.Reason{Code: "duplicate_of", Args: []string{fmt.Sprint(ids[hi].ID)}})
		}
	}
	adoptSiblingNames(ids, a)
	res := Result{Identities: ids}
	if a.Name != "" {
		for _, id := range ids {
			for _, nm := range id.Names {
				if MatchNames(a.Name, nm.Value) != NameNone {
					res.SameName++
					break
				}
			}
		}
	}
	if len(ids) > 0 && ids[0].Score >= 0.45 {
		ids[0].Primary = true
	}
	// Ambiguity counts only identities with a name or real substance: a lone unnamed
	// account that shares the handle is not a "person who plausibly matches".
	var strong []models.Identity
	for _, id := range ids {
		if !id.Weak {
			strong = append(strong, id)
		}
	}
	if len(strong) >= 2 && strong[1].Score >= 0.3 && strong[1].Score >= 0.65*strong[0].Score {
		res.Ambiguous = true
		res.Note = fmt.Sprintf("%d different people plausibly match. They are kept apart; add a location, employer, e-mail or username to narrow it down.", countPlausible(strong))
		for i := range ids {
			ids[i].Primary = false
		}
	}
	return res
}

func countPlausible(ids []models.Identity) int {
	c := 0
	for _, id := range ids {
		if id.Score >= 0.3 && id.Score >= 0.65*ids[0].Score {
			c++
		}
	}
	return c
}

// MergeCodes lists the codes of Merge.Code and Identity.Notes, with the values each carries, for the interface to word:
//
//	shared_key, shared_key_same       platform A, platform B, kind (email | phone | site | acct | id), value[, value]
//	                                  (acct: platform, handle; id: kind of identifier, value); _same: two readings of one account
//	same_picture, same_picture_same   platform A, platform B
//	same_name, same_name_handle       platform A, platform B, what else agrees (location | employer | school | e-mail domain | bio text)…
//	duplicate_of                      the id of the better-matching identity
//	name_borrowed                     the platforms the name was borrowed from
var MergeCodes = []string{"shared_key", "shared_key_same", "same_picture", "same_picture_same", "same_name", "same_name_handle", "duplicate_of", "name_borrowed"}

// pairCode is the merge code for two platforms: base, or base_same for two readings of one platform.
func pairCode(a, b, base string) string {
	if strings.EqualFold(a, b) {
		return base + "_same"
	}
	return base
}

// keyArgs are the values of a strong key for a merge code: its kind and value(s).
func keyArgs(k string) []string {
	return strings.SplitN(k, ":", 3)
}

func describeKey(k string) string {
	if strings.HasPrefix(k, "acct:"+models.SSHKeyKind) {
		return "the same public SSH key (only its owner can add it)"
	}
	parts := strings.SplitN(k, ":", 3)
	switch parts[0] {
	case "email":
		return "the e-mail " + parts[1]
	case "phone":
		return "the phone number " + parts[1]
	case "id":
		return "the " + parts[1] + " ID " + parts[2]
	case "acct":
		return "the " + parts[1] + " account " + parts[2]
	case "site":
		return "the website " + parts[1]
	}
	return k
}

// nameMemo remembers MatchNames results for one resolution (a pure function): the same few hundred names meet in every pair.
type nameMemo map[[2]string]NameMatch

func (m nameMemo) match(x, y string) NameMatch {
	k := [2]string{x, y}
	if v, ok := m[k]; ok {
		return v
	}
	v := MatchNames(x, y)
	m[k] = v
	return v
}

func (m nameMemo) best(a, b []string) NameMatch {
	best := NameNone
	for _, x := range a {
		for _, y := range b {
			if v := m.match(x, y); v > best {
				best = v
			}
		}
	}
	return best
}

func bestNameMatch(a, b []string) NameMatch {
	best := NameNone
	for _, x := range a {
		for _, y := range b {
			if m := MatchNames(x, y); m > best {
				best = m
			}
		}
	}
	return best
}

// supports counts independent attributes two records agree on.
func supports(a, b models.Record) (int, []string) {
	var what []string
	if overlap(a.Location, b.Location) {
		what = append(what, "location")
	}
	if anyOverlap(a.Employers, b.Employers) {
		what = append(what, "employer")
	}
	if anyOverlap(a.Education, b.Education) {
		what = append(what, "school")
	}
	if domainOverlap(a, b) {
		what = append(what, "e-mail domain")
	}
	if bioSimilar(a.Bio, b.Bio) {
		what = append(what, "bio text")
	}
	// The same handle on two platforms is NOT counted: a handle is free to take, so it can never join two
	// records, alone or as support for a name (impersonators and namesakes use the same handle). It is only
	// shown as a note on a merge that other evidence already justifies.
	return len(what), what
}

func anyOverlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if overlap(x, y) {
				return true
			}
		}
	}
	return false
}

func domainOverlap(a, b models.Record) bool {
	dom := func(r models.Record) map[string]bool {
		m := map[string]bool{}
		for _, e := range r.Emails {
			if _, d, ok := strings.Cut(strings.ToLower(e), "@"); ok && !intel.IsFreeMail(d) {
				m[d] = true
			}
		}
		return m
	}
	da, db := dom(a), dom(b)
	for d := range da {
		if db[d] {
			return true
		}
	}
	return false
}

// sameHandleAcrossPlatforms: both records name an account with the same handle
// (≥4 characters) on different platforms, e.g. github:satyanadella and
// twitter:satyanadella.
func sameHandleAcrossPlatforms(a, b models.Record) bool {
	type acct struct{ plat, handle string }
	collect := func(r models.Record) []acct {
		var out []acct
		for _, u := range r.Usernames {
			if p, h, ok := strings.Cut(u, ":"); ok && len(h) >= 4 {
				out = append(out, acct{strings.ToLower(p), strings.ToLower(strings.TrimPrefix(h, "@"))})
			}
		}
		if k := acctKey(r.URL); k != "" {
			parts := strings.SplitN(k, ":", 3)
			if len(parts) == 3 && len(parts[2]) >= 4 {
				out = append(out, acct{parts[1], parts[2]})
			}
		}
		return out
	}
	for _, x := range collect(a) {
		for _, y := range collect(b) {
			if x.handle == y.handle && x.plat != y.plat {
				return true
			}
		}
	}
	return false
}

// platformConflict reports whether merging the clusters of x and y would put
// two distinct accounts of the same platform into one identity.
func platformConflict(nodes []*node, u *uf, x, y int) bool {
	type acct struct{ plat, key string }
	collect := func(root int) map[string]map[string]bool {
		out := map[string]map[string]bool{}
		for i := range nodes {
			if u.find(i) != root {
				continue
			}
			r := nodes[i].in.Rec
			plat := strings.ToLower(r.Platform)
			if plat == "" || plat == "website" || plat == "cv" || plat == "whois" || plat == "pasted profile" {
				continue // documents and sites can legitimately repeat
			}
			if out[plat] == nil {
				out[plat] = map[string]bool{}
			}
			// the handle the record gives for its own platform names the account; its URL may be a repository or a post
			own := false
			for _, un := range r.Usernames {
				if p, h, ok := strings.Cut(un, ":"); ok && h != "" && strings.EqualFold(p, plat) {
					out[plat]["acct:"+plat+":"+strings.ToLower(strings.TrimPrefix(h, "@"))] = true
					own = true
				}
			}
			if own {
				continue
			}
			if k := acctKey(r.URL); k != "" {
				out[plat][k] = true
			} else if r.URL != "" {
				out[plat][strings.ToLower(strings.TrimSuffix(r.URL, "/"))] = true
			}
		}
		return out
	}
	a, b := collect(u.find(x)), collect(u.find(y))
	for plat, ka := range a {
		kb, ok := b[plat]
		if !ok {
			continue
		}
		if !subsetOf(ka, kb) && !subsetOf(kb, ka) { // one side knowing more readings of the same account is no conflict
			return true
		}
	}
	return false
}

func subsetOf(a, b map[string]bool) bool {
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// thirdParty reports whether a shared account or site key is something neither record owns: both state full names that
// contradict, and the key is not the account of either record (an employer's account or site that two colleagues both list).
func thirdParty(k string, a, b *node) bool {
	if !strings.HasPrefix(k, "site:") && !strings.HasPrefix(k, "acct:") {
		return false
	}
	ra, rb := a.in.Rec, b.in.Rec
	if strings.EqualFold(ra.Platform, "Website") || strings.EqualFold(rb.Platform, "Website") {
		return false
	}
	if strings.HasPrefix(k, "acct:") {
		parts := strings.SplitN(k, ":", 3)
		if len(parts) == 3 {
			for _, r := range []models.Record{ra, rb} {
				if _, ok := r.IDs[parts[1]]; ok {
					return false // a key kind (SSH, OpenPGP...) held by both, not a linked account
				}
			}
		}
	}
	for _, r := range []models.Record{ra, rb} {
		if acctKey(r.URL) == k {
			return false
		}
		for _, un := range r.Usernames {
			if p, h, ok := strings.Cut(un, ":"); ok && "acct:"+strings.ToLower(p)+":"+strings.ToLower(strings.TrimPrefix(h, "@")) == k {
				if strings.EqualFold(p, r.Platform) {
					return false
				}
			}
		}
	}
	full := func(n *node) string {
		for _, x := range n.names {
			if len(strings.Fields(x)) >= 2 {
				return x
			}
		}
		return ""
	}
	na, nb := full(a), full(b)
	return na != "" && nb != "" && MatchNames(na, nb) == NameNone
}

// isWeak: a single unnamed account that matched only through its handle.
func isWeak(id models.Identity) bool {
	if len(id.Names) > 0 || len(id.Records) != 1 {
		return false
	}
	for _, m := range id.Matched {
		if m != "username" && m != "alias" {
			return false
		}
	}
	return true
}

// bioSimilar reports whether two profile descriptions are the same text, or
// nearly (people paste one bio everywhere): at least eight words and 85%
// word overlap.
func bioSimilar(a, b string) bool {
	wa, wb := words(a), words(b)
	if len(wa) < 8 || len(wb) < 8 {
		return false
	}
	set := map[string]bool{}
	for _, w := range wa {
		set[w] = true
	}
	union := len(set)
	inter := 0
	seen := map[string]bool{}
	for _, w := range wb {
		if seen[w] {
			continue
		}
		seen[w] = true
		if set[w] {
			inter++
		} else {
			union++
		}
	}
	return float64(inter)/float64(union) >= 0.85
}

// pathHosts host many people's pages under one name (linktr.ee/alice, about.me/bob): sharing the host says nothing, only the
// first path segment identifies the page.
var pathHosts = map[string]bool{
	"linktr.ee": true, "about.me": true, "bio.link": true, "beacons.ai": true, "lnk.bio": true, "solo.to": true, "taplink.cc": true,
	"campsite.bio": true, "linkin.bio": true, "allmylinks.com": true, "linkpop.com": true, "ko-fi.com": true, "patreon.com": true,
	"buymeacoffee.com": true, "gumroad.com": true, "carrd.co": true, "linktree.com": true, "medium.com": true, "substack.com": true,
	"notion.site": true, "sites.google.com": true, "docs.google.com": true, "drive.google.com": true, "wa.me": true, "t.me": true,
	"web.archive.org": true, "archive.org": true, "dropbox.com": true, "bitbucket.org": true, "sourceforge.net": true, "npmjs.com": true,
	"pypi.org": true, "hub.docker.com": true, "behance.net": true, "dribbble.com": true, "vimeo.com": true, "soundcloud.com": true,
}

// siteKey is the strong key of a personal site: its host, or host and first path segment on a shared host.
func siteKey(raw, host string) string {
	if pathHosts[host] {
		if u, err := url.Parse(raw); err == nil {
			seg := strings.ToLower(strings.TrimPrefix(strings.SplitN(strings.Trim(u.Path, "/"), "/", 2)[0], "@"))
			if seg == "" {
				return "" // the bare host of a shared service identifies nobody
			}
			return "site:" + host + "/" + seg
		}
		return ""
	}
	return "site:" + host
}

// keyStrength is how much one shared strong key is worth by itself.
func keyStrength(k string) float64 {
	switch {
	case strings.HasPrefix(k, "id:"), strings.HasPrefix(k, "email:"), strings.HasPrefix(k, "phone:"):
		return 0.9
	case strings.HasPrefix(k, "acct:"+models.SSHKeyKind):
		return 0.95 // only the key's owner can add a public key to an account
	case strings.HasPrefix(k, "acct:"):
		return 0.8
	case strings.HasPrefix(k, "site:"):
		return 0.5
	}
	return 0.4
}

// recordKey is the stable id of a record: its address, or platform and source when it has none.
func recordKey(in Input) string {
	if u := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Rec.URL), "/")); u != "" {
		return u
	}
	return strings.ToLower(in.Rec.Platform) + "|" + strings.ToLower(in.Source)
}

// pairWhy words a merge reason. Two readings of one platform (a profile and the commits or README of the same account) are
// said as such, not as "GitHub and GitHub share…".
func pairWhy(a, b, what, same string) string {
	if strings.EqualFold(a, b) {
		return "Several readings of the same " + a + " account " + same + ": " + what
	}
	return a + " and " + b + " " + what
}

// adoptSiblingNames gives an unnamed identity the self-reported name of another identity that carries the same typed handle.
// The two are NOT merged (a shared handle alone never merges accounts, see union): the name is added as a fact whose Note says it
// was borrowed, from which site, and that the accounts stay separate, so the best match is not shown as "Unnamed profile" while a
// name its own handle points to sits one row below. Only a name the owner chose (a profile field or a page/payment title) is borrowed,
// never a commit author line and never a handle.
func adoptSiblingNames(ids []models.Identity, a Anchors) {
	typed := map[string]bool{}
	for _, h := range []string{a.Username, a.Alias} {
		if h = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@")); h != "" {
			typed[h] = true
		}
	}
	if len(typed) == 0 {
		return
	}
	has := func(id *models.Identity) bool {
		for _, u := range id.Usernames {
			h := strings.ToLower(u.Value)
			if _, rest, ok := strings.Cut(h, ":"); ok {
				h = rest
			}
			if typed[h] {
				return true
			}
		}
		return false
	}
	for i := range ids {
		me := &ids[i]
		if me.Weak || !has(me) {
			continue
		}
		named := false
		for _, n := range me.Names {
			if !handleLike(n.Value, me) {
				named = true
			}
		}
		if named {
			continue
		}
		var best *models.Fact
		for j := range ids {
			if j == i || ids[j].Weak || !has(&ids[j]) {
				continue
			}
			for _, n := range ids[j].Names {
				if handleLike(n.Value, &ids[j]) || !n.Self || (n.Kind != "profile" && n.Kind != "title") {
					continue
				}
				n := n
				if best == nil || len(strings.Fields(n.Value)) > len(strings.Fields(best.Value)) {
					best = &n // the fullest name wins; ties keep the better-matching identity
				}
			}
		}
		if best != nil {
			f := *best
			f.Note = "borrowed from " + strings.Join(f.Sources, ", ") + " (same handle, accounts not merged)"
			f.Confirmed = false
			f.Trust = min(f.Trust, 0.4)
			me.Names = append([]models.Fact{f}, me.Names...)
			me.Label = label(me)
			me.Reasons = append(me.Reasons, "name taken from the "+strings.Join(f.Sources, ", ")+" account that has the same handle; the two accounts were not merged")
			me.Notes = append(me.Notes, models.Reason{Code: "name_borrowed", Args: []string{strings.Join(f.Sources, ", ")}})
		}
	}
}
