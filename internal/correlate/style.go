// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Style is a small, measurable profile of how an account writes. It is a weak signal: many people write alike, and one person
// writes differently in different places. It is used only to add a little to other evidence, never alone.
type Style struct {
	grams  map[[3]rune]float64 // character 3-gram frequencies (normalised to unit length)
	order  [][3]rune           // the grams in a fixed order, so sums over them are the same on every run
	words  map[string]float64  // function-word rates
	punct  [6]float64          // ! ? , . … ; per 100 characters
	avgLen float64             // average words per item
	upper  float64             // share of letters that are capitals
	emoji  float64             // share of items with an emoji
	items  int
	nWords int
}

const (
	minItems = 8
	minWords = 300
)

// functionWords are common words whose rate is a habit more than a topic (English, plus a few markers for other languages).
var functionWords = []string{"the", "and", "of", "to", "in", "is", "that", "it", "for", "on", "with", "as", "this", "but", "not", "so", "just", "i", "my", "you",
	"و", "في", "من", "على", "ان", "إن", "هذا", "ما", "مش", "ده", "دي", "انا", "أنا", "لا", "يا", "كل",
	"le", "la", "de", "et", "un", "une", "des", "el", "los", "que", "der", "die", "und", "das"}

// StyleOf measures the texts of an account. It returns nil when there is too little to say anything.
func StyleOf(texts []string) *Style {
	if len(texts) < minItems {
		return nil
	}
	s := &Style{grams: map[[3]rune]float64{}, words: map[string]float64{}, items: len(texts)}
	var chars, letters, upper, withEmoji int
	var totalWords int
	counts := map[[3]rune]float64{}
	for _, t := range texts {
		low := strings.ToLower(t)
		hasEmoji := false
		for _, r := range t {
			chars++
			if unicode.IsLetter(r) {
				letters++
				if unicode.IsUpper(r) {
					upper++
				}
			}
			switch r {
			case '!':
				s.punct[0]++
			case '?', '؟':
				s.punct[1]++
			case ',', '،':
				s.punct[2]++
			case '.':
				s.punct[3]++
			case '…':
				s.punct[4]++
			case ';':
				s.punct[5]++
			}
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
				hasEmoji = true // counted once per item; the rest of the text is still measured
			}
		}
		if hasEmoji {
			withEmoji++
		}
		rs := []rune(low)
		for i := 0; i+3 <= len(rs); i++ {
			counts[[3]rune{rs[i], rs[i+1], rs[i+2]}]++
		}
		ws := strings.FieldsFunc(low, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r) })
		totalWords += len(ws)
		for _, w := range ws {
			s.words[w]++
		}
	}
	if totalWords < minWords || chars == 0 {
		return nil
	}
	s.nWords = totalWords
	// keep the 400 most frequent grams, as a unit vector
	type kv struct {
		k [3]rune
		v float64
	}
	var top []kv
	for k, v := range counts {
		top = append(top, kv{k, v})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].v != top[j].v {
			return top[i].v > top[j].v
		}
		return string(top[i].k[:]) < string(top[j].k[:])
	})
	if len(top) > 400 {
		top = top[:400]
	}
	var norm float64
	for _, e := range top {
		norm += e.v * e.v
	}
	norm = math.Sqrt(norm)
	for _, e := range top {
		s.grams[e.k] = e.v / norm
		s.order = append(s.order, e.k)
	}
	fw := map[string]float64{}
	for _, w := range functionWords {
		fw[w] = s.words[w] / float64(totalWords)
	}
	s.words = fw
	for i := range s.punct {
		s.punct[i] = s.punct[i] / float64(chars) * 100
	}
	s.avgLen = float64(totalWords) / float64(len(texts))
	if letters > 0 {
		s.upper = float64(upper) / float64(letters)
	}
	s.emoji = float64(withEmoji) / float64(len(texts))
	return s
}

// Similarity returns 0..1: how alike two accounts write. 0 when either has too little text.
func Similarity(a, b *Style) float64 {
	if a == nil || b == nil {
		return 0
	}
	var dot float64
	for _, k := range a.order {
		dot += a.grams[k] * b.grams[k]
	}
	// function-word profile: 1 - normalised L1 distance
	var l1, tot float64
	for _, w := range functionWords {
		x, y := a.words[w], b.words[w]
		l1 += math.Abs(x - y)
		tot += x + y
	}
	fwSim := 0.0
	if tot > 0 {
		fwSim = 1 - l1/tot
	}
	var pd, pt float64
	for i := range a.punct {
		pd += math.Abs(a.punct[i] - b.punct[i])
		pt += a.punct[i] + b.punct[i]
	}
	pSim := 1.0
	if pt > 0 {
		pSim = 1 - pd/pt
	}
	lenSim := 1 - math.Min(1, math.Abs(a.avgLen-b.avgLen)/math.Max(a.avgLen, b.avgLen))
	capSim := 1 - math.Min(1, math.Abs(a.upper-b.upper)*8)
	emoSim := 1 - math.Min(1, math.Abs(a.emoji-b.emoji)*2)
	return 0.45*dot + 0.2*fwSim + 0.15*pSim + 0.1*lenSim + 0.05*capSim + 0.05*emoSim
}
