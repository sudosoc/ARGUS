// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package profilecard reads the public profile page of an account the way a visitor who is not signed in sees it:
// name, bio, profile picture, the numbers the page shows (followers, following, posts), the link in the bio and every
// address the page declares as the person's own (rel="me", the links on a link-in-bio page).
//
// It is built into ARGUS, with no external program, and works only from what the page serves to anyone. Most large
// networks answer a visitor with a sign-in page for part or all of that; then nothing is read, the account is not
// reported as missing (it may exist), and the gap is recorded so a manual lead is shown instead. It never signs in, uses a
// cookie, a token or a private interface, and asks each place for one page per username the operator typed.
package profilecard

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/scanner"
)

// card is what one page tells about one account.
type card struct {
	Name, Handle, Bio, Photo string
	Numbers                  map[string]string // followers, following, posts, likes, subscribers…
	Links                    []string          // addresses the page or the bio declares
	Verified, Private        bool
	Extra                    map[string]string
	Created                  string // when the account was made, as YYYY-MM-DD, when the page says
}

func (c card) empty() bool {
	return c.Name == "" && c.Bio == "" && c.Photo == "" && len(c.Numbers) == 0 && len(c.Links) == 0
}

// spec describes one place.
type spec struct {
	name   string
	url    func(handle string) string
	valid  *regexp.Regexp
	parse  func(doc, handle string) card
	suffix []string // trailing text removed from titles ("- Twitch")
	// wall lists page titles that mean "sign in to see this".
	wall []string
}

var (
	reHandle  = regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`)
	reDigits  = regexp.MustCompile(`[\d.,]+\s*[KMBkmb]?`)
	reIGStats = regexp.MustCompile(`(?i)([\d.,]+\s*[KMB]?)\s+Followers?,\s*([\d.,]+\s*[KMB]?)\s+Following,\s*([\d.,]+\s*[KMB]?)\s+Posts?`)
	reIGBio   = regexp.MustCompile(`(?is)on Instagram:\s*["“](.*)["”]\s*$`)
	reThreads = regexp.MustCompile(`(?i)^([\d.,]+\s*[KMB]?)\s+Followers?`)
)

var specs = []spec{
	{name: "Instagram", url: func(h string) string { return "https://www.instagram.com/" + h + "/" }, valid: regexp.MustCompile(`^[A-Za-z0-9._]{1,30}$`),
		parse: parseInstagram, wall: []string{"instagram", "login • instagram", "log in • instagram"}},
	{name: "Facebook", url: func(h string) string { return "https://www.facebook.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9.]{5,50}$`),
		parse: parseOG, suffix: []string{"| Facebook", "- Facebook"}, wall: []string{"facebook", "log in to facebook", "facebook – log in or sign up", "facebook - log in or sign up", "log into facebook"}},
	{name: "Threads", url: func(h string) string { return "https://www.threads.net/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._]{1,30}$`),
		parse: parseThreads, wall: []string{"threads", "login • threads"}},
	{name: "TikTok", url: func(h string) string { return "https://www.tiktok.com/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._]{2,24}$`),
		parse: parseTikTok, wall: []string{"tiktok", "log in | tiktok", "tiktok - make your day"}},
	{name: "YouTube", url: func(h string) string { return "https://www.youtube.com/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{3,30}$`),
		parse: parseYouTube, suffix: []string{"- YouTube"}, wall: []string{"youtube"}},
	{name: "Twitch", url: func(h string) string { return "https://www.twitch.tv/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_]{3,25}$`),
		parse: parseOG, suffix: []string{"- Twitch"}, wall: []string{"twitch"}},
	{name: "Telegram", url: func(h string) string { return "https://t.me/" + h }, valid: regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`),
		parse: parseTelegram, wall: []string{"telegram"}},
	{name: "Snapchat", url: func(h string) string { return "https://www.snapchat.com/add/" + h }, valid: regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{2,14}$`),
		parse: parseOG, suffix: []string{"on Snapchat", "| Snapchat"}, wall: []string{"snapchat"}},
	{name: "Pinterest", url: func(h string) string { return "https://www.pinterest.com/" + h + "/" }, valid: regexp.MustCompile(`^[A-Za-z0-9_]{3,30}$`),
		parse: parseOG, suffix: []string{"| Pinterest", "on Pinterest", "- Pinterest"}, wall: []string{"pinterest", "pinterest login"}},
	{name: "SoundCloud", url: func(h string) string { return "https://soundcloud.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{3,40}$`),
		parse: parseOG, suffix: []string{"| Free Listening on SoundCloud", "on SoundCloud"}, wall: []string{"soundcloud"}},
	{name: "Medium", url: func(h string) string { return "https://medium.com/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`),
		parse: parseOG, suffix: []string{"– Medium", "- Medium"}, wall: []string{"medium"}},
	{name: "Steam", url: func(h string) string { return "https://steamcommunity.com/id/" + h + "/?xml=1" }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`),
		parse: parseSteam},
	{name: "Linktree", url: func(h string) string { return "https://linktr.ee/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`),
		parse: parseLinkPage, suffix: []string{"| Linktree"}, wall: []string{"linktree"}},
	{name: "Carrd", url: func(h string) string { return "https://" + h + ".carrd.co/" }, valid: regexp.MustCompile(`^[a-z0-9-]{3,40}$`),
		parse: parseLinkPage, wall: []string{}},
	{name: "Tumblr", url: func(h string) string { return "https://" + h + ".tumblr.com/" }, valid: regexp.MustCompile(`^[A-Za-z0-9-]{2,32}$`), parse: parseOG, suffix: []string{"- Tumblr", "| Tumblr"}, wall: []string{"tumblr"}},
	{name: "Substack", url: func(h string) string { return "https://" + h + ".substack.com/about" }, valid: regexp.MustCompile(`^[A-Za-z0-9-]{2,40}$`), parse: parseOG, suffix: []string{"| Substack", "- Substack"}, wall: []string{"substack"}},
	{name: "Bandcamp", url: func(h string) string { return "https://" + h + ".bandcamp.com/" }, valid: regexp.MustCompile(`^[A-Za-z0-9-]{2,40}$`), parse: parseOG, wall: []string{"bandcamp"}},
	{name: "Gumroad", url: func(h string) string { return "https://" + h + ".gumroad.com/" }, valid: regexp.MustCompile(`^[A-Za-z0-9-]{2,40}$`), parse: parseOG, wall: []string{"gumroad"}},
	{name: "Behance", url: func(h string) string { return "https://www.behance.net/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"on Behance", "- Behance"}, wall: []string{"behance"}},
	{name: "Dribbble", url: func(h string) string { return "https://dribbble.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Dribbble", "- Dribbble"}, wall: []string{"dribbble"}},
	{name: "Vimeo", url: func(h string) string { return "https://vimeo.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"on Vimeo", "- Vimeo"}, wall: []string{"vimeo"}},
	{name: "DeviantArt", url: func(h string) string { return "https://www.deviantart.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"- DeviantArt", "| DeviantArt"}, wall: []string{"deviantart"}},
	{name: "Flickr", url: func(h string) string { return "https://www.flickr.com/people/" + h + "/" }, valid: regexp.MustCompile(`^[A-Za-z0-9_@.-]{2,40}$`), parse: parseOG, suffix: []string{"| Flickr", "- Flickr"}, wall: []string{"flickr"}},
	{name: "Spotify", url: func(h string) string { return "https://open.spotify.com/user/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseOG, suffix: []string{"on Spotify", "| Spotify"}, wall: []string{"spotify"}},
	{name: "Last.fm", url: func(h string) string { return "https://www.last.fm/user/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Last.fm", "- Last.fm"}, wall: []string{"last.fm"}},
	{name: "Letterboxd", url: func(h string) string { return "https://letterboxd.com/" + h + "/" }, valid: regexp.MustCompile(`^[A-Za-z0-9_]{2,40}$`), parse: parseOG, suffix: []string{"• Letterboxd", "- Letterboxd"}, wall: []string{"letterboxd"}},
	{name: "Hashnode", url: func(h string) string { return "https://hashnode.com/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Hashnode", "- Hashnode"}, wall: []string{"hashnode"}},
	{name: "Product Hunt", url: func(h string) string { return "https://www.producthunt.com/@" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Product Hunt", "- Product Hunt"}, wall: []string{"product hunt"}},
	{name: "Patreon", url: func(h string) string { return "https://www.patreon.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Patreon", "- Patreon"}, wall: []string{"patreon"}},
	{name: "Ko-fi", url: func(h string) string { return "https://ko-fi.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Ko-fi", "- Ko-fi"}, wall: []string{"ko-fi"}},
	{name: "VK", url: func(h string) string { return "https://vk.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_.]{3,40}$`), parse: parseOG, suffix: []string{"| VK", "- VK"}, wall: []string{"vk", "vkontakte"}},
	{name: "Kick", url: func(h string) string { return "https://kick.com/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`), parse: parseOG, suffix: []string{"| Kick", "- Kick"}, wall: []string{"kick"}},
	{name: "bio.link", url: func(h string) string { return "https://bio.link/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, suffix: []string{"| Bio.link"}, wall: []string{"bio.link"}},
	{name: "Beacons", url: func(h string) string { return "https://beacons.ai/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, suffix: []string{"| Beacons"}, wall: []string{"beacons"}},
	{name: "about.me", url: func(h string) string { return "https://about.me/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, suffix: []string{"| about.me", "- about.me"}, wall: []string{"about.me"}},
	{name: "lnk.bio", url: func(h string) string { return "https://lnk.bio/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, wall: []string{"lnk.bio"}},
	{name: "Solo.to", url: func(h string) string { return "https://solo.to/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, wall: []string{"solo.to"}},
	{name: "Taplink", url: func(h string) string { return "https://taplink.cc/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, wall: []string{"taplink"}},
	{name: "Campsite", url: func(h string) string { return "https://campsite.bio/" + h }, valid: regexp.MustCompile(`^[A-Za-z0-9._-]{2,40}$`), parse: parseLinkPage, wall: []string{"campsite"}},
}

// Names lists the places read, for the documentation and the plan.
func Names() []string {
	var out []string
	for _, s := range specs {
		out = append(out, s.name)
	}
	return out
}

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New returns the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "profilecard" }
func (s *Scanner) Description() string {
	return "public profile pages of about 40 sites read as a visitor sees them (name, bio, picture, followers, link in bio), then the page of every account the username scan found and the personal site a bio links to"
}

// handles are the usernames the operator typed (never guessed ones).
func handles(t models.Target) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range []string{t.Username, t.Alias} {
		h = strings.TrimPrefix(strings.TrimSpace(h), "@")
		if h == "" || strings.ContainsAny(h, " /\\@") || seen[strings.ToLower(h)] {
			continue
		}
		seen[strings.ToLower(h)] = true
		out = append(out, h)
	}
	return out
}

func (s *Scanner) CanRun(t models.Target) bool { return len(handles(t)) > 0 }

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var jobs []func()
	var wg sync.WaitGroup
	for _, h := range handles(t) {
		for _, sp := range specs {
			h, sp := h, sp
			if !sp.valid.MatchString(h) {
				continue
			}
			jobs = append(jobs, func() { emit(read(ctx, d.HTTP, sp, h)) })
		}
	}
	done := 0
	var mu sync.Mutex
	for _, j := range jobs {
		j := j
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			j()
			if d.Progress != nil {
				mu.Lock()
				done++
				n := done
				mu.Unlock()
				d.Progress(s.Name(), n, len(jobs))
			}
		}); err != nil {
			wg.Done()
			return err
		}
	}
	wg.Wait()
	return nil
}

// read fetches one page and turns it into a finding.
func read(ctx context.Context, c *httpx.Client, sp spec, handle string) models.Finding {
	page := sp.url(handle)
	f := models.Finding{Source: sp.name + " profile card", Category: "profile", URL: strings.TrimSuffix(page, "?xml=1"), Confidence: 0.7, Details: map[string]string{"account": handle}}
	pg := fetch.For(c).Get(ctx, page, fetch.Options{Timeout: 20 * time.Second, Module: "profilecard"})
	f.Evidence = append(f.Evidence, pg.Evidence)
	f.Details["access"] = pg.Access
	switch pg.Access {
	case fetch.OK:
	case fetch.NotFound:
		f.Status = models.StatusNotFound
		return f
	case fetch.RateLimited, fetch.Blocked, fetch.Challenge:
		f.Status, f.Details["error"] = models.StatusError, fmt.Sprintf("%s refused the request (%s, HTTP %d): not read", sp.name, accessWords(pg.Access), pg.Status)
		if pg.Status >= 600 {
			f.Details["error"] += " — " + pg.Evidence.Note
		}
		return f
	case fetch.SignIn:
		f.Status, f.Details["error"] = models.StatusError, sp.name+" sent a sign-in page: nothing can be read without an account (the account may exist)"
		return f
	case fetch.Timeout, fetch.Network:
		f.Status, f.Details["error"] = models.StatusError, sp.name+" could not be reached: "+pg.Evidence.Note
		return f
	case fetch.Unsafe:
		f.Status, f.Details["error"] = models.StatusError, sp.name+" was not read: the address is not a public host"
		return f
	default:
		f.Status, f.Details["error"] = models.StatusError, fmt.Sprintf("%s answered HTTP %d (%s)", sp.name, pg.Status, pg.Access)
		return f
	}
	doc := string(pg.Body)
	raw := sp.parse(doc, handle)
	// a sign-in wall is a gap, never "no such account" and never a profile: tested on the raw title, before tidy blanks it
	if siteWall(sp, raw, doc) {
		f.Status, f.Details["error"], f.Details["access"] = models.StatusError, sp.name+" showed a sign-in page or no profile data: nothing can be read without an account (the account may exist)", fetch.SignIn
		return f
	}
	// sign-up, log-in, landing, parked and soft-404 pages answer 200 for any handle: nothing may be read from them
	if r := pagecheck.Page(doc, sp.name); r != pagecheck.OK {
		if r == pagecheck.SiteOnly || r == pagecheck.Login {
			f.Status, f.Details["error"], f.Details["access"] = models.StatusError, sp.name+" showed a sign-in page or no profile data: nothing can be read without an account (the account may exist)", fetch.SignIn
			return f
		}
		f.Details["access"] = fetch.NotFound
		if r == pagecheck.Wall {
			f.Status, f.Details["error"], f.Details["access"] = models.StatusError, sp.name+" sent a "+string(r)+": nothing can be read (the account may exist)", fetch.Challenge
			return f
		}
		f.Status, f.Details["reason"] = models.StatusNotFound, "the page is a "+string(r)+", not a profile"
		return f
	}
	cd := tidy(raw, sp)
	if cd.empty() || isWall(sp, cd, doc) {
		f.Status, f.Details["error"], f.Details["access"] = models.StatusError, sp.name+" showed a sign-in page or no profile data: nothing can be read without an account (the account may exist)", fetch.SignIn
		return f
	}
	if missingTitle.MatchString(cd.Name) {
		f.Status, f.Details["access"] = models.StatusNotFound, fetch.NotFound // a "user not found" page that answers 200
		return f
	}
	cd.Links = append(cd.Links, expandShort(ctx, c, cd.Links, &f)...)
	f = build(f, sp, handle, cd)
	followLinks(ctx, c, &f, sp, handle, ownLinks(dedupe(cd.Links), f.URL, sp.name))
	return f
}

// missingTitle matches the title of a "no such account" page that the site serves with HTTP 200.
var missingTitle = regexp.MustCompile(`(?i)^\s*(user |profile |page |account )?(was |is )?(not found|doesn.t exist|does not exist|no such user|404)|(\bnot found\b|\b404\b)\s*[-–|·]|^\s*(user|profile|page|account) (not found|unavailable)`)

func accessWords(a string) string {
	switch a {
	case fetch.RateLimited:
		return "too many requests"
	case fetch.Challenge:
		return "a bot check"
	}
	return "blocked"
}

// reWallText is the wording of the platforms' own sign-in and landing descriptions.
var reWallText = regexp.MustCompile(`(?i)^\s*(log ?in(to)? (to )?facebook|create an account or log ?in to|tiktok - (trends start here|make your day)|\d+ million\+? members|join (instagram|linkedin|threads))`)

// siteWall reports a page that is the platform's own wall: its raw title is one of the spec's wall titles with no name or
// numbers behind it, or its description is the platform's sign-in text with no numbers. A real card whose title is the
// site's name but whose description holds the name and counts is not a wall.
func siteWall(sp spec, raw card, doc string) bool {
	m := metas(doc)
	isWallTitle := func(t string) bool {
		t = strings.ToLower(strings.TrimSpace(html.UnescapeString(t)))
		for _, w := range sp.wall {
			if t == w {
				return true
			}
		}
		return false
	}
	if len(raw.Numbers) > 0 {
		return false
	}
	if isWallTitle(raw.Name) {
		return true
	}
	if strings.TrimSpace(raw.Name) == "" && isWallTitle(firstNonEmpty(m["og:title"], m["twitter:title"], extract.ParseMeta(doc).Title)) {
		return true
	}
	return reWallText.MatchString(firstNonEmpty(m["og:description"], m["description"]))
}

func isWall(sp spec, cd card, doc string) bool {
	title := strings.ToLower(strings.TrimSpace(cd.Name))
	if title == "" {
		return cd.Bio == "" && cd.Photo == "" && len(cd.Numbers) == 0
	}
	for _, w := range sp.wall {
		if title == w {
			return true
		}
	}
	return false
}

// boilerBio matches descriptions that the platform writes itself for every profile.
var boilerBio = regexp.MustCompile(`(?i)^\s*(.{1,80} is on (facebook|snapchat|pinterest)\b.*|see what .{1,120} (has discovered|is discovering) on pinterest.*|user · .{1,80}|read writing from .{1,80} on medium.*|(watch|listen to|follow) .{1,80} on (twitch|spotify|soundcloud|vimeo)\b.*|log in(to)? .*)$`)

// tidy removes the site's name from the title and the handle from the display name.
func tidy(cd card, sp spec) card {
	cd.Name = strings.TrimSpace(html.UnescapeString(cd.Name))
	for _, s := range sp.suffix {
		cd.Name = strings.TrimSpace(strings.TrimSuffix(cd.Name, s))
	}
	cd.Bio = strings.TrimSpace(html.UnescapeString(cd.Bio))
	if boilerBio.MatchString(cd.Bio) {
		cd.Bio = "" // the platform's own sentence, not something the person wrote
	}
	cd.Photo = strings.TrimSpace(html.UnescapeString(cd.Photo))
	if cd.Photo != "" && (!strings.HasPrefix(cd.Photo, "http") || pagecheck.Brand(cd.Photo, "")) {
		cd.Photo = "" // the site's own logo or default artwork is not the person's picture
	}
	if cd.Name != "" {
		// "Sign Up", "About - Site", "X on Site", "X's profile": the site's template is stripped, and a title that is no name leaves none
		cd.Name = pagecheck.NameFor(cd.Name, sp.name, cd.Handle)
	}
	if cd.Handle == "" {
		cd.Handle = ""
	}
	return cd
}

// build turns a card into a finding with a person record, entities and details.
func build(f models.Finding, sp spec, handle string, cd card) models.Finding {
	f.Status = models.StatusFound
	d := f.Details
	if cd.Name != "" {
		d["name"] = cd.Name
		d["name source"] = "page title, self-reported by the page's owner"
	}
	if cd.Bio != "" {
		d["bio"] = cd.Bio
	}
	for k, v := range cd.Numbers {
		d[k] = v
	}
	for k, v := range cd.Extra {
		d[k] = v
	}
	if cd.Created != "" {
		d["created"] = cd.Created // the timeline reads this
	}
	if cd.Verified {
		d["verified"] = "yes"
	}
	if cd.Private {
		d["private"] = "yes: the account is not public, only what the page shows is read"
	}
	if cd.Photo != "" {
		d["profile picture"] = cd.Photo
		f.Entities = append(f.Entities, models.Entity{Type: models.EntImage, Value: cd.Photo})
	}
	links := ownLinks(dedupe(cd.Links), f.URL, sp.name)
	if len(links) > 0 {
		d["links"] = strings.Join(first(links, 12), " · ")
	}
	rec := &models.Record{Platform: sp.name, URL: f.URL, Name: cd.Name, NameKind: "title", Bio: cd.Bio, Photo: cd.Photo, Self: true,
		Usernames: []string{strings.ToLower(sp.name) + ":" + strings.ToLower(handle)}, Verified: cd.Verified, Private: cd.Private}
	for k, v := range cd.Numbers {
		if sk := models.StatKeyOf(k); sk != "" {
			rec.Stats = models.MergeStats(rec.Stats, map[string]string{sk: v})
		}
	}
	for _, l := range links {
		rec.Websites = append(rec.Websites, l) // the resolver ignores platform addresses as "personal sites"; Compare uses them as declared links
		f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: l})
	}
	for _, e := range extract.Emails(cd.Bio) {
		rec.Emails = append(rec.Emails, e)
		f.Entities = append(f.Entities, models.Entity{Type: models.EntEmail, Value: e})
	}
	for _, p := range extract.Phones(cd.Bio) {
		rec.Phones = append(rec.Phones, p)
		f.Entities = append(f.Entities, models.Entity{Type: models.EntPhone, Value: p})
	}
	if loc := strings.TrimSpace(cd.Extra["location"]); loc != "" && len(loc) <= 120 {
		rec.Location = loc
		d["location"] = loc
	}
	f.Record = rec
	return f
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func first(in []string, n int) []string {
	if len(in) > n {
		return in[:n]
	}
	return in
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(html.UnescapeString(s))
		k := strings.ToLower(strings.TrimRight(s, "/"))
		if s == "" || seen[k] || !strings.HasPrefix(s, "http") {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
}

func isSocialHost(h string) bool {
	for _, s := range []string{"instagram.com", "facebook.com", "twitter.com", "x.com", "tiktok.com", "youtube.com", "t.me", "linkedin.com", "github.com", "threads.net", "snapchat.com", "pinterest.com", "linktr.ee", "twitch.tv", "wa.me", "soundcloud.com", "medium.com"} {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ page readers

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\s+([^>]+?)/?>`)
	attrTag  = regexp.MustCompile(`(?is)([a-zA-Z:\-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	scriptRe = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
	relMeRe  = regexp.MustCompile(`(?is)<(?:a|link)\s+([^>]*\brel\s*=\s*["'][^"']*\bme\b[^"']*["'][^>]*)>`)
)

// metas returns every <meta> value by property or name, lower-cased.
func metas(doc string) map[string]string {
	m := map[string]string{}
	for _, mm := range metaTag.FindAllStringSubmatch(doc, -1) {
		a := map[string]string{}
		for _, x := range attrTag.FindAllStringSubmatch(mm[1], -1) {
			v := x[2]
			if v == "" {
				v = x[3]
			}
			a[strings.ToLower(x[1])] = html.UnescapeString(v)
		}
		k := strings.ToLower(a["property"])
		if k == "" {
			k = strings.ToLower(a["name"])
		}
		if k != "" && a["content"] != "" {
			if _, dup := m[k]; !dup {
				m[k] = strings.TrimSpace(a["content"])
			}
		}
	}
	return m
}

// relMe returns the addresses the page declares as the owner's other accounts (rel="me").
func relMe(doc string) []string {
	var out []string
	for _, m := range relMeRe.FindAllStringSubmatch(doc, -1) {
		a := map[string]string{}
		for _, x := range attrTag.FindAllStringSubmatch(m[1], -1) {
			v := x[2]
			if v == "" {
				v = x[3]
			}
			a[strings.ToLower(x[1])] = v
		}
		if h := a["href"]; strings.HasPrefix(h, "http") {
			out = append(out, h)
		}
	}
	return out
}

// jsonIn returns the JSON text of the <script> with the given id, or of every application/ld+json block when id is empty.
func jsonIn(doc, id string) []string {
	var out []string
	for _, m := range scriptRe.FindAllStringSubmatch(doc, -1) {
		a := map[string]string{}
		for _, x := range attrTag.FindAllStringSubmatch(m[1], -1) {
			v := x[2]
			if v == "" {
				v = x[3]
			}
			a[strings.ToLower(x[1])] = v
		}
		if (id != "" && a["id"] == id) || (id == "" && strings.Contains(strings.ToLower(a["type"]), "ld+json")) {
			out = append(out, strings.TrimSpace(m[2]))
		}
	}
	return out
}

func parseOG(doc, handle string) card {
	m := metas(doc)
	c := card{Name: firstNonEmpty(m["og:title"], m["twitter:title"]), Bio: firstNonEmpty(m["og:description"], m["description"], m["twitter:description"]),
		Photo: firstNonEmpty(m["og:image"], m["twitter:image"]), Numbers: map[string]string{}, Links: relMe(doc)}
	for _, raw := range jsonIn(doc, "") {
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil {
			ldPerson(v, &c)
		}
	}
	return c
}

// ldPerson reads a schema.org Person / ProfilePage.
func ldPerson(v any, c *card) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			ldPerson(x, c)
		}
	case map[string]any:
		if g, ok := t["@graph"]; ok {
			ldPerson(g, c)
		}
		typ, _ := t["@type"].(string)
		if typ != "Person" && typ != "ProfilePage" && typ != "Organization" {
			if me, ok := t["mainEntity"]; ok {
				ldPerson(me, c)
			}
			return
		}
		if n, _ := t["name"].(string); n != "" && c.Name == "" {
			c.Name = n
		}
		if d, _ := t["description"].(string); d != "" && c.Bio == "" {
			c.Bio = d
		}
		if im, _ := t["image"].(string); im != "" && c.Photo == "" {
			c.Photo = im
		}
		if u, _ := t["url"].(string); u != "" {
			c.Links = append(c.Links, u)
		}
		if same, ok := t["sameAs"].([]any); ok {
			for _, s := range same {
				if str, _ := s.(string); str != "" {
					c.Links = append(c.Links, str)
				}
			}
		}
		if typ == "Person" {
			for _, k := range []string{"homeLocation", "address", "workLocation", "location"} {
				if pl := ldPlace(t[k]); pl != "" {
					if c.Extra == nil {
						c.Extra = map[string]string{}
					}
					if c.Extra["location"] == "" {
						c.Extra["location"] = pl
					}
					break
				}
			}
		}
		if me, ok := t["mainEntity"]; ok {
			ldPerson(me, c)
		}
	}
}

// ldPlace reads a schema.org place the page states about the person: a text, or a PostalAddress / Place object.
func ldPlace(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		var parts []string
		for _, k := range []string{"addressLocality", "addressRegion", "addressCountry"} {
			switch x := t[k].(type) {
			case string:
				if x = strings.TrimSpace(x); x != "" {
					parts = append(parts, x)
				}
			case map[string]any:
				if n, _ := x["name"].(string); n != "" {
					parts = append(parts, strings.TrimSpace(n))
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
		if a, ok := t["address"]; ok {
			return ldPlace(a)
		}
		n, _ := t["name"].(string)
		return strings.TrimSpace(n)
	}
	return ""
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func parseInstagram(doc, handle string) card {
	c := parseOG(doc, handle)
	c.Handle = handle
	m := metas(doc)
	desc := firstNonEmpty(m["og:description"], m["description"])
	c.Bio = ""
	// "12 Followers, 46 Following, 0 Posts - See Instagram photos and videos from Name (@handle)", or with a bio:
	// "1,234 Followers, 56 Following, 78 Posts - Name (@handle) on Instagram: "bio""
	if s := reIGStats.FindStringSubmatch(desc); s != nil {
		c.Numbers["followers"], c.Numbers["following"], c.Numbers["posts"] = strings.TrimSpace(s[1]), strings.TrimSpace(s[2]), strings.TrimSpace(s[3])
	}
	if b := reIGBio.FindStringSubmatch(desc); b != nil {
		c.Bio = strings.TrimSpace(b[1])
	}
	// The title is "Name (@handle) • Instagram photos and videos", "(@handle) • …" or "handle • …" when no name is set.
	c.Name = ""
	if t := m["og:title"]; t != "" {
		if i := strings.Index(t, " (@"); i > 0 {
			c.Name = strings.TrimSpace(t[:i])
		}
	}
	if c.Name == "" {
		for _, re := range reIGFrom {
			if s := re.FindStringSubmatch(desc); s != nil {
				c.Name = strings.TrimSpace(s[1])
				break
			}
		}
	}
	if strings.EqualFold(strings.TrimPrefix(c.Name, "@"), handle) {
		c.Name = "" // a handle is not a display name
	}
	c.Links = append(c.Links, igExternal(doc, handle)...)
	return c
}

var (
	reIGFrom     = []*regexp.Regexp{regexp.MustCompile(`videos from\s+(.+?)\s+\(@[A-Za-z0-9._]+\)`), regexp.MustCompile(`Posts?\s+-\s+(.+?)\s+\(@[A-Za-z0-9._]+\)\s+on Instagram`)}
	reIGUser     = regexp.MustCompile(`"username"\s*:\s*"([A-Za-z0-9._]+)"`)
	reIGExternal = regexp.MustCompile(`"external_url"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	reIGBioLinks = regexp.MustCompile(`"bio_links"\s*:\s*\[(.*?)\]`)
	reIGLinkURL  = regexp.MustCompile(`"url"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

// igExternal reads the link the account sets on its profile ("external_url", "bio_links") from the data the page embeds. Only the
// data next to the account's own "username" is read, so a suggested account's link is never taken for the owner's.
// enclosingObject returns the JSON object around position pos: it walks back to the unmatched '{' and decodes one value from
// there. "" when that does not decode (a brace inside a string can end the walk early; then nothing is read, not something wrong).
func enclosingObject(doc string, pos int) string {
	depth := 0
	for i := pos - 1; i >= 0 && pos-i < 20000; i-- {
		switch doc[i] {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				var raw json.RawMessage
				if json.NewDecoder(strings.NewReader(doc[i:])).Decode(&raw) != nil {
					return ""
				}
				return string(raw)
			}
			depth--
		}
	}
	return ""
}

func igExternal(doc, handle string) []string {
	var out []string
	users := reIGUser.FindAllStringSubmatchIndex(doc, -1)
	for _, loc := range users {
		if !strings.EqualFold(doc[loc[2]:loc[3]], handle) {
			continue
		}
		// the innermost JSON object that holds this username: fields of a neighbouring account are never read
		win := enclosingObject(doc, loc[0])
		if win == "" {
			continue
		}
		unq := func(raw string) string {
			var v string
			if json.Unmarshal([]byte(`"`+raw+`"`), &v) != nil {
				return ""
			}
			return strings.TrimSpace(v)
		}
		for _, x := range reIGExternal.FindAllStringSubmatch(win, -1) {
			if v := unq(x[1]); strings.HasPrefix(v, "http") {
				out = append(out, v)
			}
		}
		for _, bl := range reIGBioLinks.FindAllStringSubmatch(win, -1) {
			for _, x := range reIGLinkURL.FindAllStringSubmatch(bl[1], -1) {
				if v := unq(x[1]); strings.HasPrefix(v, "http") {
					out = append(out, v)
				}
			}
		}
		break
	}
	return out
}

func parseThreads(doc, handle string) card {
	c := parseOG(doc, handle)
	if i := strings.Index(c.Name, " (@"); i > 0 {
		c.Name = strings.TrimSpace(c.Name[:i])
	} else {
		c.Name = ""
	}
	// "1.2K Followers • 14 Threads • bio… See the latest conversations with @handle."
	parts := strings.Split(c.Bio, " • ")
	c.Bio = ""
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if i == 0 && reThreads.MatchString(p) {
			c.Numbers["followers"] = strings.TrimSpace(reThreads.FindStringSubmatch(p)[1])
			continue
		}
		if strings.HasSuffix(p, " Threads") && i <= 1 {
			c.Numbers["threads"] = strings.TrimSpace(strings.TrimSuffix(p, " Threads"))
			continue
		}
		c.Bio = strings.TrimSpace(strings.TrimSpace(c.Bio + " " + p))
	}
	if i := strings.Index(c.Bio, "See the latest conversations"); i >= 0 {
		c.Bio = strings.TrimSpace(c.Bio[:i])
	}
	return c
}

func parseTikTok(doc, handle string) card {
	c := parseOG(doc, handle)
	for _, raw := range jsonIn(doc, "__UNIVERSAL_DATA_FOR_REHYDRATION__") {
		var root map[string]any
		if json.Unmarshal([]byte(raw), &root) != nil {
			continue
		}
		scope, _ := root["__DEFAULT_SCOPE__"].(map[string]any)
		detail, _ := scope["webapp.user-detail"].(map[string]any)
		info, _ := detail["userInfo"].(map[string]any)
		user, _ := info["user"].(map[string]any)
		stats, _ := info["stats"].(map[string]any)
		if user == nil {
			continue
		}
		str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
		num := func(m map[string]any, k string) string {
			if f, ok := m[k].(float64); ok {
				return fmt.Sprintf("%.0f", f)
			}
			return ""
		}
		c.Name, c.Bio, c.Photo = firstNonEmpty(str(user, "nickname"), c.Name), firstNonEmpty(str(user, "signature"), c.Bio), firstNonEmpty(str(user, "avatarLarger"), str(user, "avatarMedium"), c.Photo)
		c.Verified, _ = user["verified"].(bool)
		c.Private, _ = user["privateAccount"].(bool)
		if bl, ok := user["bioLink"].(map[string]any); ok {
			if l := str(bl, "link"); l != "" {
				c.Links = append(c.Links, l)
			}
		}
		for k, label := range map[string]string{"followerCount": "followers", "followingCount": "following", "heartCount": "likes", "videoCount": "videos", "friendCount": "friends"} {
			if v := num(stats, k); v != "" {
				c.Numbers[label] = v
			}
		}
		if f, ok := user["createTime"].(float64); ok {
			c.Created = isoDay(fmt.Sprintf("%.0f", f))
		}
		if r := str(user, "region"); r != "" {
			c.Extra = map[string]string{"region": r}
		}
		if lang := str(user, "language"); lang != "" {
			if c.Extra == nil {
				c.Extra = map[string]string{}
			}
			c.Extra["language"] = lang
		}
	}
	if c.Name != "" {
		c.Name = strings.TrimSuffix(c.Name, " | TikTok")
	}
	return c
}

var (
	reYTSubs   = regexp.MustCompile(`"subscriberCountText"\s*:\s*\{\s*"(?:simpleText|content)"\s*:\s*"([^"]+)"`)
	reYTJoined = regexp.MustCompile(`"joinedDateText"\s*:\s*\{[^}]*?"(?:content|simpleText)"\s*:\s*"Joined ([^"]+)"`)
	reYTVideos = regexp.MustCompile(`"videosCountText"\s*:\s*\{[^}]*?"(?:text|simpleText)"\s*:\s*"([^"]+)"`)
)

func parseYouTube(doc, handle string) card {
	c := parseOG(doc, handle)
	if s := reYTSubs.FindStringSubmatch(doc); s != nil {
		c.Numbers["subscribers"] = strings.TrimSpace(strings.TrimSuffix(s[1], " subscribers"))
	}
	if s := reYTVideos.FindStringSubmatch(doc); s != nil {
		c.Numbers["videos"] = strings.TrimSpace(s[1])
	}
	if s := reYTJoined.FindStringSubmatch(doc); s != nil {
		c.Created = isoDay(s[1])
	}
	return c
}

var (
	reTGTitle = regexp.MustCompile(`(?is)<div class="tgme_page_title"[^>]*>(.*?)</div>`)
	reTGDesc  = regexp.MustCompile(`(?is)<div class="tgme_page_description"[^>]*>(.*?)</div>`)
	reTGExtra = regexp.MustCompile(`(?is)<div class="tgme_page_extra"[^>]*>(.*?)</div>`)
	reTGPhoto = regexp.MustCompile(`(?is)<img class="tgme_page_photo_image"[^>]*src="([^"]+)"`)
	reTags    = regexp.MustCompile(`(?s)<[^>]*>`)
)

func parseTelegram(doc, handle string) card {
	c := card{Numbers: map[string]string{}}
	strip := func(s string) string {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "<br/>", "\n"), "<br>", "\n")
		return strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(s, "")))
	}
	if m := reTGTitle.FindStringSubmatch(doc); m != nil {
		c.Name = strip(m[1])
	}
	if m := reTGDesc.FindStringSubmatch(doc); m != nil {
		c.Bio = strip(m[1])
		c.Links = append(c.Links, extract.Links(m[1], "https://t.me/")...)
	}
	if m := reTGExtra.FindStringSubmatch(doc); m != nil {
		extra := strip(m[1])
		if extra != "" && !strings.HasPrefix(extra, "@") {
			c.Numbers["audience"] = extra // "1 234 subscribers" / "56 members, 3 online"
		}
	}
	if m := reTGPhoto.FindStringSubmatch(doc); m != nil {
		c.Photo = m[1]
	}
	// A page without a title or a photo is Telegram's "you can contact" placeholder for an unused name.
	if c.Name == "" || strings.EqualFold(c.Name, "Telegram") {
		return card{}
	}
	if (strings.EqualFold(c.Name, handle) || strings.EqualFold(c.Name, "@"+handle)) && c.Bio == "" && c.Photo == "" && len(c.Numbers) == 0 {
		return card{}
	}
	// A bare user shows "Telegram: Contact @name"; the display name is still in the title block.
	return c
}

func parseSteam(doc, handle string) card {
	var x struct {
		ID       string `xml:"steamID"`
		ID64     string `xml:"steamID64"`
		Real     string `xml:"realname"`
		Location string `xml:"location"`
		Summary  string `xml:"summary"`
		Avatar   string `xml:"avatarFull"`
		Since    string `xml:"memberSince"`
		Privacy  string `xml:"privacyState"`
		Headline string `xml:"headline"`
	}
	if err := xmlUnmarshal(doc, &x); err != nil || (x.ID == "" && x.ID64 == "") {
		return card{}
	}
	c := card{Name: firstNonEmpty(x.Real, x.ID), Bio: strings.TrimSpace(reTags.ReplaceAllString(html.UnescapeString(x.Summary), "")), Photo: x.Avatar, Numbers: map[string]string{}, Extra: map[string]string{}}
	c.Private = strings.EqualFold(x.Privacy, "private") || strings.EqualFold(x.Privacy, "friendsonly")
	if x.Real != "" {
		c.Extra["real name"] = x.Real
	}
	if x.Location != "" {
		c.Extra["location"] = x.Location
	}
	if x.Since != "" {
		c.Extra["member since"] = x.Since
		c.Created = isoDay(x.Since)
	}
	if x.ID64 != "" {
		c.Extra["steam id"] = x.ID64
	}
	if x.Headline != "" {
		c.Extra["headline"] = x.Headline
	}
	return c
}

// parseLinkPage reads a link-in-bio page: the person's name, text and every link they list.
func parseLinkPage(doc, handle string) card {
	c := parseOG(doc, handle)
	for _, raw := range jsonIn(doc, "__NEXT_DATA__") {
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil {
			collectLinks(v, &c.Links, 0)
		}
	}
	// plain pages (Carrd and similar): every outbound address that is not the site's own
	for _, l := range extract.Links(doc, "") {
		if h := hostOf(l); h != "" && !strings.Contains(h, "linktr.ee") && !strings.Contains(h, "carrd.co") && !strings.Contains(h, "w3.org") && !strings.Contains(h, "schema.org") {
			c.Links = append(c.Links, l)
		}
	}
	return c
}

// collectLinks walks JSON for the objects of a link list (those with a "url").
func collectLinks(v any, out *[]string, depth int) {
	if depth > 12 {
		return
	}
	switch t := v.(type) {
	case map[string]any:
		if u, _ := t["url"].(string); strings.HasPrefix(u, "http") {
			if _, hasTitle := t["title"]; hasTitle {
				*out = append(*out, u)
			} else if _, hasType := t["type"]; hasType {
				*out = append(*out, u)
			}
		}
		for _, x := range t {
			collectLinks(x, out, depth+1)
		}
	case []any:
		for _, x := range t {
			collectLinks(x, out, depth+1)
		}
	}
}

// isoDay turns the date formats the pages use (a Unix time, "March 3, 2015", "Mar 3, 2015", 2015-03-03) into YYYY-MM-DD.
func isoDay(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 946684800 && n < 4102444800 {
		return time.Unix(n, 0).UTC().Format("2006-01-02")
	}
	for _, l := range []string{"2006-01-02", "January 2, 2006", "Jan 2, 2006", "2 January 2006", "2 Jan 2006", "January 2006", "Jan 2006"} {
		if t, err := time.Parse(l, v); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// registrable crudely reduces a host to its last two labels (three when the second-level label is a short country-code
// style one such as co.uk), enough to tell "the same site" from "another site".
func registrable(h string) string {
	parts := strings.Split(h, ".")
	n := len(parts)
	if n <= 2 {
		return h
	}
	if len(parts[n-1]) == 2 && len(parts[n-2]) <= 3 {
		return strings.Join(parts[n-3:], ".")
	}
	return strings.Join(parts[n-2:], ".")
}

// ownLinks drops what a profile page links to about itself: addresses on the platform's own site (home page, help,
// terms, "download the app") and the platform's own social accounts (a footer's instagram.com/deviantart). These are
// page chrome, not the person's declared links, so they are never read as a personal site, never claimed as an account
// and never followed as a lead.
func ownLinks(links []string, profileURL, brand string) []string {
	own := registrable(hostOf(profileURL))
	brand = strings.ToLower(strings.ReplaceAll(brand, " ", ""))
	var out []string
	for _, l := range links {
		h := hostOf(l)
		if h == "" {
			continue
		}
		if own != "" && registrable(h) == own {
			continue
		}
		if brand != "" && isSocialHost(h) {
			if u, err := url.Parse(l); err == nil {
				seg := strings.ToLower(strings.TrimPrefix(strings.Trim(strings.SplitN(strings.TrimPrefix(u.Path, "/"), "/", 2)[0], "/"), "@"))
				if seg == brand {
					continue
				}
			}
		}
		out = append(out, l)
	}
	return out
}
