// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

// Public APIs of places where people write: Hacker News (through the Algolia index), Stack Overflow, Lemmy and Wikipedia.
// Bases are variables so tests can point them at a local server.
var (
	hnBase    = "https://hn.algolia.com"
	soBase    = "https://api.stackexchange.com"
	wikiBase  = func(lang string) string { return "https://" + lang + ".wikipedia.org" }
	lemmyBase = func(host string) string { return "https://" + host }
)

var (
	hnName   = regexp.MustCompile(`^[A-Za-z0-9_-]{2,15}$`)
	soID     = regexp.MustCompile(`^[0-9]{1,12}$`)
	wikiLang = regexp.MustCompile(`^[a-z]{2,3}(-[a-z]{2,8})?$`)
)

func decode(body []byte, v interface{}) bool { return json.Unmarshal(body, v) == nil }

func parseTime(s string) string {
	for _, l := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05.999999"} {
		if t, err := time.Parse(l, s); err == nil {
			return utc(t)
		}
	}
	return ""
}

// ---------------------------------------------------------------------------------------------------------- Hacker News

func hackerNews(ctx context.Context, c *httpx.Client, handle string) result {
	name := strings.TrimPrefix(handle, "@")
	page := "https://news.ycombinator.com/user?id=" + url.QueryEscape(name)
	if !hnName.MatchString(name) {
		return result{Note: "not a Hacker News name (2 to 15 letters, digits, - or _)"}
	}
	sp := &spacer{}
	sp.wait(ctx)
	body, ev, note := readPage(ctx, c, hnBase+"/api/v1/search_by_date?hitsPerPage=100&tags=author_"+url.QueryEscape(name), "postshackernews", "Hacker News account")
	if note != "" {
		return result{URL: page, Evidence: ev, Note: note}
	}
	var r struct {
		Hits []struct {
			ObjectID    string   `json:"objectID"`
			Created     string   `json:"created_at"`
			Title       string   `json:"title"`
			URL         string   `json:"url"`
			StoryText   string   `json:"story_text"`
			CommentText string   `json:"comment_text"`
			Points      int      `json:"points"`
			NumComments int      `json:"num_comments"`
			StoryID     int      `json:"story_id"`
			Tags        []string `json:"_tags"`
		} `json:"hits"`
	}
	if !decode(body, &r) {
		return result{URL: page, Evidence: ev, Note: "Hacker News answered with something unreadable: nothing was read"}
	}
	var out []models.Post
	for _, h := range r.Hits {
		kind, text := "post", firstText(h.Title, plain(h.StoryText))
		itemURL := "https://news.ycombinator.com/item?id=" + h.ObjectID
		p := models.Post{Platform: "Hacker News", Handle: name, ID: h.ObjectID, URL: itemURL, Time: parseTime(h.Created), Likes: h.Points, Replies: h.NumComments}
		for _, t := range h.Tags {
			if t == "comment" {
				kind, text = "comment", plain(h.CommentText)
			}
		}
		p.Kind, p.Text = kind, clip(text, maxText)
		if h.URL != "" {
			p.Links = []string{h.URL}
		}
		if kind == "comment" && h.StoryID != 0 {
			p.ReplyTo = "https://news.ycombinator.com/item?id=" + itoa(h.StoryID)
		}
		out = append(out, p)
	}
	if len(out) > maxPosts {
		out = out[:maxPosts]
	}
	return result{Items: out, URL: page, Evidence: ev}
}

// --------------------------------------------------------------------------------------------------------- Stack Overflow

// stackOverflow needs the numeric user id (the number in the profile address): a name search would mix up different people.
func stackOverflow(ctx context.Context, c *httpx.Client, handle string) result {
	id := strings.TrimPrefix(handle, "@")
	page := "https://stackoverflow.com/users/" + id
	if !soID.MatchString(id) {
		return result{Note: "Stack Overflow needs the numeric user id (the number in stackoverflow.com/users/NUMBER), not a name: names are not unique"}
	}
	var out []models.Post
	var ev []models.Evidence
	sp := &spacer{}
	for _, kind := range []string{"answers", "questions"} {
		sp.wait(ctx)
		body, e, note := readPage(ctx, c, soBase+"/2.3/users/"+id+"/"+kind+"?site=stackoverflow&order=desc&sort=creation&pagesize=50&filter=withbody", "poststackoverflow", "Stack Overflow account")
		ev = append(ev, e...)
		if note != "" {
			if len(out) > 0 {
				return result{Items: out, URL: page, Evidence: ev, Note: note + "; partial"}
			}
			return result{URL: page, Evidence: ev, Note: note}
		}
		var r struct {
			Items []struct {
				AnswerID   int      `json:"answer_id"`
				QuestionID int      `json:"question_id"`
				Title      string   `json:"title"`
				Body       string   `json:"body"`
				Score      int      `json:"score"`
				Created    int64    `json:"creation_date"`
				Tags       []string `json:"tags"`
				Link       string   `json:"link"`
				AnswerCnt  int      `json:"answer_count"`
			} `json:"items"`
		}
		if !decode(body, &r) {
			continue
		}
		for _, it := range r.Items {
			p := models.Post{Platform: "Stack Overflow", Handle: id, Time: utc(time.Unix(it.Created, 0)), Likes: it.Score, Replies: it.AnswerCnt, Tags: uniq(it.Tags), Links: links(it.Body)}
			if kind == "answers" {
				p.Kind, p.ID, p.URL = "answer", itoa(it.AnswerID), "https://stackoverflow.com/a/"+itoa(it.AnswerID)
				p.ReplyTo = "https://stackoverflow.com/q/" + itoa(it.QuestionID)
			} else {
				p.Kind, p.ID, p.URL = "question", itoa(it.QuestionID), firstText(it.Link, "https://stackoverflow.com/q/"+itoa(it.QuestionID))
			}
			p.Text = clip(strings.TrimSpace(plain(it.Title)+"\n"+plain(it.Body)), maxText)
			out = append(out, p)
		}
	}
	return result{Items: out, URL: page, Evidence: ev}
}

// ------------------------------------------------------------------------------------------------------------------ Lemmy

// lemmy reads user@instance: a Lemmy account lives on one server, so the server must be named.
func lemmy(ctx context.Context, c *httpx.Client, handle string) result {
	name, host, ok := strings.Cut(strings.TrimPrefix(handle, "@"), "@")
	if !ok || !plainName.MatchString(name) || !strings.Contains(host, ".") {
		return result{Note: "a Lemmy account is written name@server, for example someone@lemmy.world"}
	}
	host = strings.ToLower(host)
	page := "https://" + host + "/u/" + name
	if media.CheckURL(ctx, "https://"+host) != nil {
		return result{URL: page, Note: "that Lemmy server name could not be used"}
	}
	sp := &spacer{}
	sp.wait(ctx)
	body, ev, note := readPage(ctx, c, lemmyBase(host)+"/api/v3/user?username="+url.QueryEscape(name)+"&sort=New&limit=50", "postslemmy", "Lemmy account")
	if note != "" {
		return result{URL: page, Evidence: ev, Note: note}
	}
	var r struct {
		Posts []struct {
			Post struct {
				ID        int    `json:"id"`
				Name      string `json:"name"`
				URL       string `json:"url"`
				Body      string `json:"body"`
				Published string `json:"published"`
				APID      string `json:"ap_id"`
			} `json:"post"`
			Counts struct {
				Score    int `json:"score"`
				Comments int `json:"comments"`
			} `json:"counts"`
			Community struct {
				Name string `json:"name"`
			} `json:"community"`
		} `json:"posts"`
		Comments []struct {
			Comment struct {
				ID        int    `json:"id"`
				Content   string `json:"content"`
				Published string `json:"published"`
				APID      string `json:"ap_id"`
			} `json:"comment"`
			Counts struct {
				Score int `json:"score"`
			} `json:"counts"`
			Post struct {
				APID string `json:"ap_id"`
			} `json:"post"`
			Community struct {
				Name string `json:"name"`
			} `json:"community"`
		} `json:"comments"`
	}
	if !decode(body, &r) {
		return result{URL: page, Evidence: ev, Note: "the server answered with something unreadable: nothing was read"}
	}
	var out []models.Post
	for _, p := range r.Posts {
		q := models.Post{Platform: "Lemmy", Handle: name + "@" + host, ID: itoa(p.Post.ID), URL: firstText(p.Post.APID, p.Post.URL), Time: parseTime(p.Post.Published), Kind: "post",
			Text: clip(strings.TrimSpace(p.Post.Name+"\n"+p.Post.Body), maxText), Likes: p.Counts.Score, Replies: p.Counts.Comments, Links: links(p.Post.Body)}
		if p.Community.Name != "" {
			q.Tags = []string{p.Community.Name}
		}
		if p.Post.URL != "" {
			q.Links = append(q.Links, p.Post.URL)
		}
		out = append(out, q)
	}
	for _, cm := range r.Comments {
		q := models.Post{Platform: "Lemmy", Handle: name + "@" + host, ID: itoa(cm.Comment.ID), URL: cm.Comment.APID, Time: parseTime(cm.Comment.Published), Kind: "comment",
			Text: clip(cm.Comment.Content, maxText), Likes: cm.Counts.Score, ReplyTo: cm.Post.APID, Links: links(cm.Comment.Content)}
		if cm.Community.Name != "" {
			q.Tags = []string{cm.Community.Name}
		}
		out = append(out, q)
	}
	if len(out) > maxPosts {
		out = out[:maxPosts]
	}
	return result{Items: out, URL: page, Evidence: ev}
}

// -------------------------------------------------------------------------------------------------------------- Wikipedia

// wikipedia lists an editor's recent contributions: what pages they changed, when, and the edit summary they wrote. The
// language edition may be named (name@de.wikipedia.org); English is the default.
func wikipedia(ctx context.Context, c *httpx.Client, handle string) result {
	name, host, _ := strings.Cut(strings.TrimPrefix(handle, "@"), "@")
	lang := "en"
	if host != "" {
		l, rest, _ := strings.Cut(strings.ToLower(host), ".")
		if rest != "wikipedia.org" || !wikiLang.MatchString(l) {
			return result{Note: "a Wikipedia edition is written name@de.wikipedia.org (or leave it out for English)"}
		}
		lang = l
	}
	if !plainName.MatchString(strings.ReplaceAll(name, " ", "_")) {
		return result{Note: "not a Wikipedia user name"}
	}
	page := wikiBase(lang) + "/wiki/Special:Contributions/" + url.PathEscape(name)
	sp := &spacer{}
	sp.wait(ctx)
	body, ev, note := readPage(ctx, c, wikiBase(lang)+"/w/api.php?action=query&list=usercontribs&format=json&uclimit=100&ucprop=title%7Ctimestamp%7Ccomment%7Cids%7Csizediff&ucuser="+url.QueryEscape(name), "postswikipedia", "Wikipedia editor")
	if note != "" {
		return result{URL: page, Evidence: ev, Note: note}
	}
	var r struct {
		Query struct {
			Contribs []struct {
				Title     string `json:"title"`
				Timestamp string `json:"timestamp"`
				Comment   string `json:"comment"`
				RevID     int    `json:"revid"`
				SizeDiff  int    `json:"sizediff"`
			} `json:"usercontribs"`
		} `json:"query"`
		Error *struct {
			Code string `json:"code"`
			Info string `json:"info"`
		} `json:"error"`
	}
	if !decode(body, &r) {
		return result{URL: page, Evidence: ev, Note: "Wikipedia answered with something unreadable: nothing was read"}
	}
	if r.Error != nil { // HTTP 200 with an error body (ratelimited, readonly…): a refusal, not an empty account
		return result{URL: page, Evidence: ev, Note: "Wikipedia refused the request (" + r.Error.Code + "): not collected"}
	}
	var out []models.Post
	for _, ct := range r.Query.Contribs {
		text := "edited “" + ct.Title + "”"
		if ct.Comment != "" {
			text += ": " + ct.Comment
		}
		out = append(out, models.Post{Platform: "Wikipedia", Handle: name, ID: itoa(ct.RevID), URL: wikiBase(lang) + "/w/index.php?oldid=" + itoa(ct.RevID), Time: parseTime(ct.Timestamp), Kind: "edit",
			Text: clip(text, maxText), Lang: lang})
	}
	if len(out) == 0 {
		return result{URL: page, Evidence: ev, Note: "no account with this name, or it has made no public edits"}
	}
	return result{Items: out, URL: page, Evidence: ev}
}
