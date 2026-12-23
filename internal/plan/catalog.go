// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

// Group is the purpose a collector serves, in the order the new-investigation form and the capabilities page list them.
var Groups = []string{"Identity", "Accounts", "Code & developers", "Breaches & exposure", "Domains & infrastructure", "Images & places", "Posts", "Tools"}

// Entry is the human face of a collector: what to call it, where it belongs, which installed programs it needs and which
// key (if any) the operator can supply to widen it. Collectors added later fall back to "Tools" under their own name.
type Entry struct {
	Group  string
	Label  string
	Tools  []string // programs it runs (names as in package doctor); empty = none needed
	Key    string   // an optional, user-supplied API key that widens it; "" = none, and none is ever required
	Offers string   // short note on what the key adds
}

var catalog = map[string]Entry{
	"people":      {Group: "Identity", Label: "People records"},
	"mentions":    {Group: "Identity", Label: "News mentions"},
	"sanctions":   {Group: "Identity", Label: "Sanctions and watch lists"},
	"records":     {Group: "Identity", Label: "Official filings"},
	"bizreg":      {Group: "Identity", Label: "Company registers"},
	"company":     {Group: "Identity", Label: "Organisation pages"},
	"phone":       {Group: "Identity", Label: "Phone number check", Tools: []string{"phoneinfoga"}},
	"footprint":   {Group: "Identity", Label: "E-mail and phone footprint"},
	"keys":        {Group: "Identity", Label: "Published OpenPGP keys"},
	"keyed":       {Group: "Domains & infrastructure", Label: "Keyed services (Shodan, Censys, VirusTotal, Hunter, HIBP…)", Key: "needs key", Offers: "each service runs only when you save its key in Settings and switch it on"},
	"idproofs":    {Group: "Identity", Label: "Identity statements of a domain (WebFinger, NIP-05, Bluesky handle)"},
	"iddecode":    {Group: "Identity", Label: "Dates inside IDs and links"},
	"crypto":      {Group: "Identity", Label: "Wallet activity"},
	"ens":         {Group: "Identity", Label: "ENS names and Farcaster"},
	"social":      {Group: "Accounts", Label: "Username on thousands of sites"},
	"profiles":    {Group: "Accounts", Label: "Public profile APIs"},
	"profilecard": {Group: "Accounts", Label: "Profile pages as a visitor sees them"},
	"bskygraph":   {Group: "Accounts", Label: "Bluesky follow graph"},
	"activity":    {Group: "Accounts", Label: "Activity hours and time zone"},
	"devtrace":    {Group: "Code & developers", Label: "Developer traces and commit time zone"},
	"codesearch":  {Group: "Code & developers", Label: "Public code search"},
	"secretscan":  {Group: "Code & developers", Label: "Secrets left in own repositories", Tools: []string{"gitleaks", "git"}},
	"breach":      {Group: "Breaches & exposure", Label: "Known breaches", Key: "HIBP", Offers: "Have I Been Pwned: the full breach list for an address"},
	"ahmia":       {Group: "Breaches & exposure", Label: "Mentions in the onion-site index (Ahmia)"},
	"dorks":       {Group: "Breaches & exposure", Label: "Search-engine leads"},
	"domain":      {Group: "Domains & infrastructure", Label: "Domain, DNS and certificates", Tools: []string{"whois", "dig"}},
	"ip":          {Group: "Domains & infrastructure", Label: "IP address", Key: "SHODAN", Offers: "Shodan: full open-port and banner data"},
	"asn":         {Group: "Domains & infrastructure", Label: "Network (ASN)"},
	"sitefiles":   {Group: "Domains & infrastructure", Label: "Files a site publishes about itself"},
	"docmeta":     {Group: "Domains & infrastructure", Label: "Metadata in published documents", Tools: []string{"exiftool"}},
	"lookalike":   {Group: "Domains & infrastructure", Label: "Look-alike domains"},
	"webhistory":  {Group: "Domains & infrastructure", Label: "Web archive history"},
	"images":      {Group: "Images & places", Label: "Public pictures", Tools: []string{"exiftool", "tesseract"}},
	"contextual":  {Group: "Images & places", Label: "Nearby places and news"},
	"context":     {Group: "Images & places", Label: "Nearby places and news"},
	"uploads":     {Group: "Images & places", Label: "Files you add", Tools: []string{"exiftool", "tesseract", "ffmpeg"}},
	"syswrap":     {Group: "Tools", Label: "Installed OSINT tools", Tools: []string{"maigret", "sherlock", "holehe", "theHarvester", "subfinder", "whatweb", "amass", "dnsx", "httpx", "katana", "spiderfoot", "h8mail", "blackbird", "social-analyzer"}},
	"syswrapopt":  {Group: "Tools", Label: "Optional page-copying tools", Tools: []string{"socialscan", "linkook", "xtf", "yt-dlp", "gallery-dl"}},
}

func init() {
	for name, label := range map[string]string{
		"postsmastodon": "Mastodon and fediverse posts", "postsbluesky": "Bluesky posts", "postsgithub": "GitHub activity", "postsreddit": "Reddit posts",
		"postsinstagram": "Instagram posts", "poststelegram": "Telegram channel posts", "postshackernews": "Hacker News posts",
		"poststackoverflow": "Stack Overflow posts", "postslemmy": "Lemmy posts", "postswikipedia": "Wikipedia contributions",
		"postsyoutube": "YouTube channel feed", "postsmedium": "Medium posts", "postssubstack": "Substack posts",
		"postswordpress": "WordPress.com posts", "poststumblr": "Tumblr posts", "postsdevto": "DEV posts",
		"postsgitlab": "GitLab activity", "postscodeberg": "Codeberg activity", "postspinterest": "Pinterest pins", "postsvimeo": "Vimeo videos",
		"postsletterboxd": "Letterboxd diary", "postsblogger": "Blogger posts",
	} {
		e := Entry{Group: "Posts", Label: label}
		if name == "postsinstagram" {
			e.Tools = []string{"instaloader"}
		}
		catalog[name] = e
	}
}

// CatalogOf returns the human entry of a collector (a generic one for a collector added later).
func CatalogOf(name string) Entry {
	if e, ok := catalog[name]; ok {
		return e
	}
	return Entry{Group: "Tools", Label: name}
}
