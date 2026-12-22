// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// An emoji in a text must not cut the measurement of the rest of that text short, and an item counts once however many emoji it has.
func TestStyleCountsWholeTextsAfterAnEmoji(t *testing.T) {
	var plain, emoji []string
	for i := 0; i < 10; i++ {
		base := fmt.Sprintf("Honestly I think the rules for case %d are fine, but the logging is not good enough. We should fix it first, right?! ", i)
		plain = append(plain, strings.Repeat(base, 3))
		emoji = append(emoji, "😍😍😍 "+strings.Repeat(base, 3))
	}
	sp, se := StyleOf(plain), StyleOf(emoji)
	if sp == nil || se == nil {
		t.Fatal("enough text to measure")
	}
	if se.emoji != 1 || sp.emoji != 0 {
		t.Errorf("emoji share: %v / %v", se.emoji, sp.emoji)
	}
	// punctuation per 100 characters must not collapse because the text starts with an emoji
	if se.punct[0] < sp.punct[0]*0.5 {
		t.Errorf("punctuation after an emoji was dropped: %v vs %v", se.punct[0], sp.punct[0])
	}
	if s := Similarity(sp, se); s <= 0 || Similarity(sp, se) != s {
		t.Errorf("similarity should be stable: %v", s)
	}
}

// Identifier signals are listed in the same order on every run.
func TestIdentifierSignalOrderIsStable(t *testing.T) {
	ids := map[string]string{"numeric id": "1", "steam id": "2", "user id": "3"}
	rep := &models.Report{Accounts: []models.Account{
		acct("Steam", "x1", func(a *models.Account) { a.IDs = ids }),
		acct("Reddit", "y2", func(a *models.Account) { a.IDs = ids }),
	}}
	var first string
	for i := 0; i < 30; i++ {
		cs, _ := Run(rep)
		if len(cs) != 1 {
			t.Fatalf("expected one pair: %+v", cs)
		}
		var got string
		for _, s := range cs[0].Signals {
			got += s.Reason + "|"
		}
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("signal order changed:\n%s\n%s", got, first)
		}
	}
}

func TestTwoProfilesOnOnePublicSiteAreNotOnePersonalSite(t *testing.T) {
	for _, host := range []string{"stackoverflow.com", "kaggle.com", "orcid.org", "bitbucket.org", "threads.com", "mastodon.online"} {
		rep := &models.Report{Accounts: []models.Account{
			acct("GitHub", "karim91", func(a *models.Account) {
				a.Name = "Karim Adel"
				a.Links = []models.Link{{URL: "https://" + host + "/users/1/a", Kind: "own-site"}}
			}),
			acct("GitLab", "kadel_dev", func(a *models.Account) {
				a.Name = "Kareem Adel"
				a.Links = []models.Link{{URL: "https://" + host + "/users/2/b", Kind: "own-site"}}
			}),
		}}
		cs, _ := Run(rep)
		if c := find(cs, "github:karim91", "gitlab:kadel_dev"); c != nil && (hasKind(c, "link") || c.Verdict == "likely") {
			t.Errorf("%s: %+v", host, c)
		}
	}
	// the same site root still ties two accounts
	rep := &models.Report{Accounts: []models.Account{
		acct("GitHub", "layla", func(a *models.Account) {
			a.Name = "Layla H"
			a.Links = []models.Link{{URL: "https://layla.example/", Kind: "own-site"}}
		}),
		acct("GitLab", "lh", func(a *models.Account) {
			a.Name = "Layla H"
			a.Links = []models.Link{{URL: "https://layla.example/about", Kind: "own-site"}}
		}),
	}}
	cs, _ := Run(rep)
	if c := find(cs, "github:layla", "gitlab:lh"); c == nil || !hasKind(c, "link") {
		t.Errorf("same site root: %+v", cs)
	}
}

func TestNameAtServerAccountsAreNotMixed(t *testing.T) {
	text := strings.Repeat("Honestly I think the rules for this are fine, but the logging is not good enough, so we should fix it first. ", 3)
	rep := &models.Report{
		Accounts: []models.Account{
			acct("Mastodon", "fox@one.example", func(a *models.Account) { a.Name = "Fox Moss" }),
			acct("Mastodon", "fox@two.example", func(a *models.Account) { a.Name = "Fox Moss" }),
		},
	}
	for i := 0; i < 20; i++ {
		rep.Posts = append(rep.Posts, models.Post{Platform: "Mastodon", Handle: "fox@one.example", Kind: "post", Text: fmt.Sprintf("%s item %d", text, i)})
	}
	cs, _ := Run(rep)
	if c := find(cs, "mastodon:fox@one.example", "mastodon:fox@two.example"); c != nil && hasKind(c, "writing") {
		t.Fatalf("text compared with itself: %+v", c)
	}

	// b) a link naming fox on one server is not a claim on fox@evil.example
	rep = &models.Report{Accounts: []models.Account{
		acct("GitHub", "rfx", func(a *models.Account) {
			a.Name = "Rana Fox"
			a.Claimed = []models.Claimed{{Platform: "mastodon", Handle: "fox", URL: "https://mastodon.social/@fox", Via: "a link on the profile"}}
		}),
		acct("Mastodon", "fox@evil.example", func(a *models.Account) { a.Name = "Rana Fox" }),
	}}
	cs, _ = Run(rep)
	if c := find(cs, "github:rfx", "mastodon:fox@evil.example"); c != nil && hasKind(c, "cross-reference") {
		t.Fatalf("another server's account was named: %+v", c)
	}

	// c) the true claim is found even with nothing else in common
	rep.Accounts[1] = acct("Mastodon", "fox@mastodon.social", nil)
	cs, _ = Run(rep)
	if c := find(cs, "github:rfx", "mastodon:fox@mastodon.social"); c == nil || !hasKind(c, "cross-reference") {
		t.Fatalf("claim missed: %+v", cs)
	}

	// d) the relation attaches to the account key
	rep.Posts = []models.Post{{Platform: "Mastodon", Handle: "fox@mastodon.social", Kind: "reply", ReplyTo: "fox@mastodon.social"}}
	rep.Accounts = append(rep.Accounts, acct("Mastodon", "sam@mastodon.social", nil))
	rep.Posts = []models.Post{{Platform: "Mastodon", Handle: "fox@mastodon.social", Kind: "reply", ReplyTo: "sam@mastodon.social"}}
	_, rels := Run(rep)
	ok := false
	for _, r := range rels {
		ok = ok || r.From == "mastodon:fox@mastodon.social" && r.To == "mastodon:sam@mastodon.social"
	}
	if !ok {
		t.Fatalf("relations %+v", rels)
	}
}

func TestSimilarHandleIsNotListedWhereTheSameHandleIsNot(t *testing.T) {
	rep := func(h2 string) *models.Report {
		return &models.Report{Accounts: []models.Account{
			acct("GitHub", "lailahassan", func(a *models.Account) { a.Name = "Layla Hasan" }),
			acct("GitLab", h2, func(a *models.Account) { a.Name = "Layla Hasan" }),
		}}
	}
	if cs, _ := Run(rep("lailahassan")); len(cs) != 0 {
		t.Fatalf("identical handle listed: %+v", cs)
	}
	if cs, _ := Run(rep("lailahassan1")); len(cs) != 0 {
		t.Fatalf("near-identical handle listed: %+v", cs)
	}
}
