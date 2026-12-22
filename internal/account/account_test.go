// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package account

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/models"
)

func fixture(now time.Time) *models.Report {
	rec := &models.Record{Platform: "Instagram", URL: "https://www.instagram.com/lhassan/", Name: "Layla Hassan", Bio: "DFIR. tg: laylachan · twitter @lhassan_dfir https://github.com/lhassan",
		Photo: "https://cdn.example/p.jpg", Usernames: []string{"instagram:lhassan"}, Websites: []string{"https://layla.example", "https://bit.ly/3abc", "https://linktr.ee/lhassan", "https://github.com/lhassan"},
		Emails: []string{"layla@layla.example"}}
	rep := &models.Report{Findings: []models.Finding{
		{Module: "profilecard", Source: "Instagram profile card", Status: models.StatusFound, Record: rec, EvidenceIDs: []string{"e1"},
			Details: map[string]string{"followers": "2.5K", "following": "300", "posts": "87", "created": "2019-04-02", "verified": "yes", "numeric id": "12345",
				"verified by their own site": "yes: layla.example links back", "site layla.example links to": "github: lhassan · mastodon: layla"}},
		{Module: "postsinstagram", Source: "Instagram public posts", Status: models.StatusFound, PostSource: &models.PostSource{Platform: "Instagram", Handle: "lhassan", URL: "https://www.instagram.com/lhassan/"}, EvidenceIDs: []string{"e1", "e2"}},
		{Module: "social", Source: "Reddit profile", Status: models.StatusFound, URL: "https://www.reddit.com/user/x"}, // no record: not an account
		{Module: "profilecard", Source: "Pinterest profile card", Status: models.StatusError, Record: rec},             // an error finding is not used
	}, Photos: []models.Photo{{URL: "https://cdn.example/p.jpg", DHash: "ffff0000ffff0000"}}}
	t0 := now.AddDate(0, 0, -60)
	for i := 0; i < 12; i++ {
		rep.Posts = append(rep.Posts, models.Post{Platform: "Instagram", Handle: "lhassan", Kind: "post", Time: t0.Add(time.Duration(i) * 120 * time.Hour).Format(time.RFC3339),
			Tags: []string{"dfir", "lgbtq"}, Mentions: []string{"sam.example"}, Likes: 100 + i, Replies: 5})
	}
	rep.Posts = append(rep.Posts, models.Post{Platform: "Instagram", Handle: "lhassan", Kind: "boost", Time: t0.Format(time.RFC3339)}, models.Post{Platform: "Mastodon", Handle: "other", Kind: "post", Time: t0.Format(time.RFC3339)})
	return rep
}

func TestBuildAccount(t *testing.T) {
	now := time.Now().UTC()
	accts := Build(fixture(now), nil, now)
	if len(accts) != 1 {
		t.Fatalf("one account expected: %+v", accts)
	}
	a := accts[0]
	if a.Key != "instagram:lhassan" || a.Name != "Layla Hassan" || a.Numbers["followers"] != "2.5K" || a.Created != "2019-04-02" || !a.Verified || a.IDs["numeric id"] != "12345" || len(a.Evidence) != 2 || len(a.Emails) != 1 {
		t.Fatalf("%+v", a)
	}
	kinds := map[string]string{}
	for _, l := range a.Links {
		kinds[l.URL] = l.Kind
	}
	if kinds["https://layla.example"] != "own-site" || kinds["https://bit.ly/3abc"] != "shortener" || kinds["https://linktr.ee/lhassan"] != "link-page" || kinds["https://github.com/lhassan"] != "social" {
		t.Errorf("link kinds: %v", kinds)
	}
	claims := map[string]models.Claimed{}
	for _, c := range a.Claimed {
		claims[c.Platform+":"+c.Handle] = c
	}
	if !claims["github:lhassan"].Confirmed || claims["mastodon:layla"].Via != "a personal site that links back to this profile" {
		t.Errorf("a verified site's accounts are confirmed claims: %+v", claims)
	}
	if c := claims["telegram:laylachan"]; c.Via != "text in the bio" || c.Confirmed {
		t.Errorf("a handle in the bio text is a claim, not a confirmed one: %+v", claims)
	}
	if _, ok := claims["twitter:lhassan_dfir"]; !ok {
		t.Errorf("twitter @name in the bio: %+v", claims)
	}
	act := a.Activity
	if act == nil || act.Posts != 13 || act.First == "" || act.PerWeek < 1 || act.LongestGapDays != 5 || act.AvgLikes < 100 || act.EngagementRate <= 0.04 || act.EngagementRate > 0.05 {
		t.Fatalf("activity %+v", act)
	}
	if len(a.TopTags) != 1 || a.TopTags[0].Label != "dfir" || len(a.TopMen) != 1 {
		t.Errorf("protected tags must not be listed: %+v", a.TopTags)
	}
}

func TestHistoryFillsChanges(t *testing.T) {
	now := time.Now().UTC()
	h := history.Open(filepath.Join(t.TempDir(), "h.json"))
	h.Observe("instagram:lhassan", history.Snapshot{At: now.AddDate(0, -2, 0), Name: "Layla", Bio: "student", PhotoHash: "0000ffff0000ffff", Links: []string{"old.example"}})
	a := Build(fixture(now), h, now)[0]
	fields := map[string]bool{}
	for _, c := range a.Changes {
		fields[c.Field] = true
	}
	if !fields["name"] || !fields["bio"] || !fields["photo"] || !fields["links"] || a.Seen != 1 {
		t.Errorf("changes %+v seen %d", a.Changes, a.Seen)
	}
}

func TestKeysAndCounts(t *testing.T) {
	if Key("Stack Overflow", "@Ann") != "stackoverflow:ann" || Key("X", "ann") != "twitter:ann" || Key("Last.fm", "ann") != "lastfm:ann" {
		t.Error("keys")
	}
	for in, want := range map[string]float64{"1,234": 1234, "2.5K": 2500, "3.4M": 3.4e6, "12": 12, "": 0, "1 234": 1234} {
		if got := ParseCount(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
	if LinkKind("https://www.etsy.com/shop/x") != "store" || LinkKind("https://en.wikipedia.org/wiki/X") != "other" || LinkKind("not a url") != "other" {
		t.Error("link kinds")
	}
}

func TestClaimedFromTextAvoidsSentences(t *testing.T) {
	got := ClaimedFromText("I post on instagram and tiktok, find me with the link. x marks the spot. ig: layla.h")
	if len(got) != 1 || got[0].Platform != "instagram" || got[0].Handle != "layla.h" {
		t.Errorf("%+v", got)
	}
}

func BenchmarkBuild(b *testing.B) {
	now := time.Now().UTC()
	rep := &models.Report{}
	for i := 0; i < 300; i++ {
		h := fmt.Sprintf("user%d", i)
		rep.Findings = append(rep.Findings, models.Finding{Module: "profilecard", Source: "Instagram profile card", Status: models.StatusFound,
			Record: &models.Record{Platform: "Instagram", Usernames: []string{"instagram:" + h}, Name: h, Bio: "ig: " + h + " https://github.com/" + h}, Details: map[string]string{"followers": "1K"}})
		for j := 0; j < 40; j++ {
			rep.Posts = append(rep.Posts, models.Post{Platform: "Instagram", Handle: h, Kind: "post", Time: now.Add(-time.Duration(j) * time.Hour).Format(time.RFC3339), Tags: []string{"a", "b"}, Likes: j})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Build(rep, nil, now)
	}
}

// A society's page is an account that exists and says why it looks like an organisation; a student's page does not.
func TestOrganisationAccountIsFlagged(t *testing.T) {
	rec := func(plat, handle, name, bio string) models.Finding {
		return models.Finding{Module: "profilecard", Source: plat + " profile card", Status: models.StatusFound,
			Record:  &models.Record{Platform: plat, URL: "https://" + plat + ".example/" + handle, Name: name, Bio: bio, Usernames: []string{plat + ":" + handle}},
			Details: map[string]string{"followers": "920", "account": handle}}
	}
	rep := &models.Report{Findings: []models.Finding{
		rec("Facebook", "rusudosoc", "RU SudoSoc", "Rhodes University's Computer Science and Information Systems Society"),
		rec("Mastodon", "seif", "Seif Alsayed", "Computer science student at Rhodes University"),
	}}
	got := map[string]string{}
	for _, a := range Build(rep, nil, time.Now()) {
		got[a.Platform] = a.Org
	}
	if got["Facebook"] == "" || got["Mastodon"] != "" {
		t.Errorf("org flags: %v", got)
	}
}

// Claims from several "site X links to" fields come out in the same order on every run, and two accounts on one platform stay two accounts.
func TestBuildIsDeterministicAndKeepsSamePlatformAccountsApart(t *testing.T) {
	rep := &models.Report{Findings: []models.Finding{
		{Module: "profilecard", Source: "GitHub profile card", Status: models.StatusFound,
			Record:  &models.Record{Platform: "GitHub", Usernames: []string{"github:alice"}},
			Details: map[string]string{"site a.example links to": "mastodon: one", "site b.example links to": "mastodon: two", "site c.example links to": "mastodon: three"}},
		{Module: "profilecard", Source: "GitHub profile card", Status: models.StatusFound, Record: &models.Record{Platform: "GitHub", Usernames: []string{"github:alice2"}}},
	}}
	var first string
	for i := 0; i < 30; i++ {
		accts := Build(rep, nil, time.Now())
		if len(accts) != 2 {
			t.Fatalf("two GitHub handles are two accounts: %+v", accts)
		}
		var got string
		for _, c := range accts[0].Claimed {
			got += c.Handle + ","
		}
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("claim order changed: %q vs %q", got, first)
		}
	}
	if first != "one,two,three," {
		t.Fatalf("claims should follow the sorted site names: %q", first)
	}
}

func TestGluedTagsAndPlainBioLinks(t *testing.T) {
	now := time.Now().UTC()
	rep := fixture(now)
	rep.Posts = append(rep.Posts, models.Post{Platform: "Instagram", Handle: "lhassan", Kind: "post", Time: now.Format(time.RFC3339), Tags: []string{"proudmuslim", "mentalhealth", "gaypride"}})
	a := Build(rep, nil, now)[0]
	for _, tg := range a.TopTags {
		if tg.Label == "proudmuslim" || tg.Label == "mentalhealth" || tg.Label == "gaypride" {
			t.Errorf("protected joined tag listed: %+v", a.TopTags)
		}
	}
	got := ClaimedFromText("Dev. https://instagram.com/rana.adel and github.com/rana")
	have := map[string]string{}
	for _, c := range got {
		have[c.Platform] = c.Handle
	}
	if have["instagram"] != "rana.adel" || have["github"] != "rana" {
		t.Errorf("plain addresses not read: %+v", got)
	}
	for _, bio := range []string{"Brand x - photographer | yt: weekly", "DJ x @someoneelse"} {
		for _, c := range ClaimedFromText(bio) {
			if c.Platform == "twitter" {
				t.Errorf("%q claims twitter %q", bio, c.Handle)
			}
		}
	}
	if c := ClaimedFromText("x: rana_adel"); len(c) != 1 || c[0].Platform != "twitter" {
		t.Errorf("x at the start is a platform: %+v", c)
	}
}

func TestNameDoesNotDependOnWhichCollectorAnsweredFirst(t *testing.T) {
	mk := func(names ...string) string {
		var fs []models.Finding
		for _, n := range names {
			fs = append(fs, models.Finding{Module: "profiles", Source: "GitHub", Status: models.StatusFound, Record: &models.Record{Platform: "GitHub", URL: "https://github.com/rana", Name: n, Usernames: []string{"github:rana"}}})
		}
		return Build(&models.Report{Findings: fs}, nil, time.Now())[0].Name
	}
	if a, b := mk("rana", "Rana Adel"), mk("Rana Adel", "rana"); a != "Rana Adel" || b != "Rana Adel" {
		t.Fatalf("%q %q", a, b)
	}
}

func TestLessCompleteReadingIsNotAChange(t *testing.T) {
	now := time.Now().UTC()
	h := history.Open(filepath.Join(t.TempDir(), "h.json"))
	h.Observe("github:rana", history.Snapshot{At: now.AddDate(0, 0, -2), Name: "Rana", Bio: "engineer in Cairo", Links: []string{"rana.example"}, Private: true})
	a := &models.Account{Key: "github:rana", Name: "Rana"} // a collector that returned only the name
	snapshot(a, nil, h, now)
	if len(a.Changes) != 0 {
		t.Fatalf("absence reported as change: %+v", a.Changes)
	}
	b := &models.Account{Key: "github:rana", Name: "Rana", Bio: "engineer in Dubai", Links: []models.Link{{URL: "https://rana.example", Kind: "own-site"}}, Private: true}
	h2 := history.Open(filepath.Join(t.TempDir(), "h2.json"))
	h2.Observe("github:rana", history.Snapshot{At: now.AddDate(0, 0, -2), Name: "Rana", Bio: "engineer in Cairo", Links: []string{"rana.example"}, Private: true})
	snapshot(b, nil, h2, now)
	if len(b.Changes) != 1 || b.Changes[0].Field != "bio" {
		t.Fatalf("a real bio edit must still show: %+v", b.Changes)
	}
}

func TestPostsOfNameAtServerAccountsAreNotMixed(t *testing.T) {
	now := time.Now().UTC()
	mk := func(h string) models.Finding {
		return models.Finding{Module: "profiles", Source: "Mastodon", Status: models.StatusFound, Record: &models.Record{Platform: "Mastodon", URL: "https://" + h, Name: "Fox", Usernames: []string{"mastodon:" + h}}}
	}
	rep := &models.Report{Findings: []models.Finding{mk("fox@one.example"), mk("fox@two.example")}}
	for i := 0; i < 20; i++ {
		rep.Posts = append(rep.Posts, models.Post{Platform: "Mastodon", Handle: "fox@one.example", Kind: "post", Time: now.Format(time.RFC3339), Text: "hello world this is a post"})
	}
	for _, a := range Build(rep, nil, now) {
		n := 0
		if a.Activity != nil {
			n = a.Activity.Posts
		}
		if a.Handle == "fox@one.example" && n != 20 || a.Handle == "fox@two.example" && n != 0 {
			t.Errorf("%s has %d posts", a.Handle, n)
		}
	}
}
