// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"encoding/xml"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// More places to copy from (all opt-in, all public, none signed in): blog, newsletter and activity feeds (Medium, Substack, WordPress,
// Tumblr, DEV, GitLab, Codeberg, Pinterest, Vimeo, Letterboxd, Blogger), YouTube's channel feed, Hacker News, Stack Overflow, Lemmy and Wikipedia contributions. Each read goes through
// fetch, so the page that produced the items is kept as evidence (address, time, SHA-256).

var (
	// subdomainName is what may stand in front of a blog host: a label of letters, digits and hyphens.
	subdomainName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// plainName is a user name as the API-based places write it.
	plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	ytChannel = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
)

// readPage fetches one public address and turns a refusal into the note a person reads.
func readPage(ctx context.Context, c *httpx.Client, u, module, who string) (body []byte, ev []models.Evidence, note string) {
	pg := fetch.For(c).Get(ctx, u, fetch.Options{Timeout: 20 * time.Second, MaxBody: 4 << 20, Module: module, Headers: map[string]string{"Accept": "application/json, application/atom+xml, application/rss+xml, text/xml, */*"}})
	ev = []models.Evidence{pg.Evidence}
	switch pg.Access {
	case fetch.OK:
		return pg.Body, ev, ""
	case fetch.NotFound:
		return nil, ev, "no " + who + " with this name"
	case fetch.RateLimited, fetch.Blocked, fetch.Challenge:
		return nil, ev, who + " refused the request (" + pg.Access + ", HTTP " + itoa(pg.Status) + "): not collected"
	case fetch.SignIn:
		return nil, ev, who + " asks for a sign-in to show this: not collected"
	case fetch.Timeout, fetch.Network:
		return nil, ev, who + " could not be reached: " + pg.Evidence.Note
	}
	return nil, ev, who + " answered HTTP " + itoa(pg.Status) + " (" + pg.Access + "): nothing was read"
}

// ---------------------------------------------------------------------------------------------------- feeds (RSS and Atom)

type feedDoc struct {
	XMLName xml.Name
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	Entries []atomEntry `xml:"entry"`
}

type rssItem struct {
	Title      string   `xml:"title"`
	Link       string   `xml:"link"`
	GUID       string   `xml:"guid"`
	PubDate    string   `xml:"pubDate"`
	Desc       string   `xml:"description"`
	Content    string   `xml:"encoded"`
	Categories []string `xml:"category"`
	Creator    string   `xml:"creator"`
}

type atomEntry struct {
	ID        string `xml:"id"`
	Title     string `xml:"title"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
	Summary   string `xml:"summary"`
	Content   string `xml:"content"`
	Links     []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
	} `xml:"link"`
	Categories []struct {
		Term string `xml:"term,attr"`
	} `xml:"category"`
	Group struct {
		Description string `xml:"description"`
		Thumbnail   struct {
			URL string `xml:"url,attr"`
		} `xml:"thumbnail"`
	} `xml:"group"`
}

var feedTimeLayouts = []string{time.RFC1123Z, time.RFC1123, time.RFC3339, time.RFC3339Nano, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 02 Jan 2006 15:04:05 MST", "2006-01-02T15:04:05Z0700"}

func feedTime(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range feedTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return utc(t)
		}
	}
	return ""
}

// parseFeed reads an RSS 2.0 or an Atom document into posts.
func parseFeed(body []byte, platform, handle string) ([]models.Post, bool) {
	var d feedDoc
	if xml.Unmarshal(body, &d) != nil {
		return nil, false
	}
	var out []models.Post
	for _, it := range d.Channel.Items {
		text := plain(firstText(it.Content, it.Desc))
		title := plain(it.Title)
		p := models.Post{Platform: platform, Handle: handle, ID: firstText(it.GUID, it.Link), URL: strings.TrimSpace(it.Link), Time: feedTime(it.PubDate), Kind: "post",
			Text: clip(strings.TrimSpace(title+"\n"+text), maxText), Links: links(firstText(it.Content, it.Desc))}
		for _, c := range it.Categories {
			p.Tags = append(p.Tags, strings.ToLower(strings.TrimSpace(c)))
		}
		p.Tags = uniq(p.Tags)
		out = append(out, p)
	}
	for _, e := range d.Entries {
		u := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				u = l.Href
				break
			}
		}
		text := plain(firstText(e.Content, e.Summary, e.Group.Description))
		p := models.Post{Platform: platform, Handle: handle, ID: firstText(e.ID, u), URL: u, Time: feedTime(firstText(e.Published, e.Updated)), Kind: "post",
			Text: clip(strings.TrimSpace(plain(e.Title)+"\n"+text), maxText), Links: links(firstText(e.Content, e.Summary, e.Group.Description))}
		for _, c := range e.Categories {
			p.Tags = append(p.Tags, strings.ToLower(strings.TrimSpace(c.Term)))
		}
		if e.Group.Thumbnail.URL != "" {
			p.Media = []string{e.Group.Thumbnail.URL}
		}
		p.Tags = uniq(p.Tags)
		out = append(out, p)
	}
	return out, d.XMLName.Local == "rss" || d.XMLName.Local == "feed"
}

func firstText(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// feedSource says where one blog platform keeps a person's feed.
type feedSource struct {
	module, platform, desc string
	feed, page             func(name string) string
	subdomain              bool // the name becomes part of a host name, so only a safe label is allowed
}

// Where each feed lives is public documentation of the platforms; tests replace feedBase.
var feedBase = func(u string) string { return u }

var feedSources = []feedSource{
	{module: "postsmedium", platform: "Medium", desc: "articles of a Medium writer from the public feed (opt-in)",
		feed: func(n string) string { return "https://medium.com/feed/@" + n }, page: func(n string) string { return "https://medium.com/@" + n }},
	{module: "postssubstack", platform: "Substack", desc: "posts of a Substack newsletter from its public feed (opt-in)", subdomain: true,
		feed: func(n string) string { return "https://" + n + ".substack.com/feed" }, page: func(n string) string { return "https://" + n + ".substack.com" }},
	{module: "postswordpress", platform: "WordPress.com", desc: "posts of a WordPress.com blog from its public feed (opt-in)", subdomain: true,
		feed: func(n string) string { return "https://" + n + ".wordpress.com/feed/" }, page: func(n string) string { return "https://" + n + ".wordpress.com" }},
	{module: "poststumblr", platform: "Tumblr", desc: "posts of a Tumblr blog from its public feed (opt-in)", subdomain: true,
		feed: func(n string) string { return "https://" + n + ".tumblr.com/rss" }, page: func(n string) string { return "https://" + n + ".tumblr.com" }},
	{module: "postsdevto", platform: "DEV", desc: "articles of a DEV (dev.to) author from the public feed (opt-in)",
		feed: func(n string) string { return "https://dev.to/feed/" + n }, page: func(n string) string { return "https://dev.to/" + n }},
	{module: "postsgitlab", platform: "GitLab", desc: "public activity of a GitLab.com account from its public Atom feed (opt-in)",
		feed: func(n string) string { return "https://gitlab.com/" + n + ".atom" }, page: func(n string) string { return "https://gitlab.com/" + n }},
	{module: "postscodeberg", platform: "Codeberg", desc: "public activity of a Codeberg account from its public RSS feed (opt-in)",
		feed: func(n string) string { return "https://codeberg.org/" + n + ".rss" }, page: func(n string) string { return "https://codeberg.org/" + n }},
	{module: "postspinterest", platform: "Pinterest", desc: "latest public pins of a Pinterest account from its public RSS feed (opt-in)",
		feed: func(n string) string { return "https://www.pinterest.com/" + n + "/feed.rss" }, page: func(n string) string { return "https://www.pinterest.com/" + n + "/" }},
	{module: "postsvimeo", platform: "Vimeo", desc: "public videos of a Vimeo account from its public RSS feed (opt-in)",
		feed: func(n string) string { return "https://vimeo.com/" + n + "/videos/rss" }, page: func(n string) string { return "https://vimeo.com/" + n }},
	{module: "postsletterboxd", platform: "Letterboxd", desc: "public film diary and reviews of a Letterboxd account from its public RSS feed (opt-in)",
		feed: func(n string) string { return "https://letterboxd.com/" + n + "/rss/" }, page: func(n string) string { return "https://letterboxd.com/" + n + "/" }},
	{module: "postsblogger", platform: "Blogger", desc: "posts of a Blogger (blogspot.com) blog from its public feed (opt-in)", subdomain: true,
		feed: func(n string) string { return "https://" + n + ".blogspot.com/feeds/posts/default" }, page: func(n string) string { return "https://" + n + ".blogspot.com" }},
}

func (fs feedSource) fetch(ctx context.Context, c *httpx.Client, handle string) result {
	name := strings.ToLower(strings.TrimPrefix(handle, "@"))
	if (fs.subdomain && !subdomainName.MatchString(name)) || (!fs.subdomain && !plainName.MatchString(name)) {
		return result{Note: "not a " + fs.platform + " name"}
	}
	sp := &spacer{}
	sp.wait(ctx)
	body, ev, note := readPage(ctx, c, feedBase(fs.feed(name)), fs.module, fs.platform+" account")
	if note != "" {
		return result{URL: fs.page(name), Evidence: ev, Note: note}
	}
	items, ok := parseFeed(body, fs.platform, name)
	if !ok {
		return result{URL: fs.page(name), Evidence: ev, Note: fs.platform + " did not answer with a feed: nothing was read"}
	}
	if len(items) > maxPosts {
		items = items[:maxPosts]
	}
	return result{Items: items, URL: fs.page(name), Evidence: ev}
}

// youtube reads a channel's public feed. The feed is addressed by the channel id (UC…), which a @handle does not give without
// reading the channel page, so only an id is accepted.
func youtube(ctx context.Context, c *httpx.Client, handle string) result {
	id := strings.TrimPrefix(handle, "@")
	if !ytChannel.MatchString(id) {
		return result{Note: "YouTube's feed needs the channel id (it starts with UC and has 24 characters), not a @handle"}
	}
	sp := &spacer{}
	sp.wait(ctx)
	body, ev, note := readPage(ctx, c, feedBase("https://www.youtube.com/feeds/videos.xml?channel_id="+id), "postsyoutube", "YouTube channel")
	page := "https://www.youtube.com/channel/" + id
	if note != "" {
		return result{URL: page, Evidence: ev, Note: note}
	}
	items, ok := parseFeed(body, "YouTube", id)
	if !ok {
		return result{URL: page, Evidence: ev, Note: "YouTube did not answer with a feed: nothing was read"}
	}
	for i := range items {
		items[i].Kind = "video"
	}
	return result{Items: items, URL: page, Evidence: ev}
}
