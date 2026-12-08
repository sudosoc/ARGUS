// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// commonGiven and commonFamily are very frequent name parts. A name made only of such parts ("Mohamed Ahmed", "John Smith") names
// thousands of people, so a search for it says almost nothing about the one who is meant.
var commonGiven = wordSet(`john david michael james daniel robert william richard joseph thomas charles chris christopher matthew mark paul peter
	anna maria mary sara sarah emma jessica jennifer laura lisa linda anne
	mohamed mohammed muhammad mohammad ahmed ahmad mahmoud mostafa mustafa ali omar umar youssef yousef yusuf hassan hussein hussain khaled khalid karim kareem amr ibrahim
	abdullah abdulla abdelrahman abdel mahmood tarek tareq sherif sameh hany wael walid ayman essam
	fatma fatima nour noor mariam maryam yasmin aya hana huda salma
	jose juan luis carlos antonio manuel pedro jean pierre marie wei li wang zhang liu chen yang`)

var commonFamily = wordSet(`smith johnson williams brown jones miller davis garcia wilson anderson taylor thomas moore martin jackson white harris clark lewis lee walker hall
	allen young king wright scott green baker adams nelson hill campbell mitchell roberts carter phillips evans turner parker collins edwards stewart morris murphy cook rogers
	mohamed mohammed muhammad ahmed ahmad ali hassan hussein ibrahim mahmoud mostafa mustafa abdallah abdullah omar salem saleh said saeed
	kim park choi nguyen tran le pham wang li zhang liu chen yang singh kumar patel sharma khan
	rodriguez martinez hernandez lopez gonzalez perez sanchez ramirez torres`)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

func foldWord(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CommonName says whether a person's name is too short or too ordinary to search for on its own, with the reason for the log. It looks
// at shape and at a short list of very frequent name parts; a rare name can still belong to two people, so a false result is not proof.
// A name that is not a name at all (one word, initials only) is also reported, since a search for it finds strangers.
func CommonName(name string) (bool, string) {
	var toks []string
	for _, f := range strings.Fields(name) {
		if t := foldWord(f); t != "" {
			toks = append(toks, t)
		}
	}
	switch {
	case len(toks) < 2:
		return true, "a single word is not a name to search for"
	case len(toks) > 5:
		return true, "too long to be a name (probably a sentence or a title)"
	}
	letters := 0
	for _, t := range toks {
		letters += len([]rune(t))
		if len([]rune(t)) == 1 {
			return true, "an initial instead of a name part"
		}
	}
	if letters < 8 {
		return true, "very short name"
	}
	first, last := toks[0], toks[len(toks)-1]
	if (commonGiven[first] || commonFamily[first]) && (commonFamily[last] || commonGiven[last]) {
		return true, "both the first and the family name are very common"
	}
	return false, ""
}
