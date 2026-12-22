// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"slices"
	"strings"
	"unicode"
)

// Spelling variants of a typed name, for searching.
//
// Matching treats Elsayed / Alsayed / El-Sayed as one name (nameTokens, the dictionary). A search service does not, so every name
// search also asks for the other usual spellings. They are only something to search with, never evidence: a result found through a
// variant is checked against the name that was typed (MatchNames, NameInText) exactly like any other.

func matchCase(model, s string) string {
	r := []rune(model)
	if s != "" && len(r) > 0 && unicode.IsUpper(r[0]) {
		sr := []rune(s)
		sr[0] = unicode.ToUpper(sr[0])
		return string(sr)
	}
	return s
}

// joined writes a name with its separate articles and compound prefixes glued: "Omar El-Sayed" -> "Omar Elsayed",
// "Abdel Rahman Ali" -> "Abdelrahman Ali", "عبد الرحمن" -> "عبدالرحمن".
func joined(name string) []string {
	ws := strings.Fields(strings.ReplaceAll(name, "-", " "))
	var out []string
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		for i+1 < len(ws) {
			lw := foldWord(w)
			if !articles[lw] && compoundPrefix[lw] == "" && !articles[strings.TrimPrefix(lw, "abd")] {
				break
			}
			if lw == "al" && len(ws) == 2 && !arabicName(ws[1]) {
				break // "Al Gore"
			}
			i++
			w = matchCase(w, strings.ToLower(w)+strings.ToLower(ws[i]))
		}
		out = append(out, w)
	}
	return out
}

// SearchVariants returns up to n other spellings of a whole name to search for, most useful first: the name with its article or
// compound glued (Elsayed), the other article (Alsayed), then one word at a time in the dictionary's spellings (Mohamed / Mohammed),
// the article written apart or left out, and the usual y / i ending. An Arabic name gives Latin spellings only when every word has
// one, and a Latin name its Arabic form on the same condition, so a spelling never mixes two scripts. The typed name is not included.
func SearchVariants(name string, n int) []string {
	name = StripTitle(name)
	words := joined(name)
	if len(words) == 0 || n <= 0 {
		return nil
	}
	seen := map[string]bool{strings.ToLower(strings.Join(strings.Fields(name), " ")): true}
	var out []string
	add := func(parts []string) {
		s := strings.Join(parts, " ")
		k := strings.ToLower(s)
		if len(out) >= n || seen[k] || MatchNames(name, s) == NameNone && len(words) > 1 {
			return
		}
		seen[k] = true
		out = append(out, s)
	}
	with := func(i int, w string) []string {
		p := slices.Clone(words)
		p[i] = matchCase(words[i], w)
		return p
	}
	if isArabic(name) {
		add(words)
		for _, p := range inScript(words, false, n) {
			add(p)
			if q := slices.Clone(p); len(q) > 0 { // and the family name's other article
				if s := swapArticle(q[len(q)-1]); s != "" {
					q[len(q)-1] = matchCase(q[len(q)-1], s)
					add(q)
				}
			}
		}
		return out
	}
	add(words)
	last := len(words) - 1
	for i := last; i >= 0; i-- { // the family name is the word most often written differently
		if s := swapArticle(words[i]); s != "" {
			add(with(i, s))
		}
	}
	dict := func(k int) {
		for i, w := range words {
			if g := groupID(w); g != 0 {
				var l []string
				for _, f := range forms(g, false) {
					if !strings.EqualFold(f, foldWord(w)) && bareWord(f) != bareWord(foldWord(w)) {
						l = append(l, f)
					}
				}
				if k < len(l) {
					add(with(i, l[k]))
				}
			}
		}
	}
	dict(0)
	for i := last; i >= 0; i-- {
		lw := foldWord(words[i])
		if rest := bareWord(lw); rest != lw {
			add(with(i, lw[:2]+" "+matchCase(words[i], rest)))
			add(with(i, rest))
		}
	}
	if ar := inScript(words, true, 1); len(ar) > 0 {
		add(ar[0])
	}
	dict(1)
	if slices.ContainsFunc(words, func(w string) bool { return arabicName(w) || bareWord(foldWord(w)) != foldWord(w) }) {
		for i := last; i >= 0; i-- { // Metwally / Metwalli
			lw := foldWord(words[i])
			if r, ok := strings.CutSuffix(lw, "y"); ok && len(lw) >= 5 {
				add(with(i, r+"i"))
			} else if r, ok := strings.CutSuffix(lw, "i"); ok && len(lw) >= 5 {
				add(with(i, r+"y"))
			}
		}
	}
	dict(2)
	return out
}

// swapArticle writes a word with the other glued article (Elsayed -> alsayed), "" when it has none.
func swapArticle(w string) string {
	lw := foldWord(w)
	rest := bareWord(lw)
	if rest == lw || isArabic(lw) {
		return ""
	}
	if strings.HasPrefix(lw, "el") {
		return "al" + rest
	}
	return "el" + rest
}

// inScript writes a name in the other script through the dictionary, nil unless every word is listed. It returns up to n versions.
func inScript(words []string, arabic bool, n int) [][]string {
	lists := make([][]string, len(words))
	most := 0
	for i, w := range words {
		if g := groupID(w); g != 0 {
			lists[i] = forms(g, arabic)
		}
		if len(lists[i]) == 0 {
			return nil
		}
		most = max(most, len(lists[i]))
	}
	var out [][]string
	for k := 0; k < most && len(out) < n; k++ {
		p := make([]string, len(words))
		for i, l := range lists {
			p[i] = l[min(k, len(l)-1)]
			if !arabic {
				p[i] = matchCase("A", p[i])
			}
		}
		out = append(out, p)
	}
	return out
}

// LatinVariants returns up to n other Latin spellings of a name from the dictionary.
func LatinVariants(name string, n int) []string {
	var out []string
	for _, v := range SearchVariants(name, n+4) {
		if !isArabic(v) && len(out) < n {
			out = append(out, v)
		}
	}
	return out
}

// latinLetters are letters an accent fold leaves alone.
var latinLetters = strings.NewReplacer("ł", "l", "ø", "o", "đ", "d", "ß", "ss", "æ", "ae", "œ", "oe", "ı", "i", "ð", "d", "þ", "th")

// HandleParts returns the ASCII words a handle or an address is usually built from: titles and suffixes dropped, Abdel / Abu / El
// glued to the word they belong to, accents removed, an Arabic name in its first Latin spelling ("Dr. Omar El Sayed, PhD" -> omar,
// elsayed; "José García" -> jose, garcia). It is nil when a word has no known Latin form: a guess with a hole in it is nobody's handle.
func HandleParts(name string) []string {
	if isArabic(name) {
		l := inScript(joined(StripTitle(name)), false, 1)
		if len(l) == 0 {
			return nil
		}
		name = strings.Join(l[0], " ")
	}
	raw := rawWords(name)
	var out []string
	glue := ""
	for i, w := range raw {
		w = latinLetters.Replace(w)
		if strings.IndexFunc(w, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
			return nil
		}
		more := i+1 < len(raw)
		if more && lineage[w] && i > 0 {
			continue
		}
		if more && (articles[w] || compoundPrefix[w] != "") && !(w == "al" && len(raw) == 2) {
			glue += w
			continue
		}
		if (w == "din" || w == "eldin" || w == "eddine") && len(out) > 0 { // Salah El Din is one given name
			out[len(out)-1] += glue + w
		} else {
			out = append(out, glue+w)
		}
		glue = ""
	}
	return out
}
