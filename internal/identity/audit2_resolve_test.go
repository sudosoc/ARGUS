// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func shape(res Result) string {
	var parts []string
	for _, id := range res.Identities {
		var ks []string
		for _, r := range id.Records {
			ks = append(ks, r.URL)
		}
		sort.Strings(ks)
		parts = append(parts, strings.Join(ks, ","))
	}
	sort.Strings(parts)
	return strings.Join(parts, " | ")
}

func TestCommitsOfOwnAccountJoinTheProfileInAnyOrder(t *testing.T) {
	in := []Input{
		{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/jroe", Name: "Jane Roe", Emails: []string{"jane@roe.example"}, Usernames: []string{"github:jroe"}}, Source: "profiles: GitHub"},
		{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/jroe/dotfiles", Emails: []string{"jane@roe.example"}, Usernames: []string{"github:jroe"}}, Source: "footprint: commits"},
		{Rec: models.Record{Platform: "Gravatar", URL: "https://gravatar.com/janeroe", Name: "Jane Roe", Emails: []string{"jane@roe.example"}}, Source: "footprint: gravatar"},
	}
	rng := rand.New(rand.NewSource(1))
	want := ""
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(in), func(a, b int) { in[a], in[b] = in[b], in[a] })
		res := Resolve(in, Anchors{Email: "jane@roe.example"})
		if len(res.Identities) != 1 || res.Identities[0].Weak {
			t.Fatalf("run %d: %d identities: %s", i, len(res.Identities), shape(res))
		}
		if s := shape(res); want != "" && s != want {
			t.Fatalf("order changed the result: %s vs %s", s, want)
		} else {
			want = s
		}
	}
}

func TestImpersonatorStillKeptApart(t *testing.T) {
	in := []Input{
		{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/torvalds", Emails: []string{"l@x.example"}, Usernames: []string{"github:torvalds"}}, Source: "a"},
		{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/torvalds1", Emails: []string{"l@x.example"}, Usernames: []string{"github:torvalds1"}}, Source: "b"},
	}
	if res := Resolve(in, Anchors{}); len(res.Identities) < 2 {
		t.Fatalf("two GitHub accounts merged: %s", shape(res))
	}
}

func TestTwoColleaguesSharingTheEmployersAccountStayApart(t *testing.T) {
	a := Input{Rec: models.Record{Platform: "LinkedIn", URL: "https://linkedin.com/in/peter-stone", Name: "Peter Stone", Websites: []string{"https://twitter.com/acme"}}, Source: "a"}
	b := Input{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/lkim", Name: "Laura Kim", Websites: []string{"https://twitter.com/acme"}}, Source: "b"}
	if res := Resolve([]Input{a, b}, Anchors{}); len(res.Identities) != 2 {
		t.Fatalf("merged on a third party's account: %s", shape(res))
	}
	// the same person under a different name still merges when the account is hers
	c := Input{Rec: models.Record{Platform: "GitHub", URL: "https://github.com/x", Name: "DJ Someone Else", Websites: []string{"https://twitter.com/acme"}}, Source: "c"}
	d := Input{Rec: models.Record{Platform: "Twitter", URL: "https://twitter.com/acme", Name: "Jane Roe"}, Source: "d"}
	if res := Resolve([]Input{c, d}, Anchors{}); len(res.Identities) != 1 {
		t.Fatalf("owner-declared link no longer merges: %s", shape(res))
	}
}

func TestLatinNameLeadsOverArabicOfTheSamePerson(t *testing.T) {
	l := &accList{same: func(x, y string) bool { return MatchNames(x, y) == NameStrong }, pick: longerName}
	if got := longerName("Seif Elsayed", "سيف السيد المصري الكبير"); got != "Seif Elsayed" {
		t.Fatal(got)
	}
	if got := longerName("سيف السيد المصري الكبير", "Seif Elsayed"); got != "Seif Elsayed" {
		t.Fatal(got)
	}
	_ = l
	_ = fmt.Sprint
}
