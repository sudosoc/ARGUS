// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package siteid

import "strings"

// platforms are hosts where many people keep a page: a link to one names an account there, never a domain the person owns.
var platforms = []string{
	"twitter.com", "x.com", "github.com", "gitlab.com", "gitee.com", "codeberg.org", "bitbucket.org", "linkedin.com", "facebook.com", "fb.com",
	"instagram.com", "threads.net", "threads.com", "youtube.com", "youtu.be", "t.me", "telegram.me", "reddit.com", "medium.com", "keybase.io",
	"tiktok.com", "pinterest.com", "snapchat.com", "twitch.tv", "soundcloud.com", "spotify.com", "vimeo.com", "steamcommunity.com", "vk.com",
	"mastodon.social", "bsky.app", "farcaster.xyz", "dev.to", "orcid.org", "wikipedia.org", "wikidata.org", "stackoverflow.com", "stackexchange.com",
	"google.com", "goo.gl", "bing.com", "duckduckgo.com", "brave.com", "archive.org", "gravatar.com", "linktr.ee", "beacons.ai", "about.me", "bio.link",
	"paypal.me", "paypal.com", "ko-fi.com", "buymeacoffee.com", "patreon.com", "discord.com", "discord.gg", "wordpress.com", "blogspot.com", "tumblr.com",
	"substack.com", "npmjs.com", "pypi.org", "behance.net", "dribbble.com", "wa.me", "whatsapp.com", "bit.ly", "tinyurl.com", "t.co",
}

// Platform reports whether a host is, or sits under, a shared platform, a link page, a shortener or a search engine.
func Platform(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	for _, p := range platforms {
		if host == p || strings.HasSuffix(host, "."+p) {
			return true
		}
	}
	return false
}
