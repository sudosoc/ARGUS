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
