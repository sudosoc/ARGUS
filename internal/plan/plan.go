// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package plan describes, before anything runs, what a collection would gather: which collectors
// the question needs, which of the supplied details each would use, and where those details would
// be sent. It backs the "what will be collected" step that precedes every investigation, so the
// tool gathers the least that answers the question and the operator sees it first.
package plan

import (
	"sort"
	"strings"
)

// Goal is the question an investigation answers. It picks the smallest sensible set of collectors.
type Goal struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Question string   `json:"question"`
	Modules  []string `json:"-"` // nil means every applicable collector
}

// Collectors that only ever work on something the operator supplied explicitly (a file, pasted links, a
// wallet, a place or period). They stay in every goal because they cannot reach for anything else.
var explicitOnly = []string{"uploads", "iddecode", "crypto", "ens", "context"}

// Goals in display order. The first is the default.
var Goals = []Goal{
	{ID: "identify", Label: "Identify who this is", Question: "Which public accounts and details belong to this person?",
		Modules: append([]string{"social", "profiles", "profilecard", "people", "images", "activity", "devtrace", "keys", "idproofs", "bskygraph", "footprint", "phone"}, explicitOnly...)},
	{ID: "verify", Label: "Check a claimed identity", Question: "Is this person who they say they are, and is anything against them?",
		Modules: append([]string{"people", "profiles", "profilecard", "social", "records", "sanctions", "mentions", "bizreg", "company", "devtrace", "keys", "idproofs"}, explicitOnly...)},
	{ID: "exposure", Label: "See what is exposed", Question: "What can anyone find about this account, address or number?",
		Modules: append([]string{"social", "profiles", "profilecard", "footprint", "phone", "breach", "images", "keys", "idproofs", "devtrace", "codesearch", "mentions", "ahmia", "activity", "keyed"}, explicitOnly...)},
	{ID: "infrastructure", Label: "Investigate a domain, IP or company", Question: "Who runs this site, network or organisation, and what is exposed?",
		Modules: append([]string{"domain", "ip", "asn", "keyed", "sitefiles", "docmeta", "lookalike", "webhistory", "company", "bizreg", "records", "syswrap", "dorks"}, explicitOnly...)},
	{ID: "everything", Label: "Everything available", Question: "Run every collector that applies to what I entered (slowest, sends the most).", Modules: nil},
}

// GoalByID returns the goal, or the default when the id is unknown or empty.
func GoalByID(id string) Goal {
	for _, g := range Goals {
		if g.ID == id {
			return g
		}
	}
	return Goals[0]
}

// Includes reports whether the goal wants the collector.
func (g Goal) Includes(name string) bool {
	if g.Modules == nil {
		return true
	}
	for _, m := range g.Modules {
		if m == name {
			return true
		}
	}
	return false
}

// Meta says what one collector does with the supplied details.
type Meta struct {
	Question string   // what it is for, in plain words
	Uses     []string // which supplied details it reads
	SendsTo  string   // who receives them; empty when nothing leaves this machine
	Weight   string   // light | medium | heavy: how many requests it makes
}

var meta = map[string]Meta{
	"social":      {"Which sites have an account with this username", []string{"username"}, "each site that is probed, one request per site", "heavy"},
	"profilecard": {"The public profile page of this username on each big network, as a visitor sees it", []string{"username"}, "one page from each of about 40 sites (Instagram, Facebook, Threads, TikTok, YouTube, Telegram, Steam, Linktree, Tumblr, Behance, Vimeo, Spotify and more), then one page for each account the username scan found, and the personal site a bio links to (no sign-in)", "medium"},
	"profiles":    {"What the public profile of this username says", []string{"username"}, "GitHub (including the networks its owner linked), GitLab, Keybase, npm, Mastodon, Stack Overflow, Wikimedia (all wikis of one username), Mozilla add-ons, Open VSX, WordPress.org, Arch AUR, OpenStreetMap (edit history of the name) and similar public APIs", "medium"},
	"people":      {"Public profiles and records for this name", []string{"name", "username", "email", "location", "company"}, "LinkedIn public view, ORCID, Wikidata, OpenAlex, DBLP, Open Library, Semantic Scholar, Zenodo, GitHub", "medium"},
	"images":      {"Public pictures of the subject", []string{"name", "username"}, "avatar hosts and web image search", "medium"},
	"activity":    {"When this username is active (time zone)", []string{"username"}, "GitHub, Hacker News, Reddit, Wikipedia, Bluesky, Mastodon, Lichess public activity", "medium"},
	"devtrace":    {"Developer traces of this username or address", []string{"username", "email"}, "GitHub, package registries, public keyservers and the Software Heritage archive (archive.softwareheritage.org: repositories of this account name, metadata only), then each account a GitHub key's Keyoxide claims name, to check it shows the key back", "medium"},
	"keys":        {"A published OpenPGP key and the Keyoxide identity claims it carries", []string{"email", "username"}, "public keyservers and the address's own domain, then each account or domain a key's Keyoxide claims name, to check it shows the key back (public pages, public APIs and DNS only)", "light"},
	"idproofs":    {"Identity statements the address's own domain publishes (WebFinger, Nostr NIP-05, Bluesky handle proof) and a Libravatar avatar", []string{"email", "username"}, "two well-known files on the address's own domain (not free mail providers), a Bluesky handle proof for a typed domain or domain-like handle (a DNS TXT lookup through dns.google, one web file, and public.api.bsky.app), and Libravatar (the SHA-256 of the address)", "light"},
	"keyed":       {"Extra detail from services you hold a key for (needs key)", []string{"ip", "domain", "email", "company", "name"}, "only the services whose key you saved in Settings and switched on: Shodan, Censys, SecurityTrails, VirusTotal, Hunter, Have I Been Pwned, GreyNoise, Companies House, OpenCorporates", "light"},
	"bskygraph":   {"Who a Bluesky account follows and is followed by", []string{"username"}, "the public Bluesky API", "light"},
	"footprint":   {"Whether this address or number has a public footprint", []string{"email", "phone"}, "DNS, Gravatar and web search", "light"},
	"phone":       {"Number validity, country and carrier type", []string{"phone"}, "", "light"},
	"breach":      {"Known breaches that include this address (names only)", []string{"email"}, "a public breach index", "light"},
	"codesearch":  {"Public code that contains this address or domain", []string{"username", "email", "domain"}, "public code search", "medium"},
	"mentions":    {"News and press that name the person", []string{"name"}, "public news search", "medium"},
	"records":     {"Official filings and scan history", []string{"name", "domain", "ip"}, "SEC EDGAR and urlscan.io", "light"},
	"sanctions":   {"Whether the name appears on sanctions lists", []string{"name", "company"}, "downloads the public OFAC, UN, EU and UK lists and compares them here", "light"},
	"bizreg":      {"Official company registers", []string{"company"}, "open company registers (France, Norway)", "light"},
	"company":     {"An organisation's sites and public pages", []string{"company"}, "Wikipedia, Wikidata, GitHub and PeeringDB (the company name is sent to its public network search)", "light"},
	"domain":      {"Who runs this domain and what is public", []string{"domain"}, "DNS (mail policy and service records too), a public DNS-over-HTTPS resolver for CAA, RDAP, certificate logs (crt.sh: the domain, then the organisation name of an organisation-validated certificate), the site itself (its favicon is hashed, plus its manifest, crossdomain.xml and sitemap), HackerTarget's public analytics lookup (only the tracking IDs found on the site are sent, never the typed name; other sites' home pages are then read to check them), Microsoft's public sign-in discovery (only the domain, and only when its mail is on Microsoft 365; no account is tested) and web archives", "heavy"},
	"ip":          {"Network owner, location and exposure of this IP", []string{"ip"}, "RDAP, geolocation and passive scan data", "medium"},
	"asn":         {"Owner and peers of this network", []string{"asn"}, "RDAP, RIPEstat routing data and PeeringDB", "light"},
	"sitefiles":   {"People a site publishes about itself", []string{"domain"}, "the site itself: about ten standard files, including ads.txt and the /.well-known/ app-link and handle files; one public Bluesky profile read when it names an account", "light"},
	"docmeta":     {"Author and software hidden in published documents", []string{"domain"}, "the site itself", "medium"},
	"lookalike":   {"Look-alike domains that exist", []string{"domain"}, "DNS", "heavy"},
	"webhistory":  {"Old versions, removed pages and tracking IDs of a site", []string{"domain"}, "the Internet Archive and the Common Crawl index", "medium"},
	"dorks":       {"What search engines show for these details", []string{"name", "email", "username", "phone", "domain"}, "web search engines", "medium"},
	"syswrap":     {"Output of external tools you have installed", []string{"domain", "username"}, "whatever the installed tools contact", "medium"},
	"secretscan":  {"Check the typed GitHub user's own public repositories for passwords and keys published by mistake", []string{"username"}, "github.com (a shallow clone of at most 5 of their repositories, scanned locally with gitleaks; secrets are redacted and never stored)", "heavy"},
	"syswrapopt":  {"Copy public page details with socialscan, linkook, xtf, yt-dlp and gallery-dl (optional tools you have installed)", []string{"username", "email"}, "sign-up pages (socialscan), many sites linkook visits, the FxTwitter mirror (xtf), YouTube and Flickr/Imgur/Tumblr pages: whatever the installed tools contact", "medium"},
	"uploads":     {"Metadata and text inside files you added", []string{"files"}, "", "light"},
	"iddecode":    {"When a pasted link or ID was created", []string{"notes"}, "", "light"},
	"crypto":      {"Activity of a wallet address", []string{"wallet"}, "public blockchain explorers and ENS", "light"},
	"ahmia":       {"Mentions of the username, e-mail or domain in the public index of .onion sites", []string{"username", "email", "domain"}, "Ahmia's search page on the normal web (no Tor, no .onion page is opened)", "light"},
	"ens":         {"ENS name and text records of a wallet or .eth name, and its Farcaster account", []string{"wallet", "username"}, "a public Ethereum node and a public Farcaster hub", "light"},
	"context":     {"Nearby places and news for a place and period", []string{"coords", "period"}, "map tiles, geo search and news archives", "medium"},
}

func init() {
	for name, what := range map[string]string{
		"postsmastodon": "Mastodon", "postsbluesky": "Bluesky", "postsgithub": "GitHub", "postsreddit": "Reddit", "postsinstagram": "Instagram", "poststelegram": "Telegram",
		"postshackernews": "Hacker News", "poststackoverflow": "Stack Overflow", "postslemmy": "Lemmy", "postswikipedia": "Wikipedia", "postsyoutube": "YouTube",
		"postsmedium": "Medium", "postssubstack": "Substack", "postswordpress": "WordPress.com", "poststumblr": "Tumblr", "postsdevto": "DEV",
		"postsgitlab": "GitLab", "postscodeberg": "Codeberg", "postspinterest": "Pinterest", "postsvimeo": "Vimeo", "postsletterboxd": "Letterboxd", "postsblogger": "Blogger",
	} {
		meta[name] = Meta{Question: "Copy the public " + what + " posts of the username you typed", Uses: []string{"username"},
			SendsTo: map[string]string{
				"Mastodon": "the Mastodon servers' public API (no sign-in)", "Bluesky": "the public Bluesky API (no sign-in)",
				"GitHub": "the public GitHub API (no sign-in)", "Reddit": "Reddit's public JSON pages (no sign-in; often refused)",
				"Instagram": "Instagram's public pages through Instaloader (no sign-in; often refused)", "Telegram": "the channel's public web preview, t.me/s/name (no account)",
				"Hacker News": "hn.algolia.com, the public search index (no sign-in)", "Stack Overflow": "the public Stack Exchange API (no sign-in)",
				"Lemmy": "the Lemmy server named in the handle (public API)", "Wikipedia": "the public Wikipedia API", "YouTube": "the channel's public RSS feed (no sign-in)",
				"Medium": "Medium's public RSS feed", "Substack": "the newsletter's public RSS feed", "WordPress.com": "the blog's public RSS feed", "Tumblr": "the blog's public RSS feed", "DEV": "dev.to's public RSS feed",
				"GitLab": "gitlab.com's public Atom feed of the account", "Codeberg": "codeberg.org's public RSS feed of the account", "Pinterest": "Pinterest's public RSS feed of the account",
				"Vimeo": "Vimeo's public RSS feed of the account's videos", "Letterboxd": "Letterboxd's public RSS feed of the account", "Blogger": "the blog's public Blogger feed"}[what],
			Weight: "light"}
	}
	// The Mastodon collector also reads other fediverse servers (Pixelfed, PeerTube, Misskey…) through their ActivityPub outbox.
	meta["postsmastodon"] = Meta{Question: "Copy the public Mastodon and fediverse posts of the username you typed", Uses: []string{"username"},
		SendsTo: "the Mastodon servers' public API, and for a name@server that does not answer it, that server's WebFinger, NodeInfo and public ActivityPub outbox (unsigned requests only, no sign-in)", Weight: "light"}
}

// IsOptional reports whether a collector is opt-in: it copies content, so it is never proposed and runs only when ticked.
func IsOptional(name string) bool {
	switch name {
	case "syswrapopt", "secretscan":
		return true
	}
	return strings.HasPrefix(name, "posts")
}

// Of returns what is known about a collector (a generic entry for one added later).
func Of(name string) Meta {
	if m, ok := meta[name]; ok {
		return m
	}
	return Meta{Question: "Runs on the details you entered", SendsTo: "the services it queries", Weight: "medium"}
}

// Names lists the collectors that have a description here, sorted.
func Names() []string {
	out := make([]string, 0, len(meta))
	for k := range meta {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
