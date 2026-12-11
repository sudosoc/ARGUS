// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"fmt"
	"math/bits"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/models"
)

// Compare weighs the evidence that two resolved people are one individual. It exists because the resolver is
// deliberately cautious: it never merges two accounts on the same platform, so a person's second account, or an
// alias with a different name, stays a separate candidate. Compare shows how much they have in common (a similar
// picture, a shared first name, one handle inside the other, a shared e-mail or site) and what speaks against.
//
// The score combines independent signals (each one a probability that it alone would be this convincing) and is
// lowered by contrary evidence. It is a lead to check, never a verdict: a copied picture and name is also what an
// impersonator looks like, and the advice says how to tell.
func Compare(a, b models.Identity, photos []models.Photo) models.Comparison {
	c := models.Comparison{A: a.ID, B: b.ID, ALabel: a.Label, BLabel: b.Label}
	forP, againstP := 1.0, 1.0
	add := func(name, effect string, w float64, detail string) {
		c.Signals = append(c.Signals, models.Signal{Name: name, Effect: effect, Weight: w, Detail: detail})
		switch effect {
		case "for":
			forP *= 1 - w
		case "against":
			againstP *= 1 - w
		}
	}

	// ---- pictures
	if pp, ok := closestPhotos(a, b, photos); ok {
		c.Photos = []models.PhotoPair{pp}
		switch pp.Kind {
		case "identical":
			add("Same picture", "for", 0.7, fmt.Sprintf("the same picture is used by both (%d of 64 fingerprint bits differ)", pp.Distance))
		case "near":
			add("Very similar picture", "for", 0.5, fmt.Sprintf("the pictures are almost the same: a crop, a resize or a recolour (%d of 64 bits differ)", pp.Distance))
		default:
			add("Similar picture", "for", 0.25, fmt.Sprintf("the pictures look alike (%d of 64 bits differ): the same scene or person, or only a similar style", pp.Distance))
		}
	}

	ab, ba := declares(a, b), declares(b, a) // a link on one profile to the other account: the owner's own statement
	// ---- names
	best, shared := nameRelation(a, b)
	switch best {
	case NameStrong:
		add("Same name", "for", 0.45, "the names match (order, accents, initials and spelling ignored)")
	case NamePartial:
		add("Similar name", "for", 0.3, "the names partly match")
	default:
		if shared != "" {
			add("Shared name part", "for", 0.15, "both contain “"+shared+"”: common in a family, a team or a nickname, so a weak sign")
		} else if hasFullName(a) && hasFullName(b) && ab == "" && ba == "" { // a declared link outweighs a different name (aliases, stage names)
			add("Different full names", "against", 0.35, "each states a full name and they share no part")
		}
	}

	// ---- handles
	ha, hb := handles(a), handles(b)
	if h := commonHandle(ha, hb); h != "" {
		add("Same handle", "for", 0.25, "both use the handle “"+h+"”: every account under one handle shares it, so it only supports other evidence")
	} else if r := relatedHandles(ha, hb); r != "" {
		add("Related handles", "for", 0.25, r)
	} else if r := handleInName(ha, hb, a, b); r != "" {
		add("Handle in the other's name", "for", 0.3, r)
	}

	// ---- one profile names the other (a link on the profile, a link-in-bio page, rel="me")
	switch {
	case ab != "" && ba != "":
		add("Linked both ways", "for", 0.95, "each profile links to the other ("+ab+"; "+ba+"): the owner declared both accounts")
	case ab != "" || ba != "":
		add("Linked from the other profile", "for", 0.8, strings.TrimSpace(ab+ba)+": the owner of one profile put the other account on it")
	}

	// ---- values both state
	if v := sharedFact(a.Emails, b.Emails); v != "" {
		add("Same e-mail address", "for", 0.9, v+" appears on both")
	}
	if v := sharedFact(a.Phones, b.Phones); v != "" {
		add("Same phone number", "for", 0.9, v+" appears on both")
	}
	if v := sharedSite(a, b); v != "" {
		add("Same personal site", "for", 0.5, "both link to "+v)
	}
	if v := sharedFact(a.Employers, b.Employers); v != "" {
		add("Same employer", "for", 0.2, v)
	}
	if v := sharedFact(a.Education, b.Education); v != "" {
		add("Same school", "for", 0.18, v)
	}
	if v := sharedFact(a.Locations, b.Locations); v != "" {
		add("Same place", "for", 0.12, v)
	}
	if bioSimilar(a.Bio, b.Bio) {
		add("Same bio text", "for", 0.35, "the descriptions are the same text or nearly")
	}
	if v := sharedFact(a.Headlines, b.Headlines); v != "" {
		add("Same headline", "for", 0.15, v)
	}
	idKinds := make([]string, 0, len(a.IDs))
	for k := range a.IDs {
		idKinds = append(idKinds, k)
	}
	sort.Strings(idKinds) // signal order must not depend on map order
	for _, k := range idKinds {
		v := a.IDs[k]
		if w, ok := b.IDs[k]; ok {
			if strings.EqualFold(v, w) {
				add("Same "+k+" identifier", "for", 0.95, k+" "+v)
			} else {
				add("Different "+k+" identifiers", "against", 0.9, k+": "+v+" vs "+w)
			}
		}
	}

	// ---- two accounts on one platform
	if p := samePlatform(a, b); p != "" {
		c.Signals = append(c.Signals, models.Signal{Name: "Both have a " + p + " account", Effect: "note",
			Detail: "a person usually has one, so this is a second account of the same person, a different person, or a copy; the resolver keeps them apart for that reason"})
	}

	c.Score = float64(int((1-forP)*againstP*100+0.5)) / 100
	c.Verdict = verdictOf(c.Score, hasStrong(c.Signals))
	c.Missing = missingEvidence(c, a, b)
	if capped(c.Score, c.Signals) {
		c.Signals = append(c.Signals, models.Signal{Name: "Only weak evidence", Effect: "note",
			Detail: "a handle, a name, a place or an employer can all be shared by different people: without a link between the profiles, a shared identifier, the same personal site or the same picture this stays a possibility, never “likely”"})
	}
	sort.SliceStable(c.Signals, func(i, j int) bool {
		rank := map[string]int{"for": 0, "against": 1, "note": 2}
		if rank[c.Signals[i].Effect] != rank[c.Signals[j].Effect] {
			return rank[c.Signals[i].Effect] < rank[c.Signals[j].Effect]
		}
		return c.Signals[i].Weight > c.Signals[j].Weight
	})
	c.Advice = advice(c, a, b)
	return c
}

// Link records, on each of the first identities, the others that may be the same individual. Nothing is merged.
func Link(ids []models.Identity, photos []models.Photo) {
	n := len(ids)
	if n > 14 {
		n = 14
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if ids[i].Weak && ids[j].Weak {
				continue
			}
			c := Compare(ids[i], ids[j], photos)
			if c.Score < 0.3 {
				continue
			}
			why := []string{}
			for _, s := range c.Signals {
				if s.Effect == "for" && s.Weight >= 0.15 {
					why = append(why, strings.ToLower(s.Name[:1])+s.Name[1:])
				}
			}
			ids[i].Related = append(ids[i].Related, models.Related{ID: ids[j].ID, Label: ids[j].Label, Verdict: c.Verdict, Score: c.Score, Why: why, Missing: c.Missing})
			ids[j].Related = append(ids[j].Related, models.Related{ID: ids[i].ID, Label: ids[i].Label, Verdict: c.Verdict, Score: c.Score, Why: why, Missing: c.Missing})
		}
	}
	for i := range ids {
		sort.SliceStable(ids[i].Related, func(x, y int) bool { return ids[i].Related[x].Score > ids[i].Related[y].Score })
		if len(ids[i].Related) > 3 {
			ids[i].Related = ids[i].Related[:3]
		}
	}
}

// ------------------------------------------------------------------ pieces

func closestPhotos(a, b models.Identity, photos []models.Photo) (models.PhotoPair, bool) {
	hash := map[string]uint64{}
	group := map[string]int{}
	for _, p := range photos {
		if len(p.DHash) == 16 && p.Brand == "" {
			if v, err := strconv.ParseUint(p.DHash, 16, 64); err == nil {
				hash[p.URL] = v
			}
		}
		if p.Group > 0 {
			group[p.URL] = p.Group
		}
	}
	best := models.PhotoPair{Distance: 65}
	for _, x := range a.Photos {
		for _, y := range b.Photos {
			if x == y || (group[x] > 0 && group[x] == group[y]) {
				return models.PhotoPair{A: x, B: y, Distance: 0, Kind: "identical"}, true
			}
			hx, ok1 := hash[x]
			hy, ok2 := hash[y]
			if !ok1 || !ok2 {
				continue
			}
			if d := bits.OnesCount64(hx ^ hy); d < best.Distance {
				best = models.PhotoPair{A: x, B: y, Distance: d}
			}
		}
	}
	switch {
	case best.Distance <= 6:
		best.Kind = "identical"
	case best.Distance <= 12:
		best.Kind = "near"
	case best.Distance <= 18:
		best.Kind = "similar"
	default:
		return models.PhotoPair{}, false
	}
	return best, true
}

func nameRelation(a, b models.Identity) (NameMatch, string) {
	best := NameNone
	for _, x := range a.Names {
		for _, y := range b.Names {
			if m := MatchNames(x.Value, y.Value); m > best {
				best = m
			}
		}
	}
	if best != NameNone {
		return best, ""
	}
	common := map[string]bool{"mohamed": true, "muhammad": true, "mohammed": true, "ahmed": true, "john": true, "david": true, "michael": true, "ali": true, "user": true, "admin": true}
	set := map[string]bool{}
	for _, x := range a.Names {
		for _, w := range nameTokens(x.Value) {
			if len(w) >= 4 && !common[w] {
				set[w] = true
			}
		}
	}
	for _, y := range b.Names {
		for _, w := range nameTokens(y.Value) {
			if set[w] {
				return NameNone, w
			}
		}
	}
	return NameNone, ""
}

func hasFullName(id models.Identity) bool {
	for _, n := range id.Names {
		if len(nameTokens(n.Value)) >= 2 {
			return true
		}
	}
	return false
}

// handles returns the lower-cased handles of an identity without the platform prefix.
func handles(id models.Identity) []string {
	var out []string
	for _, u := range id.Usernames {
		h := u.Value
		if _, rest, ok := strings.Cut(h, ":"); ok {
			h = rest
		}
		h = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
		if h != "" {
			out = append(out, h)
		}
	}
	return out
}

func commonHandle(a, b []string) string {
	set := map[string]bool{}
	for _, h := range a {
		set[h] = true
	}
	for _, h := range b {
		if set[h] && len(h) >= 4 {
			return h
		}
	}
	return ""
}

func trigrams(s string) map[string]bool {
	out := map[string]bool{}
	r := []rune(s)
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

// relatedHandles reports two handles that are not equal but clearly built from each other (one inside the other, or
// mostly the same letters).
func relatedHandles(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			if x == y || len(x) < 5 || len(y) < 5 {
				continue
			}
			if strings.Contains(x, y) || strings.Contains(y, x) {
				return "“" + x + "” and “" + y + "”: one contains the other"
			}
			tx, ty := trigrams(x), trigrams(y)
			inter := 0
			for g := range tx {
				if ty[g] {
					inter++
				}
			}
			if u := len(tx) + len(ty) - inter; u > 0 && float64(inter)/float64(u) >= 0.6 {
				return "“" + x + "” and “" + y + "” are mostly the same letters"
			}
		}
	}
	return ""
}

// handleInName reports a handle of one person that appears in a name the other uses (“Seif Alsayed sudosoc”).
func handleInName(ha, hb []string, a, b models.Identity) string {
	check := func(hs []string, other models.Identity, who string) string {
		for _, h := range hs {
			if len(h) < 5 {
				continue
			}
			for _, n := range other.Names {
				for _, w := range nameTokens(n.Value) {
					if w == h {
						return who + "’s handle “" + h + "” is part of a name the other uses"
					}
				}
			}
		}
		return ""
	}
	if s := check(ha, b, "first person"); s != "" {
		return s
	}
	return check(hb, a, "second person")
}

func sharedFact(a, b interface{}) string {
	list := func(v interface{}) []string {
		switch t := v.(type) {
		case []models.Fact:
			var o []string
			for _, f := range t {
				o = append(o, f.Value)
			}
			return o
		}
		return nil
	}
	la, lb := list(a), list(b)
	for _, x := range la {
		for _, y := range lb {
			if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(y)) || overlap(x, y) {
				return x
			}
		}
	}
	return ""
}

func sharedSite(a, b models.Identity) string {
	host := func(u string) string {
		if !strings.Contains(u, "://") {
			u = "https://" + u
		}
		p, err := url.Parse(u)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
	}
	set := map[string]bool{}
	for _, w := range a.Websites {
		if h := host(w.Value); h != "" && !platformHosts[h] {
			set[h] = true
		}
	}
	for _, w := range b.Websites {
		if h := host(w.Value); h != "" && set[h] {
			return h
		}
	}
	return ""
}

func samePlatform(a, b models.Identity) string {
	set := map[string]bool{}
	for _, r := range a.Records {
		set[strings.ToLower(r.Platform)] = true
	}
	for _, r := range b.Records {
		p := strings.ToLower(r.Platform)
		switch p {
		case "github", "gitlab", "linkedin", "twitter", "x", "mastodon", "bluesky", "stack overflow", "reddit", "keybase":
			if set[p] {
				return r.Platform
			}
		}
	}
	return ""
}

func advice(c models.Comparison, a, b models.Identity) []string {
	var out []string
	hasPhoto := len(c.Photos) > 0
	if hasPhoto {
		out = append(out, "Put the two pictures side by side and look at them yourself: a similar picture on two accounts is the same person’s second account, or a copy made by someone else.")
	}
	if samePlatform(a, b) != "" {
		out = append(out, "Open both accounts on the shared platform: compare when each was created, what each posts and who follows each. A copy is usually newer, quieter and has no history.")
	}
	if c.Verdict == "possible" || c.Verdict == "likely" {
		out = append(out, "Look for something only the person would do: a link from one account to the other, the same bio sentence, the same photo in different years.")
		out = append(out, "If you are the person, or you know them, the quickest way to settle it is to add the other account’s username to the inputs and run again.")
	}
	if len(c.Signals) == 0 {
		out = append(out, "Nothing in common was found. Add an e-mail, a username or a place for either person and run again.")
	}
	return out
}

// declares reports a link on one of x's profiles (its websites) that points at an account of y.
func declares(x, y models.Identity) string {
	pages := map[string]string{}
	for _, r := range y.Records {
		if n := normURL(r.URL); n != "" {
			pages[n] = r.Platform
		}
	}
	for _, w := range x.Websites {
		n := normURL(w.Value)
		if n == "" {
			continue
		}
		if plat, ok := pages[n]; ok {
			return "a link to the " + plat + " account"
		}
		for _, u := range y.Usernames {
			plat, h, ok := strings.Cut(strings.ToLower(u.Value), ":")
			if !ok || h == "" {
				continue
			}
			if strings.Contains(n, plat) && (strings.HasSuffix(n, "/"+h) || strings.HasSuffix(n, "/@"+h)) {
				return "a link to " + plat + "/" + h
			}
		}
	}
	return ""
}

func normURL(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Hostname() == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.") + strings.TrimRight(strings.ToLower(p.EscapedPath()), "/")
}

// CompareWithAccounts is Compare plus the account-level correlations the report holds between accounts of the two people: when
// their accounts point at each other, or share a site or an identifier, that raises the likelihood, and the correlations are listed.
func CompareWithAccounts(a, b models.Identity, photos []models.Photo, corrs []models.Correlation, keyOf func(models.Fact) string) models.Comparison {
	c := Compare(a, b, photos)
	setA, setB := map[string]bool{}, map[string]bool{}
	for _, f := range a.Usernames {
		setA[keyOf(f)] = true
	}
	for _, f := range b.Usernames {
		setB[keyOf(f)] = true
	}
	var best *models.Correlation
	for i := range corrs {
		x := corrs[i]
		if (setA[x.A] && setB[x.B]) || (setA[x.B] && setB[x.A]) {
			c.Accounts = append(c.Accounts, x)
			if best == nil || x.Score > best.Score {
				best = &corrs[i]
			}
		}
	}
	if best != nil {
		w := best.Score
		if w > 0.9 {
			w = 0.9
		}
		reason := best.A + " ~ " + best.B + " (" + best.Verdict + ")"
		if len(best.Signals) > 0 {
			reason += ": " + best.Signals[0].Reason
		}
		// Only a pair the correlation stage itself found likely or the same rests on something the owner stated; a pair that is only
		// alike (a handle, a picture, a name, the same posts) adds its weight but is not a strong signal.
		name := "Their accounts are linked"
		if best.Verdict != "same" && best.Verdict != "likely" {
			name = "Their accounts look alike"
		}
		c.Signals = append([]models.Signal{{Name: name, Effect: "for", Weight: w, Detail: reason}}, c.Signals...)
		c.Score = float64(int((1-(1-c.Score)*(1-w))*100+0.5)) / 100
		c.Verdict = verdictOf(c.Score, hasStrong(c.Signals))
	}
	return c
}

// strongSignals are the evidence that is not free to produce: an owner's own link, a shared identifier, the same personal site or
// the same picture. Names, handles, places and employers are shared by different people all the time.
func isStrongSignal(s models.Signal) bool {
	if s.Effect != "for" {
		return false
	}
	switch s.Name {
	case "Linked both ways", "Linked from the other profile", "Same e-mail address", "Same phone number", "Same personal site", "Same picture", "Their accounts are linked":
		return true
	}
	return strings.HasPrefix(s.Name, "Same ") && strings.HasSuffix(s.Name, " identifier")
}

func hasStrong(sigs []models.Signal) bool {
	for _, s := range sigs {
		if isStrongSignal(s) {
			return true
		}
	}
	return false
}

// verdictOf turns a score into a verdict. "same" and "likely" need at least one strong signal; without it the best verdict is "possible".
func verdictOf(score float64, strong bool) string {
	switch {
	case score >= 0.55 && strong:
		if score >= 0.8 {
			return "same"
		}
		return "likely"
	case score >= 0.3:
		return "possible"
	}
	return "unlikely"
}

func capped(score float64, sigs []models.Signal) bool { return score >= 0.55 && !hasStrong(sigs) }

// missingEvidence lists the strong evidence that is absent between two people, so the reader knows what would settle it.
func missingEvidence(c models.Comparison, a, b models.Identity) []string {
	have := map[string]bool{}
	for _, s := range c.Signals {
		if s.Effect == "for" {
			have[s.Name] = true
		}
	}
	var out []string
	if !have["Linked both ways"] && !have["Linked from the other profile"] {
		out = append(out, "neither profile links to the other")
	}
	if !have["Same e-mail address"] && !have["Same phone number"] && !hasIDSignal(c.Signals) {
		out = append(out, "no shared e-mail, phone number or identifier")
	}
	if !have["Same personal site"] {
		out = append(out, "no shared personal website")
	}
	if !have["Same picture"] {
		if len(a.Photos) == 0 || len(b.Photos) == 0 {
			out = append(out, "no picture on "+map[bool]string{true: "one side", false: "either side"}[len(a.Photos)+len(b.Photos) > 0]+" to compare")
		} else {
			out = append(out, "the pictures are not the same")
		}
	}
	return out
}

func hasIDSignal(sigs []models.Signal) bool {
	for _, s := range sigs {
		if s.Effect == "for" && strings.HasPrefix(s.Name, "Same ") && strings.HasSuffix(s.Name, " identifier") {
			return true
		}
	}
	return false
}
