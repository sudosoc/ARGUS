// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func in(platform, source string, r models.Record) Input {
	r.Platform = platform
	return Input{Rec: r, Source: source}
}

func TestMatchNames(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want NameMatch
	}{
		{"Linus Torvalds", "linus torvalds", NameStrong},
		{"Torvalds, Linus", "Linus Torvalds", NameStrong},
		{"Linus Benedict Torvalds", "Linus Torvalds", NameStrong},
		{"José Núñez", "Jose Nunez", NameStrong},
		{"J. Roe", "Jane Roe", NamePartial},
		{"John Smith", "Jon Smith", NameNone},
		{"Jane Roe", "Jane Doe", NameNone},
		{"torvalds", "Linus Torvalds", NamePartial},
	} {
		if got := MatchNames(c.a, c.b); got != c.want {
			t.Errorf("MatchNames(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

// The failure that motivated this package: the same handle on several sites
// belongs to different people, and they must not be blended.
func TestSameHandleDifferentPeopleStayApart(t *testing.T) {
	res := Resolve([]Input{
		in("GitHub", "profiles: GitHub profile", models.Record{Name: "Linus Torvalds", Self: true, URL: "https://github.com/torvalds",
			Employers: []string{"Linux Foundation"}, Emails: []string{"torvalds@linux-foundation.org"}, Usernames: []string{"github:torvalds"}}),
		in("Gravatar", "footprint: Gravatar profile", models.Record{Emails: []string{"torvalds@linux-foundation.org"}, Self: true, Photo: "https://g/a.png"}),
		in("npm", "profiles: npm maintainer", models.Record{Usernames: []string{"npm:torvalds"}, Emails: []string{"deandb2015@gmail.com"}}),
		in("Docker Hub", "profiles: Docker Hub profile", models.Record{Usernames: []string{"dockerhub:torvalds"}, Employers: []string{"DoLoop srls"}, Location: "Italy"}),
	}, Anchors{Username: "torvalds", Email: "torvalds@linux-foundation.org", Name: "Linus Torvalds"})

	top := res.Identities[0]
	if len(top.Records) != 2 || !top.Primary {
		t.Fatalf("GitHub + Gravatar (shared e-mail) must form one identity: %+v", top.Records)
	}
	for _, r := range top.Records {
		if r.Platform == "npm" || r.Platform == "Docker Hub" {
			t.Errorf("another person's profile leaked into the identity: %s", r.Platform)
		}
	}
	for _, e := range top.Emails {
		if e.Value == "deandb2015@gmail.com" {
			t.Fatal("stranger's e-mail blended in")
		}
	}
	if top.Score < 0.8 || !contains(top.Matched, "e-mail") || !contains(top.Matched, "username") {
		t.Errorf("score %.2f matched %v", top.Score, top.Matched)
	}
	if len(res.Identities) != 3 { // identity + npm person + docker person
		t.Errorf("expected 3 separate people, got %d", len(res.Identities))
	}
}

func TestSameNameDifferentPeopleNeedAnchors(t *testing.T) {
	cairo := in("LinkedIn", "people: LinkedIn", models.Record{Name: "Jane Roe", Location: "Cairo, Egypt", Employers: []string{"Acme"}, Self: true, URL: "https://www.linkedin.com/in/janeroe"})
	berlin := in("GitHub", "people: GitHub", models.Record{Name: "Jane Roe", Location: "Berlin, Germany", Employers: []string{"Foo GmbH"}, Self: true, URL: "https://github.com/jroe"})

	res := Resolve([]Input{cairo, berlin}, Anchors{Name: "Jane Roe"})
	if len(res.Identities) != 2 {
		t.Fatalf("two Jane Roes with different place and employer must stay apart, got %d", len(res.Identities))
	}
	if !res.Ambiguous || res.SameName != 2 || res.Note == "" {
		t.Errorf("name alone is ambiguous: %+v", res)
	}

	res = Resolve([]Input{cairo, berlin}, Anchors{Name: "Jane Roe", Location: "Cairo", Company: "Acme"})
	if res.Ambiguous {
		t.Errorf("location + company should disambiguate: %+v", res.Note)
	}
	if !res.Identities[0].Primary || !strings.Contains(res.Identities[0].Label, "Cairo") {
		t.Errorf("best match should be the Cairo profile: %s", res.Identities[0].Label)
	}
	if res.Identities[0].Score <= res.Identities[1].Score*1.5 {
		t.Errorf("scores should separate clearly: %.2f vs %.2f", res.Identities[0].Score, res.Identities[1].Score)
	}
}

func TestLinkingEvidence(t *testing.T) {
	// shared ORCID links ORCID and OpenAlex records; shared photo links GitHub and Twitter;
	// the same name + location + employer links a CV to the LinkedIn page.
	res := Resolve([]Input{
		in("ORCID", "people: ORCID", models.Record{Name: "Ada Lovelace", IDs: map[string]string{"orcid": "0000-0001"}}),
		in("OpenAlex", "people: OpenAlex", models.Record{Name: "A. Lovelace", IDs: map[string]string{"orcid": "0000-0001"}, Interests: []string{"Analytical engines"}}),
		{Rec: models.Record{Platform: "GitHub", Name: "ada", Photo: "p1"}, Source: "profiles: GitHub", PhotoHash: 0xF0F0F0F0F0F0F0F0, HasHash: true},
		{Rec: models.Record{Platform: "Twitter", Name: "Ada L", Photo: "p2"}, Source: "social", PhotoHash: 0xF0F0F0F0F0F0F0F1, HasHash: true},
		in("LinkedIn", "people: LinkedIn", models.Record{Name: "Grace Hopper", Location: "Arlington, Virginia", Employers: []string{"US Navy"}, Self: true}),
		in("CV", "people: CV", models.Record{Name: "Grace Hopper", Location: "Arlington, VA", Employers: []string{"U.S. Navy Reserve"}}),
		in("ORCID", "people: other ORCID", models.Record{Name: "Ada Lovelace", IDs: map[string]string{"orcid": "0000-0002"}}),
	}, Anchors{})

	counts := map[int]int{}
	for _, id := range res.Identities {
		counts[len(id.Records)]++
	}
	// Ada(ORCID+OpenAlex)=2, GitHub+Twitter=2, Grace(LinkedIn+CV)=2, the second Ada with a different ORCID stays alone=1
	if counts[2] != 3 || counts[1] != 1 {
		t.Fatalf("clusters: %v (%d identities)", counts, len(res.Identities))
	}
	var haveReason bool
	for _, id := range res.Identities {
		for _, r := range id.Reasons {
			if strings.Contains(r, "orcid ID 0000-0001") {
				haveReason = true
			}
		}
	}
	if !haveReason {
		t.Error("link reasons must explain why records were merged")
	}
}

func TestFactsAreConfirmedByIndependentPlatforms(t *testing.T) {
	res := Resolve([]Input{
		in("LinkedIn", "a", models.Record{Name: "Jane Roe", Headline: "Engineer", Location: "Cairo, Egypt", Employers: []string{"Acme Corporation"}, Emails: []string{"jane@acme.io"}, Self: true, Websites: []string{"https://janeroe.dev"}}),
		in("GitHub", "b", models.Record{Name: "Jane Roe", Location: "Cairo", Employers: []string{"Acme"}, Emails: []string{"jane@acme.io"}, Self: true, Websites: []string{"https://www.janeroe.dev/"}}),
	}, Anchors{Name: "Jane Roe", Domain: "janeroe.dev"})
	if len(res.Identities) != 1 {
		t.Fatalf("shared e-mail should merge: %d", len(res.Identities))
	}
	id := res.Identities[0]
	if !id.Locations[0].Confirmed || !id.Employers[0].Confirmed || !id.Emails[0].Confirmed || !id.Websites[0].Confirmed {
		t.Errorf("two platforms agree -> confirmed: loc=%+v emp=%+v mail=%+v site=%+v", id.Locations, id.Employers, id.Emails, id.Websites)
	}
	if id.Headlines[0].Confirmed {
		t.Error("a headline stated by one platform is not confirmed")
	}
	if !contains(id.Matched, "domain") {
		t.Errorf("domain anchor should match: %v", id.Matched)
	}
}

func TestNameContradictionLowersScore(t *testing.T) {
	good := in("GitHub", "a", models.Record{Name: "Jane Roe", Usernames: []string{"github:jroe"}})
	bad := in("Docker Hub", "b", models.Record{Name: "Pietro Rossi", Usernames: []string{"dockerhub:jroe"}})
	res := Resolve([]Input{good, bad}, Anchors{Name: "Jane Roe", Username: "jroe"})
	if res.Identities[0].Names[0].Value != "Jane Roe" || res.Identities[0].Score <= 2*res.Identities[1].Score {
		t.Errorf("a profile with a different name must score far lower: %.2f vs %.2f", res.Identities[0].Score, res.Identities[1].Score)
	}
}

func TestProfileLinkAnchorWins(t *testing.T) {
	li := in("LinkedIn", "a", models.Record{Name: "Some Body", URL: "https://www.linkedin.com/in/some-body", Self: true})
	other := in("GitHub", "b", models.Record{Name: "Some Body", URL: "https://github.com/sbody", Self: true})
	res := Resolve([]Input{other, li}, Anchors{Name: "Some Body", Links: []string{"https://linkedin.com/in/some-body/"}})
	if res.Identities[0].Records[0].Platform != "LinkedIn" || !contains(res.Identities[0].Matched, "profile link") {
		t.Errorf("the pasted profile must win: %+v", res.Identities[0])
	}
}

// A shared handle is free to take, so it never joins two records: not alone, and not as one of the two supports a name
// needs. Two independent matching facts (here employer and place) do.
func TestSameNamePlusSameHandleAcrossPlatformsMerges(t *testing.T) {
	gh := in("GitHub", "a", models.Record{Name: "Satya Nadella", URL: "https://github.com/satyanadella", Usernames: []string{"github:satyanadella"}, Employers: []string{"Microsoft"}, Location: "Redmond", Self: true})
	wd := in("Wikidata", "b", models.Record{Name: "Satya Nadella", Usernames: []string{"twitter:satyanadella"}, Employers: []string{"Microsoft"}, Location: "Redmond"})
	oa := in("OpenAlex", "c", models.Record{Name: "Satya Nadella", Interests: []string{"Management"}})
	res := Resolve([]Input{gh, wd, oa}, Anchors{Name: "Satya Nadella"})
	if len(res.Identities) != 2 || len(res.Identities[0].Records) != 2 {
		t.Fatalf("GitHub + Wikidata (same name, employer and place) merge, OpenAlex (no link) stays apart: %d identities, first has %d records", len(res.Identities), len(res.Identities[0].Records))
	}
	if res.Identities[0].Score <= res.Identities[1].Score {
		t.Errorf("the corroborated, richer identity must outrank the thin one: %.2f vs %.2f", res.Identities[0].Score, res.Identities[1].Score)
	}
	if len(res.Identities[0].Merges) == 0 || res.Identities[0].Merges[0].Kind != "name" || !strings.Contains(res.Identities[0].Merges[0].Reason, "not counted") {
		t.Errorf("a merge carries its evidence, and says the shared handle was not counted: %+v", res.Identities[0].Merges)
	}
	// name + the same handle on two platforms, nothing else: stays apart
	res = Resolve([]Input{
		in("GitHub", "a", models.Record{Name: "Pat Lee", Usernames: []string{"github:patlee1"}}),
		in("Wikidata", "b", models.Record{Name: "Pat Lee", Usernames: []string{"twitter:patlee1"}}),
	}, Anchors{})
	if len(res.Identities) != 2 {
		t.Error("a shared handle plus a name must not merge two accounts")
	}
	// different handles never merge
	res = Resolve([]Input{
		in("GitHub", "a", models.Record{Name: "Pat Lee", Usernames: []string{"github:patlee1"}}),
		in("Wikidata", "b", models.Record{Name: "Pat Lee", Usernames: []string{"twitter:otherpat"}}),
	}, Anchors{})
	if len(res.Identities) != 2 {
		t.Error("same name with different handles must stay apart")
	}
}

// Live-audit failure: impersonator GitHub accounts copy the real person's name,
// location and employer, and used to be soft-merged into the real identity.
func TestImpersonatorOnSamePlatformIsNotMerged(t *testing.T) {
	real := in("GitHub", "a", models.Record{Name: "Linus Torvalds", URL: "https://github.com/torvalds", Self: true,
		Location: "Portland, OR", Employers: []string{"Linux Foundation"}, Usernames: []string{"github:torvalds"}})
	wiki := in("Wikidata", "b", models.Record{Name: "Linus Torvalds", Location: "Portland, Oregon", Employers: []string{"Linux Foundation"},
		Usernames: []string{"github:torvalds"}, IDs: map[string]string{"wikidata": "Q34253"}})
	fake := in("GitHub", "c", models.Record{Name: "Linus Torvalds", URL: "https://github.com/torvalds1", Self: true,
		Location: "Portland, OR", Employers: []string{"Linux Foundation"}, Usernames: []string{"github:torvalds1"}})

	res := Resolve([]Input{real, wiki, fake}, Anchors{Name: "Linus Torvalds", Username: "torvalds", Location: "Portland"})
	if len(res.Identities) != 2 {
		t.Fatalf("the clone must stay a separate identity: %d", len(res.Identities))
	}
	top := res.Identities[0]
	if len(top.Records) != 2 {
		t.Fatalf("real GitHub + Wikidata (explicit github ID) form the identity: %+v", top.Records)
	}
	for _, r := range top.Records {
		if strings.Contains(r.URL, "torvalds1") {
			t.Error("impersonator merged into the real identity")
		}
	}
}

func TestHandleOnlyAccountsAreWeakAndDoNotCauseAmbiguity(t *testing.T) {
	res := Resolve([]Input{
		in("GitHub", "a", models.Record{Name: "Jane Roe", Location: "Cairo", Usernames: []string{"github:jroe"}, URL: "https://github.com/jroe", Self: true}),
		in("npm", "b", models.Record{Usernames: []string{"npm:jroe"}}),
		in("Keybase", "c", models.Record{Usernames: []string{"keybase:jroe"}}),
		in("Bluesky", "d", models.Record{Usernames: []string{"bluesky:jroe"}}),
	}, Anchors{Name: "Jane Roe", Username: "jroe", Location: "Cairo"})
	if res.Ambiguous {
		t.Errorf("lone handle matches are not competing people: %s", res.Note)
	}
	if !res.Identities[0].Primary || res.Identities[0].Weak {
		t.Errorf("the named, anchored profile is the primary identity: %+v", res.Identities[0])
	}
	weak := 0
	for _, id := range res.Identities {
		if id.Weak {
			weak++
		}
	}
	if weak != 3 {
		t.Errorf("expected 3 weak handle-only accounts, got %d", weak)
	}
}

func TestMatchNamesTransliteration(t *testing.T) {
	strong := [][2]string{
		{"Mohamed Ahmed", "Muhammad Ahmad"},
		{"محمد أحمد", "Mohammed Ahmed"},
		{"Abdullah Hassan", "Abd Allah Hasan"},
		{"Bob Smith", "Robert Smith"},
		{"Khaled El-Sayed", "Khalid Sayed"},
		{"عبد الرحمن علي", "Abdelrahman Ali"},
	}
	for _, c := range strong {
		if got := MatchNames(c[0], c[1]); got != NameStrong {
			t.Errorf("%q ~ %q = %v, want strong", c[0], c[1], got)
		}
	}
	none := [][2]string{
		{"Mohamed Ahmed", "Mohamed Ali"},
		{"Bob Smith", "Bill Smith"},
		{"Hassan Ali", "Hussein Ali"},
	}
	for _, c := range none {
		if got := MatchNames(c[0], c[1]); got == NameStrong {
			t.Errorf("%q ~ %q = strong, want not strong", c[0], c[1])
		}
	}
}

func TestSameBioAndLocationLinksAccounts(t *testing.T) {
	bio := "Security engineer and open source maintainer building privacy tools for journalists and activists worldwide"
	in := []Input{
		{Rec: models.Record{Platform: "Mastodon", URL: "https://m.example/@jr", Name: "Jane Roe", Bio: bio, Location: "Cairo, Egypt"}},
		{Rec: models.Record{Platform: "Bluesky", URL: "https://bsky.app/profile/jr2", Name: "Jane Roe", Bio: bio + ".", Location: "Cairo"}},
		{Rec: models.Record{Platform: "Stack Overflow", URL: "https://so.example/u/9", Name: "Jane Roe", Bio: "Pastry chef from Lyon who loves bread and old cookbooks and travel"}},
	}
	res := Resolve(in, Anchors{Name: "Jane Roe"})
	var linked int
	for _, id := range res.Identities {
		if len(id.Records) == 2 {
			linked++
		}
	}
	if linked != 1 {
		t.Fatalf("expected the two accounts with the same bio to merge, the third to stay apart: %+v", res.Identities)
	}
}

// P1 backstop: whatever a collector read, a generic page's title is not a name and a site logo is not a picture.
func TestGenericNamesAndLogosAreDroppedBeforeResolving(t *testing.T) {
	fs := []models.Finding{
		{Module: "profilecard", Source: "Bandcamp profile card", Status: models.StatusFound, URL: "https://x.bandcamp.com/",
			Record: &models.Record{Platform: "Bandcamp", Name: "Signup", Self: true, Usernames: []string{"bandcamp:x"}}},
		{Module: "profilecard", Source: "Twitch profile card", Status: models.StatusFound, URL: "https://www.twitch.tv/x",
			Record: &models.Record{Platform: "Twitch", Name: "Layla Hassan", Photo: "https://static-cdn.jtvnw.net/ttv-static/metadata/twitch_logo3.jpg", Self: true, Usernames: []string{"twitch:x"}}},
	}
	res := ResolveFindings(fs, models.Target{Username: "x"}, nil)
	for _, id := range res.Identities {
		for _, n := range id.Names {
			if n.Value == "Signup" {
				t.Errorf("a generic title became a name: %+v", id.Names)
			}
		}
		for _, ph := range id.Photos {
			if strings.Contains(ph, "twitch_logo") {
				t.Errorf("a logo kept as a picture: %v", id.Photos)
			}
		}
	}
}

// P3: eleven candidates found by one handle used to score alike (36-37%). Now a lone handle match is weak, a cross-link or
// a shared picture raises a candidate, and the scores tell the candidates apart.
func TestScoresDiscriminateBetweenCandidates(t *testing.T) {
	var ins []Input
	for _, p := range []string{"GitHub", "Docker Hub", "X", "npm", "Keybase", "Bluesky", "Reddit", "Medium", "DEV", "Lichess", "Steam"} {
		ins = append(ins, in(p, "s"+p, models.Record{Platform: p, URL: "https://" + strings.ToLower(strings.ReplaceAll(p, " ", "")) + ".example/sudosoc", Usernames: []string{strings.ToLower(p) + ":sudosoc"}}))
	}
	// GitHub declares the X account and a personal site; X declares the same site back
	ins[0].Rec.Websites = []string{"https://sudosoc.example/"}
	ins[0].Rec.Usernames = append(ins[0].Rec.Usernames, "x:sudosoc")
	ins[2].Rec.Websites = []string{"https://sudosoc.example/"}
	ins[2].Rec.Usernames = []string{"x:sudosoc"}
	ins[2].Rec.URL = "https://x.com/sudosoc"
	res := Resolve(ins, Anchors{Username: "sudosoc"})
	top := res.Identities[0]
	if len(top.Records) < 2 || len(top.Merges) == 0 {
		t.Fatalf("GitHub and X are tied by a link and a shared site and must merge, with the evidence listed: %+v", top)
	}
	lone := 0.0
	for _, id := range res.Identities[1:] {
		if id.Score > lone {
			lone = id.Score
		}
	}
	if top.Score < lone+0.15 {
		t.Errorf("a cross-linked candidate must clearly outscore handle-only ones: %.2f vs %.2f", top.Score, lone)
	}
	if lone > 0.3 {
		t.Errorf("a lone shared handle is weak evidence, got %.2f", lone)
	}
}

func TestSharedHandleAloneNeverMerges(t *testing.T) {
	res := Resolve([]Input{
		in("GitHub", "a", models.Record{URL: "https://github.com/jroe", Usernames: []string{"github:jroe"}, Self: true}),
		in("Reddit", "b", models.Record{URL: "https://reddit.com/user/jroe", Usernames: []string{"reddit:jroe"}, Self: true}),
	}, Anchors{Username: "jroe"})
	if len(res.Identities) != 2 {
		t.Errorf("two accounts that only share a handle are two candidates: %d", len(res.Identities))
	}
}

func TestSharedHostOfLinkServicesIsNotEvidence(t *testing.T) {
	res := Resolve([]Input{
		in("GitHub", "a", models.Record{URL: "https://github.com/alice", Websites: []string{"https://linktr.ee/alice"}, Self: true}),
		in("Medium", "b", models.Record{URL: "https://medium.com/@bob", Websites: []string{"https://linktr.ee/bob"}, Self: true}),
	}, Anchors{})
	if len(res.Identities) != 2 {
		t.Errorf("two different linktr.ee pages are not one site: %d identities", len(res.Identities))
	}
	res = Resolve([]Input{
		in("GitHub", "a", models.Record{URL: "https://github.com/alice", Websites: []string{"https://linktr.ee/alice"}, Self: true}),
		in("Medium", "b", models.Record{URL: "https://medium.com/@alice2", Websites: []string{"https://linktr.ee/alice"}, Self: true}),
	}, Anchors{})
	if len(res.Identities) != 1 {
		t.Errorf("the same link page listed by both is evidence: %d identities", len(res.Identities))
	}
}

func TestWidelySharedPictureDoesNotMerge(t *testing.T) {
	var ins []Input
	for i, p := range []string{"GitHub", "Reddit", "Medium", "DEV", "npm", "Steam"} {
		x := in(p, string(rune('a'+i)), models.Record{URL: "https://" + strings.ToLower(p) + ".example/u" + string(rune('a'+i)), Usernames: []string{strings.ToLower(p) + ":u" + string(rune('a'+i))}})
		x.PhotoHash, x.HasHash = 0xdeadbeefdeadbeef, true
		ins = append(ins, x)
	}
	if res := Resolve(ins, Anchors{}); len(res.Identities) != len(ins) {
		t.Errorf("a picture on six unrelated accounts is a stock image, not a person: %d identities", len(res.Identities))
	}
	// two accounts with the same picture are tied
	ins = ins[:2]
	if res := Resolve(ins, Anchors{}); len(res.Identities) != 1 || res.Identities[0].Merges[0].Kind != "picture" {
		t.Errorf("two accounts with one picture are one candidate with the evidence recorded: %+v", res.Identities)
	}
}

func TestMergeCanBeUndone(t *testing.T) {
	a := in("GitHub", "a", models.Record{URL: "https://github.com/jroe", Websites: []string{"https://jroe.example/"}, Self: true})
	b := in("Medium", "b", models.Record{URL: "https://medium.com/@jroe", Websites: []string{"https://jroe.example/"}, Self: true})
	res := Resolve([]Input{a, b}, Anchors{})
	if len(res.Identities) != 1 || len(res.Identities[0].Merges) != 1 {
		t.Fatalf("they share a personal site: %+v", res.Identities)
	}
	m := res.Identities[0]
	split := models.Split{A: m.Records[m.Merges[0].A].Key, B: m.Records[m.Merges[0].B].Key}
	if split.A == "" || split.B == "" {
		t.Fatalf("records carry a key: %+v", m.Records)
	}
	res = ResolveWith([]Input{a, b}, Anchors{}, Options{Never: []models.Split{split}})
	if len(res.Identities) != 2 {
		t.Errorf("an undone merge keeps the records apart: %d identities", len(res.Identities))
	}
}

// Commit identities often list one person under several spellings. Before, the whole comma-joined list became one
// "name" (profile cards) or whichever name came first in a random order (e-mail footprint); fuller names were lost.
func TestCommitAuthorNamesAreAllKept(t *testing.T) {
	tgt := models.Target{Username: "sudosoc"}
	commits := models.Finding{Module: "profiles", Source: "GitHub commit identities", Category: "profile", URL: "https://github.com/sudosoc", Status: models.StatusFound, Confidence: 0.9,
		Details: map[string]string{"handle": "sudosoc", "commit author names": "Seif, Seif Alsayed, sudosoc, GitHub, seif@example.org"}}
	res := ResolveFindings([]models.Finding{commits}, tgt, nil)
	if len(res.Identities) != 1 {
		t.Fatalf("identities: %d", len(res.Identities))
	}
	id := res.Identities[0]
	var got []string
	for _, n := range id.Names {
		got = append(got, n.Value)
	}
	if len(got) == 0 || got[0] != "Seif Alsayed" {
		t.Errorf("the fullest name must lead and stand for the shorter one, got %v", got)
	}
	for _, n := range got {
		if strings.Contains(n, ",") || strings.EqualFold(n, "sudosoc") || strings.EqualFold(n, "github") || strings.Contains(n, "@") {
			t.Errorf("not a person's name: %q in %v", n, got)
		}
	}
}

func TestFootprintCommitNamesNeedNoOrder(t *testing.T) {
	for i := 0; i < 20; i++ {
		f := models.Finding{Module: "footprint", Source: "Git commits authored with this e-mail", URL: "https://github.com/x/y", Status: models.StatusFound,
			Details: map[string]string{"author names used": "S, Seif Alsayed Ahmed, Seif Alsayed", "GitHub logins": "sudosoc"}}
		r, ok := RecordFromFinding(f, Anchors{})
		if !ok || r.Name != "Seif Alsayed Ahmed" {
			t.Fatalf("run %d: name %q ok=%v", i, r.Name, ok)
		}
		if len(r.AltNames) != 2 {
			t.Fatalf("the other spellings are kept: %v", r.AltNames)
		}
	}
}

func TestPageTitlesNeverBecomeNames(t *testing.T) {
	for _, title := range []string{"About - Linktree", "Instagram at Taplink", "telegram on DeviantArt", "Instagram's profile", "Support Telegram Blog"} {
		f := models.Finding{Module: "profiles", Source: "Linktree profile", Category: "profile", URL: "https://linktr.ee/x", Status: models.StatusFound,
			Details: map[string]string{"display name": title, "handle": "x"}}
		res := ResolveFindings([]models.Finding{f}, models.Target{Username: "x"}, nil)
		for _, id := range res.Identities {
			for _, n := range id.Names {
				t.Errorf("%q became the name %q", title, n.Value)
			}
		}
	}
}

// A shared handle plus a partly matching name is what every account under that handle looks like: it must not read as "likely".
func TestHandleAndNameAloneAreNeverLikely(t *testing.T) {
	a := models.Identity{ID: 1, Label: "Seif Alsayed", Names: []models.Fact{fact("Seif Alsayed")}, Usernames: []models.Fact{fact("github:sudosoc")}}
	b := models.Identity{ID: 2, Label: "Seif", Names: []models.Fact{fact("Seif")}, Usernames: []models.Fact{fact("x:sudosoc")}}
	c := Compare(a, b, nil)
	if c.Verdict == "likely" || c.Verdict == "same" {
		t.Errorf("handle + partial name is not strong evidence: %s %.2f", c.Verdict, c.Score)
	}
	if len(c.Missing) < 3 {
		t.Errorf("it must say which evidence is missing: %v", c.Missing)
	}
	// the same pair with a shared e-mail is a different matter
	a.Emails, b.Emails = []models.Fact{fact("s@example.org")}, []models.Fact{fact("s@example.org")}
	if c := Compare(a, b, nil); c.Verdict != "likely" && c.Verdict != "same" {
		t.Errorf("a shared e-mail with the handle is real evidence: %s %.2f", c.Verdict, c.Score)
	}
}

func TestHandleShownAsNameIsNotAContradiction(t *testing.T) {
	id := &models.Identity{Names: []models.Fact{fact("Seif Alsayed"), fact("sudosoc")}, Usernames: []models.Fact{fact("github:sudosoc")}}
	for _, c := range conflicts(id) {
		if strings.Contains(c, "names differ") {
			t.Errorf("a handle is not a different name: %s", c)
		}
	}
	// two real, different names still conflict
	id.Names = []models.Fact{fact("Seif Alsayed"), fact("Maria Lopez")}
	var found bool
	for _, c := range conflicts(id) {
		found = found || strings.Contains(c, "names differ")
	}
	if !found {
		t.Error("different full names must still be reported")
	}
}

// A short or lower-case display name read from a structured profile field (an API) is a real name; the same word taken from a page title is not.
func TestStructuredDisplayNameSurvivesTheBackstop(t *testing.T) {
	api := models.Finding{Module: "profiles", Source: "GitHub", Status: models.StatusFound, URL: "https://github.com/sudosoc",
		Record: &models.Record{Platform: "GitHub", Name: "seif", Self: true, Usernames: []string{"github:sudosoc"}}}
	res := ResolveFindings([]models.Finding{api}, models.Target{Username: "sudosoc"}, nil)
	got := false
	for _, id := range res.Identities {
		for _, n := range id.Names {
			if n.Value == "seif" {
				got = true
			}
		}
	}
	if !got {
		t.Errorf("an API display name was dropped: %+v", res.Identities)
	}
	page := api
	page.Module = "profilecard"
	res = ResolveFindings([]models.Finding{page}, models.Target{Username: "sudosoc"}, nil)
	for _, id := range res.Identities {
		for _, n := range id.Names {
			if n.Value == "seif" {
				t.Errorf("a lower-case single word from a page title became a name: %+v", id.Names)
			}
		}
	}
}

// A picture counts only while it is rare on BOTH sides: a record whose picture is close to a stock image used by many
// other accounts is not tied to that image's owner just because its own neighbourhood is small.
func TestStockPictureOnOneSideDoesNotMerge(t *testing.T) {
	mid := uint64(0x0123456789abcdef)
	flip := func(from, to int) uint64 { // flips bits from..to-1
		v := mid
		for b := from; b < to; b++ {
			v ^= 1 << uint(b)
		}
		return v
	}
	// hashes[0..4] are all within 6 bits of each other (the stock image); hashes[5] is 6 bits from mid but 11-12 from the rest
	hashes := []uint64{mid, mid ^ 0b11111, mid ^ 0b11110, mid ^ 0b11101, mid ^ 0b11011, flip(6, 12)}
	var ins []Input
	for i, p := range []string{"GitHub", "Reddit", "Medium", "DEV", "npm", "Steam"} {
		x := in(p, string(rune('a'+i)), models.Record{URL: "https://" + strings.ToLower(p) + ".example/u" + string(rune('a'+i)), Usernames: []string{strings.ToLower(p) + ":u" + string(rune('a'+i))}})
		x.PhotoHash, x.HasHash = hashes[i], true
		ins = append(ins, x)
	}
	if res := Resolve(ins, Anchors{}); len(res.Identities) != len(ins) {
		t.Errorf("a stock picture must not tie a neighbour to its owner: %d identities for %d accounts", len(res.Identities), len(ins))
	}
}

// Equal scores must not be ordered by map iteration: the same input always gives the same identities in the same order.
func TestResolveIsDeterministic(t *testing.T) {
	mk := func() []Input {
		var ins []Input
		for _, p := range []string{"GitHub", "Reddit", "Medium", "DEV", "npm", "Steam", "GitLab", "Keybase"} {
			ins = append(ins, in(p, p, models.Record{URL: "https://" + strings.ToLower(p) + ".example/same", Usernames: []string{strings.ToLower(p) + ":same"},
				IDs: map[string]string{"zeta": "1", "alpha": "2", "mid": "3"}}))
		}
		return ins
	}
	first := Resolve(mk(), Anchors{Username: "same"})
	for i := 0; i < 30; i++ {
		got := Resolve(mk(), Anchors{Username: "same"})
		if len(got.Identities) != len(first.Identities) {
			t.Fatalf("run %d: %d vs %d identities", i, len(got.Identities), len(first.Identities))
		}
		for k := range got.Identities {
			if got.Identities[k].Records[0].URL != first.Identities[k].Records[0].URL || strings.Join(got.Identities[k].Matched, ",") != strings.Join(first.Identities[k].Matched, ",") {
				t.Fatalf("run %d: identity %d differs", i, k)
			}
		}
	}
}

func TestCompareSignalsOrderIsStable(t *testing.T) {
	a := models.Identity{ID: 1, IDs: map[string]string{"orcid": "1", "wikidata": "Q1", "openalex": "A1"}}
	b := models.Identity{ID: 2, IDs: map[string]string{"orcid": "1", "wikidata": "Q1", "openalex": "A1"}}
	first := Compare(a, b, nil)
	for i := 0; i < 30; i++ {
		got := Compare(a, b, nil)
		for k := range got.Signals {
			if got.Signals[k].Name != first.Signals[k].Name {
				t.Fatalf("run %d: signal %d is %q, was %q", i, k, got.Signals[k].Name, first.Signals[k].Name)
			}
		}
	}
}

// Two accounts of different names on different hosts that carry the same public SSH key are one person: the strongest
// account-level link, worded as such.
func TestSharedSSHKeyJoinsAccounts(t *testing.T) {
	kind, fp := models.SSHKeyKind+"Zm9vYmFy", "SHA256:Zm9vYmFy"
	res := Resolve([]Input{
		{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/alice", Self: true, Usernames: []string{"github:alice"}, IDs: map[string]string{kind: fp}}, Source: "profiles: GitHub public SSH keys"},
		{Rec: models.Record{Platform: "Launchpad", URL: "https://launchpad.net/~asmith", Self: true, Usernames: []string{"launchpad:asmith"}, IDs: map[string]string{kind: fp}}, Source: "profiles: Launchpad public SSH keys"},
		{Rec: models.Record{Platform: "GitLab", URL: "https://gitlab.com/bob", Self: true, Usernames: []string{"gitlab:bob"}, IDs: map[string]string{models.SSHKeyKind + "b3RoZXI": "SHA256:b3RoZXI"}}, Source: "profiles: GitLab public SSH keys"},
	}, Anchors{Username: "alice"})
	if len(res.Identities) != 2 {
		t.Fatalf("want alice+asmith joined and bob apart, got %d identities", len(res.Identities))
	}
	var joined *models.Identity
	for i := range res.Identities {
		if len(res.Identities[i].Records) == 2 {
			joined = &res.Identities[i]
		}
	}
	if joined == nil || len(joined.Merges) != 1 || joined.Merges[0].Strength != 0.95 || !strings.Contains(joined.Merges[0].Reason, "public SSH key") {
		t.Fatalf("merge: %+v", joined)
	}
}
