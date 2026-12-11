// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// The profile card and the posts reader of one Instagram account become one account entry with the richer values of both.
func TestOneAccountFromTwoReaders(t *testing.T) {
	card := models.Finding{Module: "profilecard", Source: "Instagram profile card", Category: "profile", URL: "https://www.instagram.com/sudosoc/", Status: models.StatusFound,
		Details: map[string]string{"account": "sudosoc", "followers": "1.2K", "following": "46", "posts": "0"},
		Record: &models.Record{Platform: "Instagram", URL: "https://www.instagram.com/sudosoc/", Self: true, Photo: "https://cdn.example/a.jpg",
			Usernames: []string{"instagram:sudosoc"}, Stats: map[string]string{"followers": "1.2K", "following": "46", "posts": "0"}}}
	posts := models.Finding{Module: "postsinstagram", Source: "Instagram public posts", Category: "posts", URL: "https://www.instagram.com/sudosoc/", Status: models.StatusFound,
		Details: map[string]string{"account": "sudosoc", "followers": "1234", "verified": "yes"},
		Record: &models.Record{Platform: "Instagram", URL: "https://www.instagram.com/sudosoc/", Self: true, Bio: "DFIR",
			Usernames: []string{"instagram:sudosoc"}, Websites: []string{"https://sudosoc.com/"}}}
	res := ResolveFindings([]models.Finding{card, posts}, models.Target{Username: "sudosoc"}, nil)
	if len(res.Identities) != 1 {
		t.Fatalf("identities %d", len(res.Identities))
	}
	id := res.Identities[0]
	if len(id.Accounts) != 1 {
		t.Fatalf("accounts %+v", id.Accounts)
	}
	a := id.Accounts[0]
	if a.Platform != "Instagram" || a.Handle != "sudosoc" || a.Name != "" || a.Bio != "DFIR" || a.Photo == "" || !a.Verified || !a.Self {
		t.Errorf("%+v", a)
	}
	if a.Stats["followers"] != "1234" || a.Stats["following"] != "46" || a.Stats["posts"] != "0" {
		t.Errorf("the exact number must win over the rounded one: %v", a.Stats)
	}
	if len(a.Websites) != 1 || a.Websites[0] != "https://sudosoc.com/" || len(a.Readers) != 2 {
		t.Errorf("websites %v readers %v", a.Websites, a.Readers)
	}
	if len(id.Merges) != 1 || id.Merges[0].Code != "shared_key_same" || strings.Join(id.Merges[0].Args, "|") != "Instagram|Instagram|acct|instagram|sudosoc" {
		t.Errorf("merge code %+v", id.Merges)
	}
}

// A profile reader that only writes details (GitHub's public interface) still gives the account its numbers.
func TestStatsFromProfileDetails(t *testing.T) {
	gh := models.Finding{Module: "profiles", Source: "GitHub profile", Category: "profile", URL: "https://github.com/sudosoc", Status: models.StatusFound,
		Details: map[string]string{"handle": "sudosoc", "name": "Seif Ali", "public repos": "21", "followers": "5", "following": "7", "website": "https://sudosoc.com"}}
	res := ResolveFindings([]models.Finding{gh}, models.Target{Username: "sudosoc"}, nil)
	if len(res.Identities) != 1 || len(res.Identities[0].Accounts) != 1 {
		t.Fatalf("%+v", res.Identities)
	}
	a := res.Identities[0].Accounts[0]
	if a.Handle != "sudosoc" || a.Name != "Seif Ali" || a.Stats["repos"] != "21" || a.Stats["followers"] != "5" || a.Stats["following"] != "7" || len(a.Websites) != 1 {
		t.Errorf("%+v", a)
	}
}

// LinkedIn's headline, place, employers and schools are part of its account entry; a personal site is not an account.
func TestLinkedInAccountSummary(t *testing.T) {
	li := models.Finding{Module: "people", Source: "LinkedIn public profile", Category: "identity", URL: "https://www.linkedin.com/in/seif-ali/", Status: models.StatusFound,
		Record: &models.Record{Platform: "LinkedIn", URL: "https://www.linkedin.com/in/seif-ali/", Name: "Seif Ali", Headline: "SOC analyst", Location: "Cairo",
			Employers: []string{"Acme"}, Education: []string{"Some University"}, IDs: map[string]string{"linkedin": "seif-ali"}, Self: true}}
	site := models.Finding{Module: "domain", Source: "Personal site", Category: "identity", URL: "https://sudosoc.com/", Status: models.StatusFound,
		Record: &models.Record{Platform: "Website", URL: "https://sudosoc.com/", Name: "Seif Ali", Websites: []string{"https://www.linkedin.com/in/seif-ali"}}}
	res := ResolveFindings([]models.Finding{li, site}, models.Target{FullName: "Seif Ali"}, nil)
	var acc []models.AccountSummary
	for _, id := range res.Identities {
		acc = append(acc, id.Accounts...)
	}
	if len(acc) != 1 {
		t.Fatalf("%+v", acc)
	}
	a := acc[0]
	if a.Handle != "seif-ali" || a.Headline != "SOC analyst" || a.Location != "Cairo" || len(a.Employers) != 1 || len(a.Education) != 1 {
		t.Errorf("%+v", a)
	}
}

// Old saved cases have no accounts and no codes; new fields are left out of the JSON when empty, so both read the same.
func TestIdentityJSONStaysCompatible(t *testing.T) {
	old := `{"id":1,"label":"Unnamed profile","score":0.5,"records":[{"platform":"Instagram","source":"x"}],"merges":[{"a":0,"b":1,"kind":"identifier","strength":0.9,"reason":"r"}]}`
	var id models.Identity
	if err := json.Unmarshal([]byte(old), &id); err != nil || len(id.Accounts) != 0 || id.Merges[0].Code != "" {
		t.Fatalf("%v %+v", err, id)
	}
	b, _ := json.Marshal(models.Identity{ID: 1, Records: []models.RecordRef{}})
	for _, k := range []string{`"accounts"`, `"notes"`, `"stats"`} {
		if strings.Contains(string(b), k) {
			t.Errorf("%s must be omitted when empty: %s", k, b)
		}
	}
	rb, _ := json.Marshal(models.Record{Platform: "X"})
	if strings.Contains(string(rb), "stats") || strings.Contains(string(rb), "verified") || strings.Contains(string(rb), "private") {
		t.Errorf("record: %s", rb)
	}
}
