// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sensitive

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// matchReference is the old Match: phrases normalised on every call, words compared through hitWord.
func matchReference(text string) []string {
	if len(text) < 2 {
		return nil
	}
	words := normalise(text)
	if len(words) == 0 {
		return nil
	}
	joined := " " + strings.Join(words, " ") + " "
	joined = strings.ReplaceAll(joined, " liberal arts ", " ")
	words = strings.Fields(joined)
	var bareWords, forms []string
	for _, w := range words {
		bareWords = append(bareWords, bare(w))
		if harmless(w) {
			continue
		}
		forms = append(forms, stripAl(w)...)
		if strings.ContainsAny(w, "/-'") {
			for _, part := range strings.FieldsFunc(w, func(r rune) bool { return r == '/' || r == '-' || r == '\'' }) {
				if !harmless(part) {
					forms = append(forms, stripAl(part)...)
				}
			}
		}
	}
	joinedBare := " " + strings.Join(bareWords, " ") + " "
	var cats []string
	for _, r := range rules {
		hit := false
		for _, f := range forms {
			if hitWord(r, f) {
				hit = true
				break
			}
		}
		if !hit {
			for _, p := range r.phrases {
				ph := " " + strings.Join(normalise(p), " ") + " "
				if strings.Contains(joined, ph) || strings.Contains(joinedBare, ph) {
					hit = true
					break
				}
			}
		}
		if hit {
			cats = append(cats, Categories[r.cat])
		}
	}
	return cats
}

func TestCompiledMatchEqualsReference(t *testing.T) {
	var pool []string
	for _, r := range rules {
		pool = append(pool, r.words...)
		for _, s := range r.stems {
			pool = append(pool, s, s+"ing", strings.ToUpper(s))
		}
		pool = append(pool, r.phrases...)
	}
	pool = append(pool, "coffee", "liberal arts", "Islamabad", "r/atheism", "anti-war", "the", "dogs", "gods", "cats", "الصحة النفسية", "بالمسجد")
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 20000; i++ {
		n := 1 + rng.Intn(4)
		var parts []string
		for j := 0; j < n; j++ {
			w := pool[rng.Intn(len(pool))]
			if rng.Intn(5) == 0 {
				w += "s"
			}
			parts = append(parts, w)
		}
		txt := strings.Join(parts, " ")
		if got, want := Match(txt), matchReference(txt); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %v want %v", txt, got, want)
		}
	}
}
