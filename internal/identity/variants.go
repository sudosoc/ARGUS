// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"sort"
	"strings"
	"unicode"
)

// Spelling variants of a typed name, for searching.
//
// Matching already treats Elsayed / Alsayed / El-Sayed as one name (nameTokens,
// the consonant skeleton). Searching did not: the collectors looked up exactly
// what was typed, so a person written "Alsayed" in the sources was never found
// by "Elsayed". WordVariants and SearchVariants produce the other usual
// spellings, so every name search can also ask for them. They are guesses to
// search with, never evidence: a result found through a variant is checked
// against the typed name exactly like any other (MatchNames).

// letter alternations common in Latin writings of Arabic (and other) names.
// Each pair applies in both directions, one substitution at a time.
var spellPairs = [][2]string{
	{"e", "a"}, {"ei", "ai"}, {"ei", "ay"}, {"ei", "ey"}, {"ai", "ay"}, {"o", "u"}, {"ou", "u"}, {"oo", "u"},
	{"ee", "i"}, {"y", "i"}, {"ph", "f"}, {"q", "k"}, {"j", "g"}, {"dh", "z"}, {"th", "s"}, {"kh", "k"},
	{"gh", "g"}, {"aa", "a"}, {"ss", "s"}, {"mm", "m"}, {"dd", "d"}, {"ll", "l"}, {"nn", "n"}, {"tt", "t"},
	{"ow", "ou"}, {"w", "u"}, {"c", "k"}, {"sh", "ch"},
}

// articlePrefix reports the glued article ("el", "al") a word starts with and the rest.
// A word that is itself a dictionary name (Elias, Alexander…) is left alone.
func articlePrefix(w string) (art, rest string, ok bool) {
	lw := fold(strings.ToLower(w))
	for _, a := range []string{"el", "al"} {
		if strings.HasPrefix(lw, a) && len(lw) >= len(a)+4 && groupID(lw) == 0 {
			return a, lw[len(a):], true
		}
	}
	return "", "", false
}

func matchCase(model, s string) string {
	if s == "" {
		return s
	}
	r := []rune(model)
	if len(r) > 0 && unicode.IsUpper(r[0]) {
		sr := []rune(s)
		sr[0] = unicode.ToUpper(sr[0])
		return string(sr)
	}
	return s
}

// WordVariants lists other usual Latin spellings of one name word, most likely
// first and without the word itself. Arabic words and words shorter than three
// letters have none (the dictionary variants of LatinVariants cover names).
func WordVariants(w string) []string {
	w = strings.TrimSpace(w)
	if len([]rune(w)) < 3 || isArabic(w) {
		return nil
	}
	lw := fold(strings.ToLower(w))
	seen := map[string]bool{lw: true}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[fold(strings.ToLower(s))] || len(s) < 3 {
			return
		}
		seen[fold(strings.ToLower(s))] = true
		out = append(out, matchCase(w, s))
	}
	// the article: Elsayed <-> Alsayed <-> El Sayed <-> Sayed
	if art, rest, ok := articlePrefix(w); ok {
		other := "al"
		if art == "al" {
			other = "el"
		}
		add(other + rest)
		add(art + " " + rest)
		add(other + " " + rest)
		add(rest)
	} else if groupID(lw) == 0 && len(lw) >= 4 {
		// a bare family name that often carries the article (Sayed, Masry…): offer it only for
		// names the dictionary knows to take one
		if lw == "sayed" || lw == "sayyid" || lw == "masry" || lw == "sherif" || lw == "gendy" {
			add("el" + lw)
			add("al" + lw)
		}
	}
	// single letter-group substitutions, both directions
	type cand struct {
		s     string
		score int
	}
	var cands []cand
	for i, p := range spellPairs {
		dirs := [][2]string{{p[0], p[1]}, {p[1], p[0]}}
		if len(p[0]) > len(p[1]) && len(p[1]) == 1 && p[0] != "ph" && p[0] != "ou" { // only collapse: "aa"->"a", "ss"->"s"
			dirs = dirs[:1]
		}
		for _, dir := range dirs {
			from, to := dir[0], dir[1]
			idx := 0
			for {
				j := strings.Index(lw[idx:], from)
				if j < 0 {
					break
				}
				j += idx
				c := lw[:j] + to + lw[j+len(from):]
				cands = append(cands, cand{c, i})
				idx = j + 1
			}
		}
	}
	sort.SliceStable(cands, func(a, b int) bool { return cands[a].score < cands[b].score })
	for _, c := range cands {
		add(c.s)
	}
	return out
}

// SearchVariants returns up to n other spellings of the whole name to search
// for, most useful first: the dictionary forms of the given names (Mohamed /
// Muhammad, Arabic / Latin) and the rule-based spellings of every word, the
// last word (the family name, the part people most often spell differently)
// first. The typed name itself is never included.
func SearchVariants(name string, n int) []string {
	words := strings.Fields(name)
	if len(words) == 0 || n <= 0 {
		return nil
	}
	seen := map[string]bool{strings.ToLower(strings.Join(words, " ")): true}
	var out []string
	add := func(s string) {
		k := strings.ToLower(strings.Join(strings.Fields(s), " "))
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, strings.Join(strings.Fields(s), " "))
	}
	for _, v := range LatinVariants(name, 2) {
		add(v)
	}
	per := make([][]string, len(words))
	maxLen := 0
	for i, w := range words {
		per[i] = WordVariants(w)
		maxLen = max(maxLen, len(per[i]))
	}
	for k := 0; k < maxLen && len(out) < n; k++ {
		for i := len(words) - 1; i >= 0 && len(out) < n; i-- { // family name first
			if k >= len(per[i]) {
				continue
			}
			parts := append([]string(nil), words...)
			parts[i] = per[i][k]
			add(strings.Join(parts, " "))
		}
	}
	if len(out) > n {
		out = out[:n]
	}
	return out
}
