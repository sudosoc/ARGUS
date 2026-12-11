// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func igSpec() spec {
	for _, s := range specs {
		if s.name == "Instagram" {
			return s
		}
	}
	panic("no Instagram spec")
}

// The card of an account with no display name and no bio, in the format Instagram serves to visitors: the numbers are read,
// the handle is never taken for a name, and the page is not mistaken for a sign-in wall.
func TestInstagramCardWithoutName(t *testing.T) {
	for _, title := range []string{"sudosoc • Instagram photos and videos", "(@sudosoc) • Instagram photos and videos", "sudosoc (@sudosoc) • Instagram photos and videos"} {
		doc := `<meta property="og:title" content="` + title + `" />
<meta property="og:description" content="12 Followers, 46 Following, 0 Posts - See Instagram photos and videos from sudosoc (@sudosoc)" />
<meta property="og:image" content="https://cdn.example/ig/sudosoc.jpg" />`
		sp := igSpec()
		c := tidy(parseInstagram(doc, "sudosoc"), sp)
		if c.Name != "" || c.Bio != "" || c.Numbers["followers"] != "12" || c.Numbers["following"] != "46" || c.Numbers["posts"] != "0" {
			t.Errorf("%q: %+v", title, c)
		}
		if c.empty() || isWall(sp, c, doc) {
			t.Errorf("%q: a card with numbers is a profile, not a wall", title)
		}
		f := build(models.Finding{Source: "Instagram profile card", URL: "https://www.instagram.com/sudosoc/", Details: map[string]string{}}, sp, "sudosoc", c)
		r := f.Record
		if r == nil || r.Name != "" || r.Stats["followers"] != "12" || r.Stats["following"] != "46" || r.Stats["posts"] != "0" {
			t.Errorf("%q: record %+v", title, r)
		}
	}
}

// A named account whose description carries the name and a quoted bio.
func TestInstagramCardNameFromDescription(t *testing.T) {
	doc := `<meta property="og:title" content="Instagram" />
<meta property="og:description" content="1.2K Followers, 46 Following, 3 Posts - Seif Ali (@sudosoc) on Instagram: &quot;DFIR &amp; SOC&quot;" />`
	c := tidy(parseInstagram(doc, "sudosoc"), igSpec())
	if c.Name != "Seif Ali" || c.Bio != "DFIR & SOC" || c.Numbers["followers"] != "1.2K" {
		t.Fatalf("%+v", c)
	}
	doc2 := `<meta property="og:description" content="12 Followers, 46 Following, 0 Posts - See Instagram photos and videos from Seif Ali (@sudosoc)" />`
	if c := parseInstagram(doc2, "sudosoc"); c.Name != "Seif Ali" {
		t.Fatalf("name from 'videos from': %+v", c)
	}
}

// The link the account sets on its profile is read from the data the page embeds, only next to the account's own username.
func TestInstagramExternalLink(t *testing.T) {
	doc := `<meta property="og:description" content="12 Followers, 46 Following, 0 Posts - See Instagram photos and videos from sudosoc (@sudosoc)" />
<script type="application/json">{"user":{"username":"sudosoc","biography":"","external_url":"https:\/\/sudosoc.com\/","bio_links":[{"title":"","url":"https:\/\/sudosoc.com\/","link_type":"external"}],"full_name":""}}</script>
<script type="application/json">{"suggested":{"username":"someoneelse","external_url":"https:\/\/other.example\/"}}</script>`
	c := parseInstagram(doc, "sudosoc")
	if len(c.Links) == 0 || c.Links[0] != "https://sudosoc.com/" {
		t.Fatalf("links %v", c.Links)
	}
	for _, l := range c.Links {
		if strings.Contains(l, "other.example") {
			t.Fatalf("a suggested account's link was taken: %v", c.Links)
		}
	}
	sp := igSpec()
	f := build(models.Finding{Source: "Instagram profile card", URL: "https://www.instagram.com/sudosoc/", Details: map[string]string{}}, sp, "sudosoc", tidy(c, sp))
	if f.Record == nil || len(f.Record.Websites) != 1 || f.Record.Websites[0] != "https://sudosoc.com/" || !strings.Contains(f.Details["links"], "sudosoc.com") {
		t.Fatalf("the external link must be a website of the record and a listed link: %+v %v", f.Record, f.Details)
	}
	var url bool
	for _, e := range f.Entities {
		url = url || (e.Type == models.EntURL && e.Value == "https://sudosoc.com/")
	}
	if !url {
		t.Error("the external link must be handed on as a lead")
	}
}

// Every platform parser that reads numbers hands them to the record under stable keys, with the verified and private marks.
func TestCardNumbersBecomeRecordStats(t *testing.T) {
	doc := `<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">{"__DEFAULT_SCOPE__":{"webapp.user-detail":{"userInfo":{"user":{"uniqueId":"lhassan","nickname":"Layla","verified":true,"privateAccount":true},"stats":{"followerCount":9100,"followingCount":12,"heartCount":50000,"videoCount":33}}}}}</script>`
	var sp spec
	for _, s := range specs {
		if s.name == "TikTok" {
			sp = s
		}
	}
	f := build(models.Finding{Source: "TikTok profile card", URL: "https://www.tiktok.com/@lhassan", Details: map[string]string{}}, sp, "lhassan", tidy(parseTikTok(doc, "lhassan"), sp))
	r := f.Record
	if r == nil || r.Stats["followers"] != "9100" || r.Stats["following"] != "12" || r.Stats["likes"] != "50000" || r.Stats["videos"] != "33" || !r.Verified || !r.Private {
		t.Fatalf("%+v", r)
	}
	yt := `<meta property="og:title" content="Layla - YouTube">"subscriberCountText":{"simpleText":"1.5K subscribers"}"videosCountText":{"runs":[],"simpleText":"40 videos"}`
	for _, s := range specs {
		if s.name == "YouTube" {
			sp = s
		}
	}
	f = build(models.Finding{Source: "YouTube profile card", URL: "https://www.youtube.com/@lhassan", Details: map[string]string{}}, sp, "lhassan", tidy(parseYouTube(yt, "lhassan"), sp))
	if f.Record.Stats["subscribers"] != "1.5K" || f.Record.Stats["videos"] != "40 videos" {
		t.Fatalf("youtube %+v", f.Record.Stats)
	}
}
