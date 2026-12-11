// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func acct(plat, handle string, mut func(*models.Account)) models.Account {
	a := models.Account{Key: strings.ToLower(plat) + ":" + handle, Platform: plat, Handle: handle, Sources: []string{plat + " profile card"}, Evidence: []string{"e1"}}
	if mut != nil {
		mut(&a)
	}
	return a
}

func find(cs []models.Correlation, a, b string) *models.Correlation {
	for i, c := range cs {
		if (c.A == a && c.B == b) || (c.A == b && c.B == a) {
			return &cs[i]
		}
	}
	return nil
}

func hasKind(c *models.Correlation, kind string) bool {
	for _, s := range c.Signals {
		if s.Kind == kind {
			return true
		}
	}
	return false
}

func TestCrossReferenceBothWaysIsTheStrongestSignal(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		acct("Instagram", "lhassan", func(a *models.Account) {
			a.Name = "Layla Hassan"
			a.Claimed = []models.Claimed{{Platform: "github", Handle: "layla-h", Via: "a link on the profile"}}
		}),
		acct("GitHub", "layla-h", func(a *models.Account) {
			a.Name = "Layla H."
			a.Claimed = []models.Claimed{{Platform: "instagram", Handle: "lhassan", Via: "text in the bio"}}
		}),
	}}
	cs, _ := Run(rep)
	c := find(cs, "instagram:lhassan", "github:layla-h")
	if c == nil || c.Verdict != "same" || c.Score < 0.9 || c.Caveat == "" {
		t.Fatalf("%+v", cs)
	}
	s := c.Signals[0]
	if s.Kind != "cross-reference" || s.Weight != 0.95 || !strings.Contains(s.Source, "e1") || !strings.Contains(s.Reason, "each account points to the other") {
		t.Errorf("every signal has a weight, a source with evidence ids and a reason: %+v", s)
	}
}

func TestSimilarityAloneNeverMakesALikelyMatch(t *testing.T) {
	// the same long handle and the same picture and a similar name: three likenesses, nothing the owner stated
	rep := &models.Report{
		Photos: []models.Photo{{URL: "pa", DHash: "ffff0000ffff0000"}, {URL: "pb", DHash: "ffff0000ffff0001"}},
		Accounts: []models.Account{
			acct("Instagram", "layla_hassan_eg", func(a *models.Account) { a.Name = "Layla Hassan"; a.Photo = "pa" }),
			acct("TikTok", "layla.hassan.eg", func(a *models.Account) { a.Name = "Layla Hassan"; a.Photo = "pb" }),
		}}
	cs, _ := Run(rep)
	c := find(cs, "instagram:layla_hassan_eg", "tiktok:layla.hassan.eg")
	if c == nil {
		t.Fatalf("a lead worth showing: %+v", cs)
	}
	if c.Verdict == "likely" || c.Verdict == "same" {
		t.Errorf("likeness alone must not read as a match: %+v", c)
	}
	if !hasKind(c, "image") || !hasKind(c, "username") || !hasKind(c, "name") {
		t.Errorf("%+v", c.Signals)
	}
}

func TestSharedIdentifierAndLinkAreStrong(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		acct("Instagram", "a1", func(a *models.Account) {
			a.Emails = []string{"layla@layla.example"}
			a.Links = []models.Link{{URL: "https://layla.example/", Kind: "own-site"}}
		}),
		acct("Telegram", "b2", func(a *models.Account) {
			a.Emails = []string{"LAYLA@layla.example"}
			a.Links = []models.Link{{URL: "https://layla.example/about", Kind: "own-site"}}
		}),
		acct("Twitch", "c3", func(a *models.Account) { a.Links = []models.Link{{URL: "https://layla.example/", Kind: "own-site"}} }),
	}}
	cs, _ := Run(rep)
	ab := find(cs, "instagram:a1", "telegram:b2")
	if ab == nil || ab.Verdict != "same" || !hasKind(ab, "identifier") || !hasKind(ab, "link") {
		t.Fatalf("%+v", cs)
	}
	ac := find(cs, "instagram:a1", "twitch:c3")
	if ac == nil || !hasKind(ac, "link") || ac.Verdict == "same" {
		t.Errorf("a shared personal site alone is a lead: %+v", ac)
	}
}

func TestDefaultAvatarsAreIgnored(t *testing.T) {
	rep := &models.Report{Photos: []models.Photo{{URL: "d", DHash: "1234567812345678"}}}
	for i := 0; i < 5; i++ {
		rep.Accounts = append(rep.Accounts, acct("Site", fmt.Sprintf("user%d", i), func(a *models.Account) { a.Photo = "d" }))
	}
	if cs, _ := Run(rep); len(cs) != 0 {
		t.Errorf("a picture shared by five accounts is a placeholder, not a link: %+v", cs)
	}
}

func TestShortCommonHandlesCountForLittle(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{acct("Instagram", "bob", nil), acct("TikTok", "bob", nil)}}
	if cs, _ := Run(rep); len(cs) != 0 {
		t.Errorf("two accounts called bob: %+v", cs)
	}
}

func TestDifferentFullNamesCountAgainst(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		acct("Instagram", "layla_hassan_eg", func(a *models.Account) { a.Name = "Layla Hassan" }),
		acct("TikTok", "layla_hassan_eg", func(a *models.Account) { a.Name = "Omar Khaled" }),
	}}
	cs, _ := Run(rep)
	for _, c := range cs {
		if c.Score >= 0.35 {
			t.Errorf("the same handle but two different full names must stay weak: %+v", c)
		}
	}
}

func TestWritingStyleIsOnlyEverASmallAddition(t *testing.T) {
	mk := func(seed int) []string {
		var out []string
		for i := 0; i < 30; i++ {
			out = append(out, fmt.Sprintf("Honestly I think the detection rules for case %d are fine, but the logging is not good enough, so we should fix it first and then talk about the rest, right?", i*seed))
		}
		return out
	}
	other := []string{}
	for i := 0; i < 30; i++ {
		other = append(other, fmt.Sprintf("WOW!!! Amazing day %d at the beach with friends 😍😍 so much fun!!! Can't wait for tomorrow!!! Love you all!!!", i))
	}
	var posts []models.Post
	add := func(plat, h string, texts []string) {
		for _, x := range texts {
			posts = append(posts, models.Post{Platform: plat, Handle: h, Kind: "post", Text: x})
		}
	}
	add("Mastodon", "a", mk(1))
	add("Bluesky", "b", mk(2))
	add("Reddit", "c", other)
	rep := &models.Report{Posts: posts, Accounts: []models.Account{acct("Mastodon", "a", nil), acct("Bluesky", "b", nil), acct("Reddit", "c", nil)}}
	cs, _ := Run(rep)
	if len(cs) != 0 {
		t.Errorf("writing alone must not list a pair: %+v", cs)
	}
	// with real evidence behind the pair it is added, but small
	rep.Accounts[0].Handle, rep.Accounts[1].Handle = "layla_dfir", "layla_dfir"
	rep.Accounts[0].Key, rep.Accounts[1].Key = "mastodon:layla_dfir", "bluesky:layla_dfir"
	for i := range rep.Posts {
		if rep.Posts[i].Handle == "a" {
			rep.Posts[i].Handle = "layla_dfir"
		}
		if rep.Posts[i].Handle == "b" {
			rep.Posts[i].Handle = "layla_dfir"
		}
	}
	for i := 0; i < 2; i++ {
		rep.Accounts[i].Links = []models.Link{{URL: "https://layla.example/", Kind: "own-site"}}
	}
	// both accounts now collide on one key for the style index; give them distinct platforms (already) and check the signal
	cs, _ = Run(rep)
	c := find(cs, "mastodon:layla_dfir", "bluesky:layla_dfir")
	if c == nil || !hasKind(c, "writing") {
		t.Fatalf("%+v", cs)
	}
	for _, s := range c.Signals {
		if s.Kind == "writing" && s.Weight > 0.25 {
			t.Errorf("writing weighs at most 0.25: %+v", s)
		}
	}
}

func TestRelationsFromPosts(t *testing.T) {
	rep := &models.Report{
		Accounts: []models.Account{acct("Instagram", "layla", func(a *models.Account) {
			a.URL = "https://www.instagram.com/layla/"
			a.Claimed = []models.Claimed{{Platform: "github", Handle: "lh"}}
		})},
		Posts: []models.Post{
			{Platform: "Instagram", Handle: "layla", Kind: "post", Time: "2026-05-01T10:00:00Z", Mentions: []string{"sam.example", "omar"}, URL: "https://x/1"},
			{Platform: "Instagram", Handle: "layla", Kind: "post", Time: "2026-06-01T10:00:00Z", Mentions: []string{"sam.example"}, URL: "https://x/2"},
			{Platform: "Instagram", Handle: "layla", Kind: "reply", ReplyTo: "omar", Time: "2026-06-02T10:00:00Z"},
			{Platform: "Telegram", Handle: "dfirnotes", Kind: "boost", Author: "othernews", Time: "2026-06-03T10:00:00Z"},
		}}
	_, rels := Run(rep)
	got := map[string]models.Relation{}
	for _, r := range rels {
		got[r.From+">"+r.To+":"+r.Kind] = r
	}
	if r := got["instagram:layla>instagram:sam.example:mention"]; r.Count != 2 || r.Last != "2026-06-01" || r.Via != "https://x/2" {
		t.Errorf("%+v", got)
	}
	if got["instagram:layla>instagram:omar:reply"].Count != 1 || got["telegram:dfirnotes>telegram:othernews:forward"].Count != 1 || got["instagram:layla>github:lh:link"].Count != 1 {
		t.Errorf("%+v", got)
	}
}

// Performance and memory: a few hundred accounts and tens of thousands of posts.
func bigReport(accounts, postsEach int) *models.Report {
	rep := &models.Report{}
	for i := 0; i < accounts; i++ {
		h := fmt.Sprintf("user%d", i)
		rep.Accounts = append(rep.Accounts, acct([]string{"Instagram", "TikTok", "Mastodon"}[i%3], h, func(a *models.Account) {
			a.Name = fmt.Sprintf("Person %d", i%50)
			a.Photo = fmt.Sprintf("p%d", i)
			a.Links = []models.Link{{URL: fmt.Sprintf("https://site%d.example/", i%40), Kind: "own-site"}}
		}))
		rep.Photos = append(rep.Photos, models.Photo{URL: fmt.Sprintf("p%d", i), DHash: fmt.Sprintf("%016x", uint64(i)*0x9E3779B97F4A7C15)})
		for j := 0; j < postsEach; j++ {
			rep.Posts = append(rep.Posts, models.Post{Platform: rep.Accounts[i].Platform, Handle: h, Kind: "post", Time: "2026-01-01T00:00:00Z",
				Text: fmt.Sprintf("a reasonably long public sentence number %d about security work and coffee, written by user %d today", j, i), Mentions: []string{fmt.Sprintf("user%d", (i+j)%accounts)}})
		}
	}
	return rep
}

func TestScalesToHundredsOfAccounts(t *testing.T) {
	rep := bigReport(300, 40) // 12,000 posts
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	cs, rels := Run(rep)
	runtime.ReadMemStats(&after)
	t.Logf("300 accounts, %d posts: %d correlations, %d relations, %.1f MB allocated in total", len(rep.Posts), len(cs), len(rels), float64(after.TotalAlloc-before.TotalAlloc)/1e6)
	if len(cs) > maxPairs || len(rels) > 400 {
		t.Errorf("results must stay bounded: %d %d", len(cs), len(rels))
	}
	if mb := float64(after.TotalAlloc-before.TotalAlloc) / 1e6; mb > 150 {
		t.Errorf("too much memory for 300 accounts: %.0f MB", mb)
	}
}

func BenchmarkRun(b *testing.B) {
	rep := bigReport(300, 40)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Run(rep)
	}
}

func TestNamesThatOnlyContainTheHandleAreNotANameMatch(t *testing.T) {
	rep := &models.Report{Accounts: []models.Account{
		acct("Campsite", "telegram", func(a *models.Account) { a.Name = "telegram's Campsite.bio" }),
		acct("DeviantArt", "telegram", func(a *models.Account) { a.Name = "Telegram on DeviantArt" }),
	}}
	cs, _ := Run(rep)
	if c := find(cs, "campsite:telegram", "deviantart:telegram"); c != nil && hasKind(c, "name") {
		t.Errorf("names that match only through the handle must not count as a name signal: %+v", c)
	}
}

func TestAPairSharingOnlyTheUsernameIsNotListed(t *testing.T) {
	two := func(mut func(*models.Account)) []models.Correlation {
		rep := &models.Report{Accounts: []models.Account{
			acct("Instagram", "layla_hassan_eg", mut),
			acct("TikTok", "layla_hassan_eg", mut),
		}}
		cs, _ := Run(rep)
		return cs
	}
	if cs := two(nil); len(cs) != 0 {
		t.Errorf("a long handle alone must not be listed: %+v", cs)
	}
	if cs := two(func(a *models.Account) { a.Name = "Layla Hassan" }); len(cs) != 0 {
		t.Errorf("a handle and a name are still not evidence of one owner: %+v", cs)
	}
	if cs := two(func(a *models.Account) { a.Emails = []string{"layla@example.org"} }); len(cs) != 1 {
		t.Errorf("a shared identifier lists the pair: %+v", cs)
	}
	if cs := two(func(a *models.Account) { a.Links = []models.Link{{URL: "https://layla.example/", Kind: "own-site"}} }); len(cs) != 1 {
		t.Errorf("a shared personal site lists the pair: %+v", cs)
	}
}

// An organisation's page that shares an address with a person's page is not linked to that person.
func TestOrganisationAccountsAreNeverLinked(t *testing.T) {
	site := []models.Link{{URL: "https://sudosoc.example/", Kind: "own-site"}}
	rep := &models.Report{Accounts: []models.Account{
		acct("Facebook", "rusudosoc", func(a *models.Account) { a.Links = site; a.Org = "the bio describes the page as an organisation" }),
		acct("GitHub", "seif", func(a *models.Account) { a.Links = site }),
	}}
	if cs, _ := Run(rep); len(cs) != 0 {
		t.Errorf("linked: %+v", cs)
	}
	rep.Accounts[0].Org = ""
	if cs, _ := Run(rep); len(cs) == 0 {
		t.Error("control: without the flag the shared site is a lead")
	}
}

func TestCrossPostingIsASupportingSignalOnly(t *testing.T) {
	cross := func(text, link string) models.Finding {
		return models.Finding{Module: "posts", Category: models.CrossPostCategory, Status: models.StatusFound,
			Details: map[string]string{"account a": "bluesky:quietfox", "account b": "mastodon:fox@social.example", "same text": text, "same link": link}}
	}
	accounts := []models.Account{acct("Bluesky", "quietfox", nil), acct("Mastodon", "fox@social.example", nil)}
	// nothing else in common: without the cross-posting finding the pair is not even weighed
	if cs, _ := Run(&models.Report{Accounts: accounts}); find(cs, "bluesky:quietfox", "mastodon:fox@social.example") != nil {
		t.Fatalf("no shared signal, no pair: %+v", cs)
	}
	cs, _ := Run(&models.Report{Accounts: accounts, Findings: []models.Finding{cross("2", "1")}})
	c := find(cs, "bluesky:quietfox", "mastodon:fox@social.example")
	if c == nil || !hasKind(c, "cross-post") {
		t.Fatalf("two cross-posted texts make a pair worth listing: %+v", cs)
	}
	if c.Verdict == "same" || c.Verdict == "likely" || !strings.Contains(c.Signals[0].Reason, "not proof") {
		t.Fatalf("cross-posting alone is never more than possible: %+v", c)
	}
	cs, _ = Run(&models.Report{Accounts: accounts, Findings: []models.Finding{cross("0", "1")}})
	if c := find(cs, "bluesky:quietfox", "mastodon:fox@social.example"); c != nil {
		t.Fatalf("one shared link alone is below the listing threshold: %+v", c)
	}
	// with a shared handle the cross-post is what makes the pair more than a handle match
	accounts = []models.Account{acct("Bluesky", "quietfoxes", nil), acct("Mastodon", "quietfoxes", nil)}
	f := cross("1", "0")
	f.Details["account a"], f.Details["account b"] = "bluesky:quietfoxes", "mastodon:quietfoxes"
	cs, _ = Run(&models.Report{Accounts: accounts, Findings: []models.Finding{f}})
	if c := find(cs, "bluesky:quietfoxes", "mastodon:quietfoxes"); c == nil || !hasKind(c, "cross-post") || !hasKind(c, "username") || c.Verdict == "likely" || c.Verdict == "same" {
		t.Fatalf("a handle and a cross-post: listed, still not likely: %+v", c)
	}
}

// The same public SSH key on two accounts of different names is a very strong link: only the key's owner can add it.
func TestSharedSSHKeyIsAVeryStrongLink(t *testing.T) {
	kind := models.SSHKeyKind + "q3K0o1Q2w9ZfJvXHc4l8mJ1o8m0rN4c3b2a1x0y9z8w"
	rep := &models.Report{Accounts: []models.Account{
		acct("GitHub", "alice", func(a *models.Account) {
			a.IDs = map[string]string{kind: "SHA256:q3K0o1Q2w9ZfJvXHc4l8mJ1o8m0rN4c3b2a1x0y9z8w"}
		}),
		acct("Launchpad", "a-smith", func(a *models.Account) {
			a.IDs = map[string]string{kind: "SHA256:q3K0o1Q2w9ZfJvXHc4l8mJ1o8m0rN4c3b2a1x0y9z8w"}
		}),
	}}
	cs, _ := Run(rep)
	c := find(cs, "github:alice", "launchpad:a-smith")
	if c == nil || c.Verdict != "same" || !hasKind(c, "identifier") {
		t.Fatalf("%+v", cs)
	}
	if s := c.Signals[0]; s.Weight != 0.95 || !strings.Contains(s.Reason, "public SSH key") || !strings.Contains(s.Reason, "only the key's owner") {
		t.Errorf("signal: %+v", s)
	}
}
