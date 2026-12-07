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
	{"political", []string{"politic", "party", "gop", "conservative", "liberal", "activis", "parler", "gab.com", "truthsocial", "4chan", "8kun", "tradeunion", "labour", "communis", "socialis", "campaign"}},
}

// SiteKind names a sensitive kind of site (adult, dating, medical, political) from its name, address and tags, or "" when none
// fits. It is a rough shape test used only to keep an unverified claim by an outside tool off the lists a person is judged by;
// it says nothing about the account owner.
func SiteKind(parts ...string) string {
	s := strings.ToLower(strings.Join(parts, " "))
	for _, k := range siteKinds {
		for _, w := range k.words {
			if strings.Contains(s, w) {
				return k.kind
			}
		}
	}
	return ""
}
