// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package account

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/models"
)

var socialHosts = []string{"instagram.com", "facebook.com", "fb.com", "twitter.com", "x.com", "tiktok.com", "youtube.com", "youtu.be", "t.me", "telegram.me",
	"linkedin.com", "github.com", "gitlab.com", "threads.net", "snapchat.com", "pinterest.com", "twitch.tv", "reddit.com", "medium.com", "tumblr.com",
	"soundcloud.com", "spotify.com", "vk.com", "discord.gg", "discord.com", "mastodon.social", "bsky.app", "wa.me", "behance.net", "dribbble.com", "flickr.com", "vimeo.com", "keybase.io"}

var linkPages = []string{"linktr.ee", "bio.link", "beacons.ai", "about.me", "lnk.bio", "solo.to", "taplink.cc", "campsite.bio", "carrd.co", "linkin.bio"}

var stores = []string{"gumroad.com", "patreon.com", "ko-fi.com", "buymeacoffee.com", "etsy.com", "shopify.com", "amazon.com", "paypal.me", "cash.app", "onlyfans.com"}

var shorteners = []string{"bit.ly", "t.co", "tinyurl.com", "goo.gl", "ow.ly", "lnkd.in", "buff.ly", "is.gd", "cutt.ly", "rebrand.ly", "shorturl.at", "t.ly", "rb.gy", "bit.do", "tiny.cc", "s.id", "fb.me"}

var bigSites = []string{"wikipedia.org", "google.com", "apple.com", "microsoft.com", "wikimedia.org", "archive.org", "w3.org", "schema.org"}

func hostIn(h string, list []string) bool {
	for _, s := range list {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}

// Host returns the lower-case host of an address without "www.".
func Host(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
}

// LinkKind classifies an address: social, link page, shortener, store, a big public site, or the person's own site.
func LinkKind(u string) string {
	h := Host(u)
	switch {
	case h == "":
		return "other"
	case hostIn(h, shorteners):
		return "shortener"
	case hostIn(h, linkPages):
		return "link-page"
	case hostIn(h, socialHosts):
		return "social"
	case hostIn(h, stores):
		return "store"
	case hostIn(h, bigSites):
		return "other"
	}
	return "own-site"
}

// bioHandle finds "ig: name", "snap - name", "telegram @name"… in a bio.
var bioHandle = regexp.MustCompile(`(?i)\b(ig|insta|instagram|twitter|tw|x|tiktok|tt|snap|snapchat|telegram|tg|github|gh|youtube|yt|fb|facebook|threads|twitch|reddit)\b\s*(?:[:=\-–—]\s*@?|@)([A-Za-z0-9._-]{3,30})`)

var platformOfWord = map[string]string{"ig": "instagram", "insta": "instagram", "instagram": "instagram", "twitter": "twitter", "tw": "twitter", "x": "twitter", "tiktok": "tiktok", "tt": "tiktok",
	"snap": "snapchat", "snapchat": "snapchat", "telegram": "telegram", "tg": "telegram", "github": "github", "gh": "github", "youtube": "youtube", "yt": "youtube",
	"fb": "facebook", "facebook": "facebook", "threads": "threads", "twitch": "twitch", "reddit": "reddit"}

// plainURL finds addresses written as text (bios are not HTML): with a scheme, or bare on a well-known social site.
var plainURL = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.|m\.)?(?:instagram\.com|github\.com|gitlab\.com|twitter\.com|x\.com|tiktok\.com|youtube\.com|facebook\.com|t\.me|linkedin\.com|threads\.net|twitch\.tv|reddit\.com|bsky\.app|snapchat\.com)/[^\s<>"'),;|]+|https?://[^\s<>"'),;|]+`)

// ClaimedFromText returns the accounts a bio names, by address or by "ig: name".
func ClaimedFromText(bio string) []models.Claimed {
	var out []models.Claimed
	links := extract.Links(bio, "")
	for _, u := range plainURL.FindAllString(bio, -1) {
		u = strings.TrimRight(u, ".!?:")
		if !strings.Contains(u, "://") {
			u = "https://" + u
		}
		links = append(links, u)
	}
	for _, p := range extract.Social(links) {
		out = append(out, models.Claimed{Platform: p.Platform, Handle: strings.ToLower(p.Handle), URL: p.URL, Via: "an address in the bio"})
	}
	for _, loc := range bioHandle.FindAllStringSubmatchIndex(bio, -1) {
		m := []string{bio[loc[0]:loc[1]], bio[loc[2]:loc[3]], bio[loc[4]:loc[5]]}
		if strings.EqualFold(m[1], "x") && !atListStart(bio[:loc[0]]) {
			continue // "x" is an ordinary word: a platform only at the start of the bio or after a separator
		}
		plat := platformOfWord[strings.ToLower(m[1])]
		h := strings.ToLower(strings.TrimRight(m[2], "._-"))
		if plat == "" || len(h) < 3 || strings.Contains(h, ".com") {
			continue
		}
		// words that follow a platform name in ordinary sentences ("x marks…", "on instagram and…")
		switch h {
		case "and", "the", "for", "with", "just", "also", "here", "link", "page", "account", "profile", "official", "dm", "me", "my":
			continue
		}
		out = append(out, models.Claimed{Platform: plat, Handle: h, Via: "text in the bio"})
	}
	return out
}

// atListStart reports whether the text before a word is empty or ends with a list separator.
func atListStart(before string) bool {
	b := strings.TrimRight(before, " \t")
	if b == "" {
		return true
	}
	r := []rune(b)
	switch r[len(r)-1] {
	case '|', ',', '\n', ';', '•', '·':
		return true
	}
	return false
}
