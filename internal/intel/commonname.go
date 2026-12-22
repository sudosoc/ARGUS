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
	jose juan luis carlos antonio manuel pedro jean pierre marie wei li wang zhang liu chen yang
	محمد احمد محمود مصطفي علي عمر يوسف حسن حسين خالد كريم عمرو ابراهيم عبدالله عبدالرحمن طارق شريف وليد ساره فاطمه مريم نور السيد`)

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
		switch {
		case r == 'أ' || r == 'إ' || r == 'آ':
			b.WriteRune('ا')
		case r == 'ى':
			b.WriteRune('ي')
		case r == 'ة':
			b.WriteRune('ه')
		case unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) || unicode.IsDigit(r):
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
	letters, least, common := 0, 8, true
	for i, t := range toks {
		n := len([]rune(t))
		letters += n
		if strings.IndexFunc(t, func(r rune) bool { return unicode.Is(unicode.Arabic, r) }) >= 0 {
			least = 6 // Arabic leaves the short vowels out: "عمر خيرت" is as long as "Omar Khairat"
		}
		middle := i > 0 && i < len(toks)-1 // a middle initial ("Seif M. Alsayed") is no reason to refuse the name
		if n == 1 && !middle {
			return true, "an initial instead of a name part"
		}
		if n > 1 || !middle {
			common = common && (commonGiven[t] || commonFamily[t])
		}
	}
	if letters < least {
		return true, "very short name"
	}
	if common {
		return true, "every part of the name is very common"
	}
	return false, ""
}
