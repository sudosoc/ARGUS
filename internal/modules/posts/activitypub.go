// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

// Fediverse posts through ActivityPub.
//
// Not every fediverse server speaks Mastodon's API: Pixelfed, PeerTube, Misskey and its forks, and Mastodon servers that keep
// their API for signed-in users, still publish each account's public activity the way servers send it to each other, as an
// ActivityPub outbox. When a name@server could not be read through the Mastodon API, the account is looked up with WebFinger (or
// at its profile address, asking for ActivityPub JSON), and the first pages of its outbox are read: the public posts, articles,
// videos and pictures it created become posts, like those of any other place.
//
// Only plain, unsigned requests are made. A server that answers only requests signed by another server (HTTP 401 or 403,
// "authorized fetch") is not read, and the result says so. Only items addressed to the public are kept; a reshare of someone
// else's item (Announce) is kept as a boost only when the server includes the item, and the account's own items announced by a
// PeerTube channel are fetched, on the same server only, a bounded number of times.

const (
	apAccept        = `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`
	apPublic        = "https://www.w3.org/ns/activitystreams#Public"
	maxOutboxPages  = 4  // outbox pages read per account
	maxApFetches    = 20 // items fetched one by one when a page names them without including them
	maxActorAddress = 2  // profile addresses tried when WebFinger gives no actor
)

// apObject is the part of an ActivityPub object or activity that is used here.
type apObject struct {
	ID           string            `json:"id"`
	Type         json.RawMessage   `json:"type"`
	Actor        json.RawMessage   `json:"actor"`
	AttributedTo json.RawMessage   `json:"attributedTo"`
	Object       json.RawMessage   `json:"object"`
	Published    string            `json:"published"`
	URL          json.RawMessage   `json:"url"`
	Name         string            `json:"name"`
	Summary      string            `json:"summary"`
	Content      string            `json:"content"`
	ContentMap   map[string]string `json:"contentMap"`
	InReplyTo    json.RawMessage   `json:"inReplyTo"`
	Sensitive    bool              `json:"sensitive"`
	To           json.RawMessage   `json:"to"`
	Cc           json.RawMessage   `json:"cc"`
	Tag          json.RawMessage   `json:"tag"`
	Attachment   json.RawMessage   `json:"attachment"`

	// actor and collection fields
	PreferredUsername string            `json:"preferredUsername"`
	Outbox            string            `json:"outbox"`
	Noindex           bool              `json:"noindex"`
	First             json.RawMessage   `json:"first"`
	Next              json.RawMessage   `json:"next"`
	OrderedItems      []json.RawMessage `json:"orderedItems"`
	Items             []json.RawMessage `json:"items"`
}

// apResult is what reading one account's outbox gave.
type apResult struct {
	found    bool // an actor answered (the account exists and speaks ActivityPub)
	signed   int  // the HTTP status of a server that answers only signed requests, 0 otherwise
	items    []models.Post
	profile  string
	platform string
	note     string
}

// apState carries one read: the spacing of requests and the bound on fetching single items.
type apState struct {
	c       *httpx.Client
	sp      *spacer
	fetches int
	host    string // the actor's server: single items are fetched only from here
}

// activityPub reads name@host's public posts from its ActivityPub outbox.
func activityPub(ctx context.Context, c *httpx.Client, sp *spacer, name, host string) apResult {
	st := &apState{c: c, sp: sp}
	actor, actorURL, code := st.resolve(ctx, name, host)
	if actor == nil {
		if code == 401 || code == 403 {
			return apResult{signed: code}
		}
		return apResult{}
	}
	res := apResult{found: true, profile: firstURL(actor.URL, actorURL)}
	if actor.Noindex {
		res.note = "the account asked not to be indexed (noindex): not collected"
		return res
	}
	if u, err := url.Parse(actorURL); err == nil {
		st.host = strings.ToLower(u.Host)
	}
	res.platform = st.software(ctx, actorURL)
	handle := name + "@" + host
	if actor.Outbox == "" {
		res.note = "the account publishes no outbox"
		return res
	}
	page, code := st.get(ctx, actor.Outbox)
	if page == nil {
		if code == 401 || code == 403 {
			res.signed = code
		} else {
			res.note = "the account's outbox could not be read" + httpNote(code)
		}
		return res
	}
	seen := map[string]bool{}
	for n := 0; n < maxOutboxPages && page != nil && len(res.items) < maxPosts; n++ {
		items := append(page.OrderedItems, page.Items...)
		if n == 0 && len(items) == 0 { // the collection itself: its first page is embedded or named
			var fc int
			page, fc = st.follow(ctx, page.First)
			if page == nil {
				apStopped(&res, fc)
				break
			}
			items = append(page.OrderedItems, page.Items...)
		}
		for _, raw := range items {
			if len(res.items) >= maxPosts {
				break
			}
			if p, ok := st.post(ctx, raw, actorURL, res.platform, handle); ok && !seen[p.ID] {
				seen[p.ID] = true
				res.items = append(res.items, p)
			}
		}
		if n+1 >= maxOutboxPages || len(res.items) >= maxPosts {
			break
		}
		var nc int
		page, nc = st.follow(ctx, page.Next)
		if page == nil {
			apStopped(&res, nc)
		}
	}
	return res
}

// apStopped records why a later outbox page could not be read (code 0 = the collection simply ends): a server that began to refuse
// unsigned requests is "signed", anything else is a gap note, so a failure is never read as "no public items".
func apStopped(res *apResult, code int) {
	switch {
	case code == 0:
	case code == 401 || code == 403:
		res.signed = code
	case code != 404:
		res.note = "the outbox stopped answering" + httpNote(code) + ": partial"
	}
}

// resolve finds the account's actor: WebFinger first, then its profile addresses asked for ActivityPub JSON. code is the last
// HTTP status seen, so a server that refuses unsigned requests can be told from one that has no such account.
func (st *apState) resolve(ctx context.Context, name, host string) (*apObject, string, int) {
	base := mastodonBase(host)
	var wf struct {
		Links []struct {
			Rel  string `json:"rel"`
			Type string `json:"type"`
			Href string `json:"href"`
		} `json:"links"`
	}
	code := 0
	if st.sp.wait(ctx) {
		resp, err := st.c.Do(ctx, httpx.Request{URL: base + "/.well-known/webfinger?resource=" + url.QueryEscape("acct:"+name+"@"+host), Timeout: 20 * time.Second, MaxBody: 1 << 20, NoRetry: true,
			Headers: map[string]string{"Accept": "application/jrd+json, application/json"}})
		if err == nil {
			code = resp.StatusCode
			if resp.StatusCode == 200 && json.Unmarshal(resp.Body, &wf) == nil {
				for _, l := range wf.Links {
					if l.Rel == "self" && (strings.Contains(l.Type, "activity+json") || strings.Contains(l.Type, "ld+json")) && l.Href != "" {
						if a, c := st.get(ctx, l.Href); a != nil && isActor(a) {
							return a, firstNonEmpty(a.ID, l.Href), c
						} else if c != 0 {
							code = c
						}
						break
					}
				}
			}
		}
	}
	for i, p := range []string{"/@" + name, "/users/" + name} {
		if i >= maxActorAddress {
			break
		}
		a, c := st.get(ctx, base+p)
		if a != nil && isActor(a) {
			return a, firstNonEmpty(a.ID, base+p), c
		}
		if c != 0 {
			code = c
		}
	}
	return nil, "", code
}

// get fetches one ActivityPub document, unsigned. A server-given address is checked first: public hosts only.
func (st *apState) get(ctx context.Context, u string) (*apObject, int) {
	if u == "" || !st.sp.wait(ctx) {
		return nil, 0
	}
	if media.CheckURL(ctx, u) != nil {
		return nil, 0
	}
	resp, err := st.c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second, MaxBody: 4 << 20, NoRetry: true, PublicOnly: true, Headers: map[string]string{"Accept": apAccept}})
	if err != nil {
		return nil, 0
	}
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode
	}
	var o apObject
	if json.Unmarshal(resp.Body, &o) != nil {
		return nil, resp.StatusCode
	}
	return &o, 200
}

// follow reads the page a "first" or "next" names: an address, or the page itself embedded.
func (st *apState) follow(ctx context.Context, raw json.RawMessage) (*apObject, int) {
	if s := rawString(raw); s != "" {
		return st.get(ctx, s)
	}
	var o apObject
	if len(raw) > 0 && raw[0] == '{' && json.Unmarshal(raw, &o) == nil {
		if len(o.OrderedItems)+len(o.Items) == 0 && o.ID != "" {
			return st.get(ctx, o.ID)
		}
		return &o, 200
	}
	return nil, 0
}

// software asks the server's NodeInfo which software it runs, for the platform name ("Fediverse" when it does not say).
func (st *apState) software(ctx context.Context, actorURL string) string {
	u, err := url.Parse(actorURL)
	if err != nil || u.Host == "" {
		return "Fediverse"
	}
	base := u.Scheme + "://" + u.Host
	var idx struct {
		Links []struct {
			Rel  string `json:"rel"`
			Href string `json:"href"`
		} `json:"links"`
	}
	if !st.getJSON(ctx, base+"/.well-known/nodeinfo", &idx) {
		return "Fediverse"
	}
	for _, l := range idx.Links {
		if !strings.Contains(l.Rel, "nodeinfo.diaspora.software/ns/schema") {
			continue
		}
		var ni struct {
			Software struct {
				Name string `json:"name"`
			} `json:"software"`
		}
		if st.getJSON(ctx, l.Href, &ni) {
			return platformName(ni.Software.Name)
		}
		break
	}
	return "Fediverse"
}

func (st *apState) getJSON(ctx context.Context, u string, out any) bool {
	if !st.sp.wait(ctx) || media.CheckURL(ctx, u) != nil {
		return false
	}
	resp, err := st.c.Do(ctx, httpx.Request{URL: u, Timeout: 15 * time.Second, MaxBody: 1 << 20, NoRetry: true, PublicOnly: true, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil || resp.StatusCode != 200 {
		return false
	}
	return json.Unmarshal(resp.Body, out) == nil
}

// platformNames spells the fediverse software NodeInfo reports.
var platformNames = map[string]string{
	"mastodon": "Mastodon", "pixelfed": "Pixelfed", "peertube": "PeerTube", "misskey": "Misskey", "akkoma": "Akkoma",
	"pleroma": "Pleroma", "gotosocial": "GoToSocial", "sharkey": "Sharkey", "firefish": "Firefish", "iceshrimp": "Iceshrimp",
	"friendica": "Friendica", "hometown": "Mastodon", "glitchsoc": "Mastodon", "writefreely": "WriteFreely", "funkwhale": "Funkwhale",
}

func platformName(software string) string {
	s := strings.ToLower(strings.TrimSpace(software))
	if n, ok := platformNames[s]; ok {
		return n
	}
	if s == "" || !isWord(s) {
		return "Fediverse"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func isWord(s string) bool {
	if len(s) > 24 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// post turns one outbox item into a post: a public Create of a note, article, video, picture or page, the account's own item
// announced by it (PeerTube), or a boost the server includes whole.
func (st *apState) post(ctx context.Context, raw json.RawMessage, actorURL, platform, handle string) (models.Post, bool) {
	var act apObject
	if json.Unmarshal(raw, &act) != nil {
		if s := rawString(raw); s != "" && st.fetches < maxApFetches && st.sameHost(s) { // an item named by its address
			st.fetches++
			o, _ := st.get(ctx, s)
			if o == nil {
				return models.Post{}, false
			}
			act = *o
		} else {
			return models.Post{}, false
		}
	}
	kind := ""
	switch typeOf(act.Type) {
	case "Create":
		kind = "post"
	case "Announce":
		kind = "boost"
	default:
		if contentType(typeOf(act.Type)) { // some servers list the objects themselves
			if !public(act.To, act.Cc) {
				return models.Post{}, false
			}
			return apPost(act, act, "post", platform, handle)
		}
		return models.Post{}, false
	}
	if !public(act.To, act.Cc) {
		return models.Post{}, false
	}
	obj, ok := st.object(ctx, act.Object)
	if !ok || !contentType(typeOf(obj.Type)) {
		return models.Post{}, false
	}
	if kind == "boost" {
		if attributedTo(obj.AttributedTo, actorURL) || st.sameHost(obj.ID) && typeOf(obj.Type) == "Video" { // PeerTube announces the account's own videos from its channel
			kind = "post"
		}
	}
	if kind == "post" && !public(obj.To, obj.Cc) && len(obj.To)+len(obj.Cc) > 0 {
		return models.Post{}, false
	}
	return apPost(act, obj, kind, platform, handle)
}

// object returns an activity's object: included, or fetched from the actor's own server within the bound.
func (st *apState) object(ctx context.Context, raw json.RawMessage) (apObject, bool) {
	if s := rawString(raw); s != "" {
		if st.fetches >= maxApFetches || !st.sameHost(s) {
			return apObject{}, false
		}
		st.fetches++
		o, _ := st.get(ctx, s)
		if o == nil {
			return apObject{}, false
		}
		return *o, true
	}
	var o apObject
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &o) != nil {
		return apObject{}, false
	}
	return o, true
}

func (st *apState) sameHost(u string) bool {
	p, err := url.Parse(u)
	return err == nil && st.host != "" && strings.EqualFold(p.Host, st.host)
}

// apPost builds the post from an activity and its object.
func apPost(act, obj apObject, kind, platform, handle string) (models.Post, bool) {
	text := plain(obj.Content)
	if text == "" && len(obj.ContentMap) > 0 {
		for _, v := range obj.ContentMap {
			text = plain(v)
			break
		}
	}
	t := typeOf(obj.Type)
	switch {
	case t == "Article" || t == "Video" || t == "Page":
		if obj.Name != "" {
			text = strings.TrimSpace(obj.Name + "\n" + text)
		}
	case obj.Summary != "" && (obj.Sensitive || t == "Note"):
		text = "[" + plain(obj.Summary) + "] " + text
	}
	if t == "Video" && kind == "post" {
		kind = "video"
	}
	if kind == "post" && rawString(obj.InReplyTo) != "" {
		kind = "reply"
	}
	when := firstNonEmpty(obj.Published, act.Published)
	if kind == "boost" { // a boost is dated by the Announce, not by the note it shares
		when = firstNonEmpty(act.Published, obj.Published)
	}
	ts, err := time.Parse(time.RFC3339, when)
	if err != nil {
		return models.Post{}, false
	}
	id := firstNonEmpty(obj.ID, act.ID)
	if id == "" {
		return models.Post{}, false
	}
	p := models.Post{Platform: platform, Handle: handle, ID: id, URL: firstURL(obj.URL, id), Time: utc(ts), Kind: kind, Text: clip(text, maxText), Links: links(text)}
	if len(obj.ContentMap) == 1 {
		for k := range obj.ContentMap {
			p.Lang = k
		}
	}
	if kind == "boost" {
		p.Author = rawString(firstRaw(obj.AttributedTo))
	}
	var tags []struct {
		Type string `json:"type"`
		Name string `json:"name"`
		Href string `json:"href"`
	}
	if json.Unmarshal(obj.Tag, &tags) == nil {
		for _, tg := range tags {
			switch tg.Type {
			case "Hashtag":
				p.Tags = append(p.Tags, strings.ToLower(strings.TrimPrefix(tg.Name, "#")))
			case "Mention":
				p.Mentions = append(p.Mentions, strings.TrimPrefix(tg.Name, "@"))
			}
		}
	}
	var atts []struct {
		Type      string          `json:"type"`
		MediaType string          `json:"mediaType"`
		URL       json.RawMessage `json:"url"`
	}
	if json.Unmarshal(obj.Attachment, &atts) == nil {
		for _, a := range atts {
			if len(p.Media) >= maxMedia {
				break
			}
			if a.Type == "Image" || strings.HasPrefix(a.MediaType, "image/") || (a.Type == "Document" && a.MediaType == "") {
				if u := firstURL(a.URL, ""); u != "" {
					p.Media = append(p.Media, u)
				}
			}
		}
	}
	p.Tags, p.Mentions = uniq(p.Tags), uniq(p.Mentions)
	return p, true
}

// contentType says whether an object type is something a person publishes.
func contentType(t string) bool {
	switch t {
	case "Note", "Article", "Video", "Image", "Page", "Question", "Audio":
		return true
	}
	return false
}

func isActor(o *apObject) bool {
	switch typeOf(o.Type) {
	case "Person", "Service", "Group", "Organization", "Application":
		return o.ID != ""
	}
	return false
}

// public says whether the addressing includes the public collection (Mastodon's public and unlisted posts do).
func public(to, cc json.RawMessage) bool {
	for _, raw := range []json.RawMessage{to, cc} {
		for _, a := range rawStrings(raw) {
			if a == apPublic || a == "as:Public" || a == "Public" {
				return true
			}
		}
	}
	return false
}

func attributedTo(raw json.RawMessage, actor string) bool {
	for _, a := range rawStrings(raw) {
		if strings.EqualFold(a, actor) {
			return true
		}
	}
	var objs []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &objs) == nil {
		for _, o := range objs {
			if strings.EqualFold(o.ID, actor) {
				return true
			}
		}
	}
	return false
}

// typeOf reads "type", which may be a string or a list of strings.
func typeOf(raw json.RawMessage) string {
	l := rawStrings(raw)
	if len(l) > 0 {
		return l[0]
	}
	return ""
}

func rawString(raw json.RawMessage) string {
	var s string
	if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

// rawStrings reads a field that may be one string or a list of strings (other entries are skipped).
func rawStrings(raw json.RawMessage) []string {
	if s := rawString(raw); s != "" {
		return []string{s}
	}
	var l []json.RawMessage
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	var out []string
	for _, x := range l {
		if s := rawString(x); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// firstRaw returns the first entry of a list, or the value itself.
func firstRaw(raw json.RawMessage) json.RawMessage {
	var l []json.RawMessage
	if len(raw) > 0 && raw[0] == '[' && json.Unmarshal(raw, &l) == nil && len(l) > 0 {
		return l[0]
	}
	return raw
}

// firstURL reads a "url" field (a string, a Link object or a list of them) and prefers a web page; def when there is none.
func firstURL(raw json.RawMessage, def string) string {
	if s := rawString(raw); s != "" {
		return s
	}
	var links []struct {
		Href      string `json:"href"`
		MediaType string `json:"mediaType"`
	}
	var one struct {
		Href      string `json:"href"`
		MediaType string `json:"mediaType"`
	}
	if json.Unmarshal(raw, &links) != nil {
		if json.Unmarshal(raw, &one) != nil || one.Href == "" {
			return firstString(rawStrings(raw), def)
		}
		links = append(links, one)
	}
	for _, l := range links {
		if (l.MediaType == "" || l.MediaType == "text/html") && l.Href != "" {
			return l.Href
		}
	}
	return firstString(rawStrings(raw), def)
}

func firstString(l []string, def string) string {
	if len(l) > 0 {
		return l[0]
	}
	return def
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

func httpNote(code int) string {
	if code == 0 {
		return ""
	}
	return " (HTTP " + itoa(code) + ")"
}
