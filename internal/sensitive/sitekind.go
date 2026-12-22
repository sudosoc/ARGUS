// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sensitive

import "strings"

var siteKinds = []struct {
	kind  string
	words []string
}{
	{"adult", []string{"porn", "xxx", "sex", "erotic", "nsfw", "fetish", "onlyfans", "fansly", "chaturbate", "camsoda", "stripchat", "myfreecams", "adult", "escort", "hentai", "xvideos", "xhamster", "redtube", "webcam", "cams"}},
	{"dating", []string{"dating", "tinder", "badoo", "okcupid", "grindr", "hinge", "bumble", "match.com", "hookup", "meetme", "pof.com", "plentyoffish", "feeld", "scruff", "jdate", "muslima", "zoosk"}},
	{"medical", []string{"health", "medical", "patient", "cancer", "diabetes", "therapy", "mental", "hiv", "pregnan", "depression", "rehab", "addict", "patientslikeme", "drugs-forum", "bluelight"}},
	{"political", []string{"politic", "party", "gop", "conservative", "liberal", "activis", "parler", "gab.com", "truthsocial", "truth social", "4chan", "8kun", "tradeunion", "labour", "communis", "socialis", "campaign"}},
	{"religion", []string{"christian", "muslim", "islam", "church", "jewish", "catholic", "quran", "bible", "prayer", "mosque"}},
	{"orientation", []string{"lgbt", "queer", "planetromeo", "transfem", "gay", "lesbian", "trans"}},
}

// wholeToken are the short or common words that count only as a whole word of the name ("sex" is not in "essexdev").
var wholeToken = map[string]bool{"sex": true, "cams": true, "party": true, "gop": true, "hiv": true, "adult": true, "health": true, "mental": true, "patient": true,
	"therapy": true, "rehab": true, "addict": true, "labour": true, "campaign": true, "hinge": true, "bumble": true, "gay": true, "trans": true, "church": true, "prayer": true}

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		out[t] = true
	}
	return out
}

// SiteKind names a sensitive kind of site (adult, dating, medical, political, religion, orientation) from its name, address
// and tags, or "" when none fits. It is a rough shape test used only to keep an unverified claim by an outside tool off the
// lists a person is judged by; it says nothing about the account owner. Pass the host, not an address that carries the
// person's handle; short words must be a whole word of the text.
func SiteKind(parts ...string) string {
	s := strings.ToLower(strings.Join(parts, " "))
	tok := tokens(s)
	for _, k := range siteKinds {
		for _, w := range k.words {
			if wholeToken[w] {
				if tok[w] {
					return k.kind
				}
			} else if strings.Contains(s, w) {
				return k.kind
			}
		}
	}
	return ""
}
