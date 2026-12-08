// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pagecheck

import (
	"os"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The fixtures are small pages shaped like the ones a real run served (a sign-up page answering a profile address with
// 200, a landing page, a parked page …); no network is used.
func TestPageRejectsGenericPages(t *testing.T) {
	cases := []struct {
		file, site string
		want       Reason
	}{
		{"replit_signup.html", "Replit", Signup},
		{"bandcamp_signup.html", "Bandcamp", Signup},
		{"taplink_landing.html", "Taplink", Landing},
		{"login_page.html", "Example", Login},
		{"soft404.html", "Example", Missing},
		{"parked.html", "Example", Parked},
		{"challenge.html", "Example", Wall},
		{"profile_ok.html", "Example", OK},
	}
	for _, c := range cases {
		if got := Page(fixture(t, c.file), c.site); got != c.want {
			t.Errorf("%s: got %q, want %q", c.file, got, c.want)
		}
	}
}

func TestPersonName(t *testing.T) {
	for _, bad := range []string{"Sign Up", "Signup", "Log in", "Login", "Register", "Home", "Taplink - landing page that drives your sales on Instagram", "404 Not Found", "User not found", "Just a moment...", "Twitch", ""} {
		if PersonName(bad, "Twitch") {
			t.Errorf("%q must not be a person name", bad)
		}
	}
	for _, ok := range []string{"Layla Hassan", "Seif", "Jean-Luc Picard", "محمد علي", "Ann O'Neil"} {
		if !PersonName(ok, "Twitch") {
			t.Errorf("%q should be accepted", ok)
		}
	}
}

func TestBrand(t *testing.T) {
	brand := []string{
		"https://static-cdn.jtvnw.net/ttv-static/metadata/twitch_logo3.jpg",
		"https://replit.com/public/images/logo-og.png",
		"https://taplink.cc/assets/img/og-share.png",
		"https://example.com/static/img/hero.jpg",
	}
	for _, u := range brand {
		if !Brand(u, "https://example.com/p/x") {
			t.Errorf("%s is the site's own artwork", u)
		}
	}
	for _, u := range []string{"https://cdn.example.com/avatars/u/12345.jpg", "https://example.com/static/avatars/9.jpg", "https://pbs.twimg.com/profile_images/1/me.jpg"} {
		if Brand(u, "https://example.com/p/x") {
			t.Errorf("%s may be a person's picture", u)
		}
	}
}

// Titles seen in a real run that were recorded as people's names.
func TestNameFromTitleTemplates(t *testing.T) {
	cases := []struct{ name, site, want string }{
		{"About - Linktree", "Linktree", ""},
		{"About - The Internet i...", "Internet Archive", ""},
		{"Instagram at Taplink", "Taplink", ""},
		{"telegram on DeviantArt", "DeviantArt", ""},
		{"Instagram's profile", "Instagram", ""},
		{"@instagram | Make a pa...", "Linktree", ""},
		{"linktree's Campsite.bio", "Campsite.bio", ""},
		{"The Best Linktree Alte...", "Linktree", ""},
		{"Support Telegram Blog", "Telegram", ""},
		{"sudosoc", "GitHub", ""},
		// real names, with or without the site's template
		{"Jane Roe", "Medium", "Jane Roe"},
		{"Jane Roe | Medium", "Medium", "Jane Roe"},
		{"Jane Roe on DeviantArt", "DeviantArt", "Jane Roe"},
		{"Jane Roe at Taplink", "Taplink", "Jane Roe"},
		{"Jane Roe's profile", "Instagram", "Jane Roe"},
		{"Jane Roe (@jane) • Instagram", "Instagram", "Jane Roe"},
		{"Profile of Jane Roe", "GitHub", "Jane Roe"},
		{"Seif Alsayed", "GitHub", "Seif Alsayed"},
		{"Seif", "GitHub", "Seif"},
	}
	for _, c := range cases {
		if got := NameFor(c.name, c.site); got != c.want {
			t.Errorf("NameFor(%q, %q) = %q, want %q", c.name, c.site, got, c.want)
		}
	}
	if NameFor("Sudosoc", "GitHub", "sudosoc") != "" {
		t.Error("the handle itself is never a name")
	}
}

func TestStructuredNameKeepsShortAndLowercaseNames(t *testing.T) {
	keep := []string{"Seif", "seif", "Ali", "Layla Hassan", "Jo", "O'Neil"}
	for _, n := range keep {
		if got := StructuredName(n, "GitHub", "sudosoc"); got != n {
			t.Errorf("StructuredName(%q) = %q, want it kept", n, got)
		}
	}
	drop := []string{"", "sudosoc", "@sudosoc", "GitHub", "Sign Up"}
	for _, n := range drop {
		if got := StructuredName(n, "GitHub", "sudosoc"); got != "" {
			t.Errorf("StructuredName(%q) = %q, want none", n, got)
		}
	}
	if got := StructuredName("Seif - GitHub", "GitHub", "sudosoc"); got != "Seif" {
		t.Errorf("a passed-through title template should reduce to the name, got %q", got)
	}
	// the strict gate for page titles is unchanged
	if got := NameFor("seif", "GitHub", "sudosoc"); got != "" {
		t.Errorf("NameFor on a lower-case single word = %q, want none", got)
	}
}

func TestBrandImageByProperties(t *testing.T) {
	if BrandImage("https://unavatar.io/twitch/x", false, 262, 200, "", 1) == "" {
		t.Error("a landscape picture served as an avatar is artwork")
	}
	if BrandImage("https://unavatar.io/github/x", false, 460, 460, "", 1) != "" {
		t.Error("a square avatar was flagged")
	}
	if BrandImage("https://static.example/p/1234.png", true, 262, 200, "", 1) == "" {
		t.Error("a non-portrait picture from an avatar collector must be judged by its shape, whatever its address")
	}
	if BrandImage("https://example.org/holiday.jpg", false, 1600, 900, "", 1) != "" {
		t.Error("a landscape photograph that is not an avatar address was flagged")
	}
	if BrandImage("https://x.test/avatar1", false, 100, 100, "", 3) == "" {
		t.Error("the same picture for three accounts is a shared default")
	}
	AddBrandHashes("0123456789abcdef")
	if BrandImage("https://x.test/p", false, 100, 100, "0123456789abcdee", 1) == "" {
		t.Error("a hash within 4 bits of a known brand picture must match")
	}
}
