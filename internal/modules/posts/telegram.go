// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// telegramBase is the address of the public channel preview; tests replace it.
var telegramBase = "https://t.me"

var (
	tgPost    = regexp.MustCompile(`data-post="([^"]+)"`)
	tgTextAny = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>`)
	tgTime    = regexp.MustCompile(`<time[^>]*datetime="([^"]+)"`)
	tgViews   = regexp.MustCompile(`(?s)<span class="tgme_widget_message_views">([^<]+)</span>`)
	tgPhoto   = regexp.MustCompile(`tgme_widget_message_photo_wrap[^>]*style="[^"]*background-image:url\('([^']+)'\)`)
	tgFwd     = regexp.MustCompile(`(?s)tgme_widget_message_forwarded_from_name[^>]*>(?:<span[^>]*>)?([^<]+)`)
	tgFwdHref = regexp.MustCompile(`tgme_widget_message_forwarded_from_name"[^>]*href="([^"]*)"|href="([^"]*)"[^>]*tgme_widget_message_forwarded_from_name`)
	tgLinkMen = regexp.MustCompile(`https?://(?:t\.me|telegram\.me)/([A-Za-z][A-Za-z0-9_]{4,31})(?:/\d+)?\b`)
	tgCounter = regexp.MustCompile(`(?s)<span class="counter_value">([^<]+)</span>\s*<span class="counter_type">([^<]+)</span>`)
	tgDesc    = regexp.MustCompile(`(?s)<div class="tgme_channel_info_description"[^>]*>(.*?)</div>`)
	tgHeadPic = regexp.MustCompile(`(?s)tgme_page_photo_image[^>]*src="([^"]+)"`)
	tgReply   = regexp.MustCompile(`(?s)tgme_widget_message_reply[^>]*href="([^"]+)"`)
	tgName    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,31}$`)
	tgTitle   = regexp.MustCompile(`(?s)<div class="tgme_channel_info_header_title"[^>]*>(?:<span[^>]*>)?(.*?)(?:</span>)?</div>`)
	tgMention = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z][A-Za-z0-9_]{4,31})\b`)
)

// telegram copies the latest posts of a public channel from its public web preview (t.me/s/name), which anyone can open
// without an account. Only channels that publish the preview have one; a channel that turned it off, a private channel
// and a user account give nothing, and that is respected.
func telegram(ctx context.Context, c *httpx.Client, handle string) result {
	name := strings.TrimPrefix(handle, "@")
	profileURL := "https://t.me/" + name
	if !tgName.MatchString(name) {
		return result{URL: profileURL, Note: "not a Telegram channel name (5 to 32 letters, digits or underscores, starting with a letter)"}
	}
	sp := &spacer{}
	var out []models.Post
	var evidence []models.Evidence
	var head *channelHead
	before := ""
	for page := 0; page < 4 && len(out) < maxPosts; page++ {
		if !sp.wait(ctx) {
			break
		}
		u := telegramBase + "/s/" + name
		if before != "" {
			u += "?before=" + before
		}
		pg := fetch.For(c).Get(ctx, u, fetch.Options{Timeout: 20 * time.Second, MaxBody: 2 << 20, Module: "poststelegram"})
		evidence = append(evidence, pg.Evidence)
		switch pg.Access {
		case fetch.OK:
		case fetch.RateLimited, fetch.Blocked, fetch.Challenge:
			return result{Items: out, URL: profileURL, Evidence: evidence, Note: "Telegram refused the request (" + pg.Access + ", HTTP " + itoa(pg.Status) + "): " + map[bool]string{true: "partial", false: "not read"}[len(out) > 0]}
		case fetch.Timeout, fetch.Network:
			if len(out) > 0 {
				return result{Items: out, URL: profileURL, Evidence: evidence, Note: "the connection stopped after " + itoa(len(out)) + " posts; partial"}
			}
			return result{URL: profileURL, Evidence: evidence, Note: "Telegram could not be reached: " + pg.Evidence.Note}
		default:
			if len(out) == 0 {
				return result{URL: profileURL, Evidence: evidence, Note: "no public preview (" + pg.Access + ", HTTP " + itoa(pg.Status) + "): nothing was read"}
			}
			page = 99 // another answer after some pages: keep what was read
			continue
		}
		if page == 0 {
			head = parseTelegramHeader(string(pg.Body), name, profileURL)
		}
		items, oldest := parseTelegram(string(pg.Body), name)
		if len(items) == 0 {
			if page == 0 {
				return result{URL: profileURL, Evidence: evidence, Note: "no public preview: it is not a channel, or the channel does not publish one (nothing was read)"}
			}
			break
		}
		out = append(out, items...)
		if oldest == "" || oldest == before {
			break
		}
		before = oldest
	}
	res := result{Items: out, URL: profileURL, Evidence: evidence}
	if head != nil {
		res.Record, res.Details = head.record, head.details
	}
	return res
}

// parseTelegram reads the messages of one preview page and the id of the oldest one (for the next page).
func parseTelegram(doc, channel string) ([]models.Post, string) {
	var out []models.Post
	oldest := ""
	parts := strings.Split(doc, `<div class="tgme_widget_message_wrap`)
	if len(parts) > 1 {
		parts = parts[1:]
	} else {
		parts = nil
	}
	for _, blk := range parts {
		pm := tgPost.FindStringSubmatch(blk)
		if pm == nil {
			continue
		}
		ch, id, _ := strings.Cut(pm[1], "/")
		textHTML := ""
		if t := tgTextAny.FindStringSubmatch(blk); t != nil {
			textHTML = t[1]
		}
		text := plain(strings.ReplaceAll(strings.ReplaceAll(textHTML, "<br/>", "\n"), "<br>", "\n"))
		p := models.Post{Platform: "Telegram", Handle: channel, ID: id, URL: "https://t.me/" + pm[1], Kind: "post", Text: clip(text, maxText), Links: links(textHTML), Tags: hashtags(text)}
		if t := tgTime.FindStringSubmatch(blk); t != nil {
			if tm, err := time.Parse(time.RFC3339, html.UnescapeString(t[1])); err == nil {
				p.Time = utc(tm)
			}
		}
		if v := tgViews.FindStringSubmatch(blk); v != nil {
			p.Views = parseCount(v[1])
		}
		for _, ph := range tgPhoto.FindAllStringSubmatch(blk, -1) {
			if len(p.Media) < maxMedia {
				p.Media = append(p.Media, html.UnescapeString(ph[1]))
			}
		}
		if f := tgFwd.FindStringSubmatch(blk); f != nil {
			p.Kind, p.Author = "boost", strings.TrimSpace(html.UnescapeString(f[1]))
			if h := tgFwdHref.FindStringSubmatch(blk); h != nil {
				if m := tgLinkMen.FindStringSubmatch(h[1] + h[2]); m != nil { // the link of the forwarded-from name names the channel
					p.Author = m[1]
				}
			}
		} else if tgReply.MatchString(blk) {
			p.Kind = "reply"
		}
		for _, mm := range tgMention.FindAllStringSubmatch(text, -1) {
			p.Mentions = append(p.Mentions, strings.ToLower(mm[1]))
		}
		for _, mm := range tgLinkMen.FindAllStringSubmatch(textHTML, -1) { // a link to another channel is a mention of it
			if !strings.EqualFold(mm[1], channel) && !strings.EqualFold(mm[1], "joinchat") {
				p.Mentions = append(p.Mentions, strings.ToLower(mm[1]))
			}
		}
		p.Mentions, p.Tags, p.Links = uniq(p.Mentions), uniq(p.Tags), uniq(p.Links)
		if ch != "" && !strings.EqualFold(ch, channel) {
			continue // a message of another channel shown on the page
		}
		out = append(out, p)
		if oldest == "" {
			oldest = id
		}
		if n, _ := strconv.Atoi(id); n > 0 {
			if o, _ := strconv.Atoi(oldest); o == 0 || n < o {
				oldest = id
			}
		}
	}
	return out, oldest
}

// parseCount reads "1.2K", "3.4M" or "542".
func parseCount(s string) int {
	s = strings.TrimSpace(strings.ToUpper(s))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "K"):
		mult, s = 1e3, strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "M"):
		mult, s = 1e6, strings.TrimSuffix(s, "M")
	}
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return int(f * mult)
}

type channelHead struct {
	record  *models.Record
	details map[string]string
}

// parseTelegramHeader reads the channel card at the top of the preview: its title, description, picture and counters
// (subscribers, photos, videos, files, links).
func parseTelegramHeader(doc, channel, profileURL string) *channelHead {
	t := tgTitle.FindStringSubmatch(doc)
	if t == nil {
		return nil
	}
	title := strings.TrimSpace(plain(t[1]))
	rec := &models.Record{Platform: "Telegram", URL: profileURL, Name: title, Self: true, Usernames: []string{"telegram:" + strings.ToLower(channel)}}
	if d := tgDesc.FindStringSubmatch(doc); d != nil {
		rec.Bio = strings.TrimSpace(plain(strings.ReplaceAll(strings.ReplaceAll(d[1], "<br/>", "\n"), "<br>", "\n")))
		for _, l := range links(d[1]) {
			rec.Websites = append(rec.Websites, l)
		}
	}
	if p := tgHeadPic.FindStringSubmatch(doc); p != nil {
		rec.Photo = html.UnescapeString(p[1])
	}
	det := map[string]string{"name": title}
	for _, c := range tgCounter.FindAllStringSubmatch(doc, -1) {
		det[strings.ToLower(strings.TrimSpace(c[2]))] = strings.TrimSpace(c[1]) // "subscribers: 1.2K"
	}
	if rec.Bio != "" {
		det["bio"] = rec.Bio
	}
	return &channelHead{rec, det}
}
