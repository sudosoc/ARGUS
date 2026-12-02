// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func client(t *testing.T) *httpx.Client {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func fast(t *testing.T) {
	t.Helper()
	media.AllowPrivateHostsForTests(true)
	old := pause
	pause = 0
	t.Cleanup(func() { media.AllowPrivateHostsForTests(false); pause = old })
}

func TestMastodonCopiesPublicPostsAndRespectsNoindex(t *testing.T) {
	fast(t)
	noindex := false
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/accounts/lookup"):
			fmt.Fprintf(w, `{"id":"7","url":"https://m.example/@ann","noindex":%v}`, noindex)
		case strings.HasSuffix(r.URL.Path, "/statuses"):
			fmt.Fprint(w, `[
			 {"id":"3","created_at":"2026-03-02T10:00:00Z","url":"https://m.example/@ann/3","language":"en","favourites_count":4,"reblogs_count":1,"replies_count":2,"visibility":"public",
			  "content":"<p>Hello <a href=\"x\">#DFIR</a> folks<br>see https://example.org/a.</p>","tags":[{"name":"DFIR"}],"mentions":[{"acct":"bob@m.example"}],
			  "media_attachments":[{"type":"image","url":"https://m.example/i.png","preview_url":"https://m.example/p.png"}],"account":{"acct":"ann"}},
			 {"id":"2","created_at":"2026-03-01T10:00:00Z","in_reply_to_id":"1","visibility":"public","content":"<p>a reply</p>","account":{"acct":"ann"}},
			 {"id":"1","created_at":"2026-02-01T10:00:00Z","visibility":"private","content":"<p>followers only</p>","account":{"acct":"ann"}},
			 {"id":"9","created_at":"2026-02-02T10:00:00Z","visibility":"public","content":"","reblog":{"id":"8","content":"<p>original</p>","account":{"acct":"carol@x.example"}},"account":{"acct":"ann"}}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldHosts, oldBase := mastodonHosts, mastodonBase
	mastodonHosts, mastodonBase = []string{"test.example"}, func(string) string { return srv.URL }
	defer func() { mastodonHosts, mastodonBase = oldHosts, oldBase }()

	items, profile, note := mastodon(context.Background(), client(t), "ann")
	if note != "" || profile != "https://m.example/@ann" || len(items) != 3 {
		t.Fatalf("items=%d profile=%q note=%q", len(items), profile, note)
	}
	p := items[0]
	if p.Kind != "post" || p.Text != "Hello #DFIR folks\nsee https://example.org/a." || len(p.Tags) != 1 || p.Tags[0] != "dfir" || len(p.Links) != 1 || p.Links[0] != "https://example.org/a" || len(p.Media) != 1 || p.Likes != 4 {
		t.Errorf("post not copied properly: %+v", p)
	}
	if items[1].Kind != "reply" || items[2].Kind != "boost" || items[2].Author != "carol@x.example" || items[2].Text != "original" {
		t.Errorf("reply/boost: %+v %+v", items[1], items[2])
	}
	for _, it := range items {
		if strings.Contains(it.Text, "followers only") {
			t.Error("a non-public post was copied")
		}
	}

	noindex, calls = true, 0
	items, _, note = mastodon(context.Background(), client(t), "ann")
	if len(items) != 0 || !strings.Contains(note, "noindex") || calls != 1 {
		t.Errorf("noindex account must not be collected: items=%d note=%q calls=%d", len(items), note, calls)
	}
}

func TestBlueskyCopiesFeedAndHonoursLoggedOutOptOut(t *testing.T) {
	fast(t)
	optOut := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/app.bsky.actor.getProfile":
			labels := `[]`
			if optOut {
				labels = `[{"val":"!no-unauthenticated"}]`
			}
			fmt.Fprintf(w, `{"did":"did:plc:abc","handle":"ann.bsky.social","labels":%s}`, labels)
		case "/xrpc/app.bsky.feed.getAuthorFeed":
			fmt.Fprint(w, `{"feed":[
			 {"post":{"uri":"at://did:plc:abc/app.bsky.feed.post/3k1","author":{"handle":"ann.bsky.social"},"likeCount":5,
			   "record":{"text":"Writing about #osint with @bob.example.com https://example.org/x","createdAt":"2026-05-01T12:00:00Z","langs":["en"],
			    "facets":[{"features":[{"$type":"app.bsky.richtext.facet#tag","tag":"osint"}]},{"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://example.org/x"}]}]},
			   "embed":{"images":[{"fullsize":"https://cdn.example/i.jpg"}]}}},
			 {"post":{"uri":"at://did:plc:xyz/app.bsky.feed.post/3k2","author":{"handle":"dina.example"},"record":{"text":"original","createdAt":"2026-04-01T12:00:00Z"}},"reason":{"$type":"app.bsky.feed.defs#reasonRepost"}},
			 {"post":{"uri":"at://did:plc:abc/app.bsky.feed.post/3k3","author":{"handle":"ann.bsky.social"},"record":{"text":"a reply","createdAt":"2026-03-01T12:00:00Z"}},"reply":{"parent":{"author":{"handle":"bob.example.com"}}}}]}`)
		}
	}))
	defer srv.Close()
	old := blueskyAPI
	blueskyAPI = srv.URL + "/xrpc"
	defer func() { blueskyAPI = old }()

	items, profile, note := bluesky(context.Background(), client(t), "ann")
	if note != "" || profile != "https://bsky.app/profile/ann.bsky.social" || len(items) != 3 {
		t.Fatalf("items=%d profile=%q note=%q", len(items), profile, note)
	}
	p := items[0]
	if p.Kind != "post" || p.Lang != "en" || len(p.Tags) != 1 || p.Tags[0] != "osint" || len(p.Mentions) != 1 || p.Mentions[0] != "bob.example.com" || len(p.Media) != 1 || p.Likes != 5 ||
		p.URL != "https://bsky.app/profile/ann.bsky.social/post/3k1" {
		t.Errorf("post: %+v", p)
	}
	if items[1].Kind != "boost" || items[1].Author != "dina.example" || items[2].Kind != "reply" || items[2].ReplyTo != "bob.example.com" {
		t.Errorf("boost/reply: %+v %+v", items[1], items[2])
	}
	optOut = true
	items, _, note = bluesky(context.Background(), client(t), "ann")
	if len(items) != 0 || !strings.Contains(note, "asked not to be shown") {
		t.Errorf("an account that asked not to be shown to logged-out viewers must not be collected: %d %q", len(items), note)
	}
}

func TestGitHubEventsAndRepos(t *testing.T) {
	fast(t)
	limited := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limited {
			w.WriteHeader(403)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/events/public"):
			fmt.Fprint(w, `[
			 {"id":"1","type":"PushEvent","created_at":"2026-06-01T10:00:00Z","repo":{"name":"ann/tool"},"payload":{"commits":[{"sha":"abc","message":"Fix parser\n\nlong body"}]}},
			 {"id":"2","type":"IssueCommentEvent","created_at":"2026-06-02T10:00:00Z","repo":{"name":"org/x"},"payload":{"comment":{"body":"Thanks, works","html_url":"https://github.com/org/x/issues/1#c"}}},
			 {"id":"3","type":"WatchEvent","created_at":"2026-06-03T10:00:00Z","repo":{"name":"org/y"},"payload":{}},
			 {"id":"4","type":"MemberEvent","created_at":"2026-06-03T10:00:00Z","repo":{"name":"org/z"},"payload":{}}]`)
		case strings.HasSuffix(r.URL.Path, "/repos"):
			fmt.Fprint(w, `[{"name":"tool","full_name":"ann/tool","description":"A DFIR helper","html_url":"https://github.com/ann/tool","language":"Go","topics":["dfir","osint"],"stargazers_count":12,"pushed_at":"2026-06-01T10:00:00Z"}]`)
		}
	}))
	defer srv.Close()
	old := githubAPI
	githubAPI = srv.URL
	defer func() { githubAPI = old }()

	items, profile, note := github(context.Background(), client(t), "ann")
	if note != "" || profile != "https://github.com/ann" || len(items) != 4 {
		t.Fatalf("items=%d profile=%q note=%q: %+v", len(items), profile, note, items)
	}
	kinds := map[string]int{}
	for _, it := range items {
		kinds[it.Kind]++
	}
	if kinds["commit"] != 1 || kinds["comment"] != 1 || kinds["star"] != 1 || kinds["repo"] != 1 {
		t.Errorf("kinds %v", kinds)
	}
	limited = true
	items, _, note = github(context.Background(), client(t), "ann")
	if len(items) != 0 || !strings.Contains(note, "refused") {
		t.Errorf("rate limit must be reported, not hidden: %d %q", len(items), note)
	}
}

func TestRedditSkipsAdultAndReportsRefusal(t *testing.T) {
	fast(t)
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse {
			w.WriteHeader(403)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/submitted.json") {
			fmt.Fprint(w, `{"data":{"children":[
			 {"data":{"id":"a","created_utc":1780000000,"subreddit":"golang","permalink":"/r/golang/comments/a/x/","title":"My tool","selftext":"details","score":10,"num_comments":2,"url":"https://i.redd.it/p.png"}},
			 {"data":{"id":"b","created_utc":1780000100,"subreddit":"nsfwthing","permalink":"/r/n/comments/b/x/","title":"adult","over_18":true}}]}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"children":[{"data":{"id":"c","created_utc":1780000200,"subreddit":"netsec","permalink":"/r/netsec/comments/c/x/d/","body":"good point https://example.org/z"}}]}}`)
	}))
	defer srv.Close()
	old := redditBase
	redditBase = srv.URL
	defer func() { redditBase = old }()

	items, _, note := reddit(context.Background(), client(t), "ann")
	if len(items) != 2 || !strings.Contains(note, "adult") {
		t.Fatalf("items=%d note=%q", len(items), note)
	}
	if items[0].Tags[0] != "r/golang" || len(items[0].Media) != 1 || items[1].Kind != "comment" || len(items[1].Links) != 1 {
		t.Errorf("%+v", items)
	}
	refuse = true
	items, _, note = reddit(context.Background(), client(t), "ann")
	if len(items) != 0 || !strings.Contains(note, "did not show") {
		t.Errorf("a refusal must be reported: %d %q", len(items), note)
	}
}

func TestOnlyTypedUsernamesAreUsedAndOptIn(t *testing.T) {
	s := New()[0]
	if !s.OptIn() {
		t.Error("posts collectors must be opt-in")
	}
	// derived aliases are guesses: never used
	tg := models.Target{Aliases: []string{"guess1", "guess2"}}
	if s.CanRun(tg) {
		t.Error("must not run on derived aliases")
	}
	tg = models.Target{Username: "ann", Alias: "ann", Aliases: []string{"guess"}}
	if got := handles(tg); len(got) != 1 || got[0] != "ann" {
		t.Errorf("handles %v", got)
	}
	// name@server names an instance, so only Mastodon can use it
	tg = models.Target{Username: "ann@infosec.exchange"}
	if !New()[0].CanRun(tg) || New()[1].CanRun(tg) {
		t.Error("user@server is for Mastodon only")
	}
}

func TestScanEmitsOneFindingPerAccountWithItems(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/events/public"):
			fmt.Fprint(w, `[{"id":"3","type":"WatchEvent","created_at":"2026-06-03T10:00:00Z","repo":{"name":"org/y"},"payload":{}}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	old := githubAPI
	githubAPI = srv.URL
	defer func() { githubAPI = old }()
	c := client(t)
	wp := pool.New(4, 8)
	defer wp.Close()
	var got []models.Finding
	err := New()[2].Scan(context.Background(), models.Target{Username: "ann"}, scanner.Deps{HTTP: c, Pool: wp}, func(f models.Finding) { got = append(got, f) })
	if err != nil || len(got) != 1 {
		t.Fatalf("err=%v findings=%d", err, len(got))
	}
	f := got[0]
	if f.Status != models.StatusFound || len(f.Posts) != 1 || f.PostSource == nil || f.PostSource.Count != 1 || f.PostSource.Newest != "2026-06-03T10:00:00Z" || f.Category != "posts" {
		t.Errorf("%+v", f)
	}
	_ = time.Now
}

const igJSON = `{"user":"lhassan","profile":{"userid":123,"username":"lhassan","full_name":"Layla Hassan","biography":"Security engineer. Mail: layla@example-lab.org","followers":1200,"followees":300,"mediacount":87,"igtvcount":2,"is_private":false,"is_verified":true,"external_url":"https://layla.example","business_category_name":"Education","is_business_account":true,"profile_pic_url":"https://cdn.example/p.jpg","has_public_story":true},
"posts":[{"shortcode":"AbC1","date":"2026-05-01T10:00:00Z","caption":"Conference day #dfir with @sam.example https://example.org/talk","hashtags":["DFIR"],"mentions":["sam.example"],"likes":55,"comments":4,"url":"https://cdn.example/1.jpg","more_media":["https://cdn.example/1b.jpg","https://cdn.example/1c.jpg"],"is_video":false,"typename":"GraphImage","mediacount":1,"location":{"name":"Cairo, Egypt","lat":30.04,"lng":31.23},"tagged":["omar.example"]},
{"shortcode":"AbC2","date":"2026-04-01T10:00:00Z","caption":"","hashtags":[],"mentions":[],"likes":9,"comments":0,"url":"https://cdn.example/2.jpg","is_video":true,"typename":"GraphVideo","accessibility_caption":"Photo of a stage with a screen"}],"partial":"rate_limited"}`

func TestInstagramParse(t *testing.T) {
	r := parseInstagram([]byte(igJSON), "lhassan", "https://www.instagram.com/lhassan/", nil, false)
	if r.Record == nil || r.Record.Name != "Layla Hassan" || r.Record.Photo != "https://cdn.example/p.jpg" || len(r.Record.Emails) != 1 || len(r.Record.Websites) != 1 || r.Details["followers"] != "1200" || r.Details["verified"] != "yes" {
		t.Fatalf("record %+v details %v", r.Record, r.Details)
	}
	if len(r.Items) != 2 || !strings.Contains(r.Note, "partial") {
		t.Fatalf("items %d note %q", len(r.Items), r.Note)
	}
	p := r.Items[0]
	if p.URL != "https://www.instagram.com/p/AbC1/" || p.Tags[0] != "dfir" || len(p.Mentions) != 2 || len(p.Media) != 3 || p.Place != "Cairo, Egypt" || p.Lat != 30.04 || len(p.Links) != 1 || p.Likes != 55 {
		t.Errorf("post %+v", p)
	}
	if !strings.Contains(r.Items[1].Text, "stage with a screen") {
		t.Errorf("a caption-less picture should carry Instagram's own description: %+v", r.Items[1])
	}
	// the finding keeps the profile even when no posts were readable
	f := finding(collector{module: "postsinstagram", platform: "Instagram"}, "lhassan", r)
	if f.Status != models.StatusFound || f.Record == nil || len(f.Posts) != 2 {
		t.Errorf("finding %+v", f)
	}
}

func TestInstagramRefusalsAreGapsNotMissingAccounts(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"error":"login_required"}`, "asked to sign in"},
		{`{"error":"rate_limited"}`, "refused"},
		{`{"error":"connection","detail":"proxy"}`, "could not be reached"},
		{`{"error":"not_installed"}`, "not installed"},
		{`{"error":"not_found"}`, "no Instagram account"},
		{`not json`, "unreadable"},
	} {
		r := parseInstagram([]byte(c.in), "x", "u", nil, false)
		if !strings.Contains(r.Note, c.want) || len(r.Items) != 0 || r.Record != nil {
			t.Errorf("%s -> %q", c.in, r.Note)
		}
	}
	f := finding(collector{module: "postsinstagram", platform: "Instagram"}, "x", parseInstagram([]byte(`{"error":"login_required"}`), "x", "u", nil, false))
	if f.Status != models.StatusError {
		t.Errorf("a sign-in demand must be a coverage gap: %v", f.Status)
	}
	f = finding(collector{module: "postsinstagram", platform: "Instagram"}, "x", parseInstagram([]byte(`{"error":"not_found"}`), "x", "u", nil, false))
	if f.Status != models.StatusNotFound {
		t.Errorf("a missing account is not found: %v", f.Status)
	}
	r := parseInstagram([]byte(`{"profile":{"username":"x","full_name":"Private Person","is_private":true},"private":true}`), "x", "u", nil, false)
	if r.Record == nil || !strings.Contains(r.Note, "private") || len(r.Items) != 0 {
		t.Errorf("a private account gives its card only: %+v", r)
	}
}

// The helper runs in a clean environment: nothing of the operator's (tokens, sessions) reaches it.
func TestInstagramRunsCleanAndWithoutLogin(t *testing.T) {
	dir := t.TempDir()
	py := filepath.Join(dir, "fakepython")
	os.WriteFile(py, []byte("#!/bin/sh\necho \"{\\\"error\\\":\\\"connection\\\",\\\"detail\\\":\\\"secret=[$ARGUS_TEST_SECRET] args=$*\\\"}\"\n"), 0o755)
	bin := filepath.Join(dir, "instaloader")
	os.WriteFile(bin, []byte("#!"+py+"\n"), 0o755)
	t.Setenv("ARGUS_TOOL_INSTALOADER_BIN", bin)
	t.Setenv("ARGUS_TEST_SECRET", "hunter2")
	oldWait := instaRetryWait
	instaRetryWait = 0
	defer func() { instaRetryWait = oldWait }()
	r := instagram(context.Background(), nil, "@lhassan")
	if !strings.Contains(r.Note, "could not be reached") || strings.Contains(r.Note, "hunter2") || strings.Contains(r.Note, "--login") || strings.Contains(r.Note, "-l ") {
		t.Fatalf("the operator's environment must not reach the helper, and it never logs in: %q", r.Note)
	}
	if !strings.Contains(r.Note, "args=-I") {
		t.Errorf("python should run isolated: %q", r.Note)
	}
	t.Setenv("ARGUS_TOOL_INSTALOADER_BIN", filepath.Join(dir, "missing"))
	if r := instagram(context.Background(), nil, "x"); !strings.Contains(r.Note, "not installed") {
		t.Errorf("missing program: %q", r.Note)
	}
}

const tgHead = `<div class="tgme_channel_info"><div class="tgme_channel_info_header"><i class="tgme_page_photo"><img class="tgme_page_photo_image" src="https://cdn.example/chan.jpg"></i><div class="tgme_channel_info_header_title"><span dir="auto">DFIR Notes</span></div></div>
<div class="tgme_channel_info_counters"><div class="tgme_channel_info_counter"><span class="counter_value">12.3K</span> <span class="counter_type">subscribers</span></div><div class="tgme_channel_info_counter"><span class="counter_value">480</span> <span class="counter_type">photos</span></div><div class="tgme_channel_info_counter"><span class="counter_value">96</span> <span class="counter_type">links</span></div></div>
<div class="tgme_channel_info_description">Notes on DFIR. Site: <a href="https://layla.example">layla.example</a><br/>Also see https://t.me/othernews</div></div>
`

const tgPage = tgHead + `<section class="tgme_channel_history js-message_history">
<div class="tgme_widget_message_wrap js-widget_message_wrap"><div class="tgme_widget_message text_not_supported_wrap js-widget_message" data-post="dfirnotes/105" data-view="x">
<div class="tgme_widget_message_bubble"><a class="tgme_widget_message_photo_wrap 5" href="https://t.me/dfirnotes/105" style="width:453px;background-image:url('https://cdn.example/photo105.jpg')"></a>
<div class="tgme_widget_message_text js-message_text" dir="auto">New write-up: <a href="https://layla.example/post">layla.example/post</a><br/>#dfir with @samexample</div>
<div class="tgme_widget_message_footer compact js-message_footer"><div class="tgme_widget_message_info short js-message_info"><span class="tgme_widget_message_views">1.2K</span><span class="tgme_widget_message_meta"><a class="tgme_widget_message_date" href="https://t.me/dfirnotes/105"><time datetime="2026-08-02T10:15:00+00:00" class="time">10:15</time></a></span></div></div></div></div></div>
<div class="tgme_widget_message_wrap js-widget_message_wrap"><div class="tgme_widget_message js-widget_message" data-post="dfirnotes/104">
<div class="tgme_widget_message_bubble"><div class="tgme_widget_message_forwarded_from accent_color"><a class="tgme_widget_message_forwarded_from_name" href="https://t.me/otherchannel/77">Other Channel</a></div>
<div class="tgme_widget_message_text js-message_text" dir="auto">Forwarded item</div>
<div class="tgme_widget_message_footer"><div class="tgme_widget_message_info"><span class="tgme_widget_message_views">542</span><a class="tgme_widget_message_date" href="https://t.me/dfirnotes/104"><time datetime="2026-08-01T09:00:00+00:00" class="time">09:00</time></a></div></div></div></div></div>
</section>`

func TestTelegramPreview(t *testing.T) {
	items, oldest := parseTelegram(tgPage, "dfirnotes")
	if len(items) != 2 || oldest != "104" {
		t.Fatalf("items=%d oldest=%q", len(items), oldest)
	}
	p := items[0]
	if p.ID != "105" || p.URL != "https://t.me/dfirnotes/105" || p.Time != "2026-08-02T10:15:00Z" || p.Views != 1200 || len(p.Media) != 1 || len(p.Tags) != 1 || p.Tags[0] != "dfir" ||
		len(p.Mentions) != 1 || p.Mentions[0] != "samexample" || !strings.Contains(p.Text, "New write-up") || len(p.Links) == 0 {
		t.Errorf("%+v", p)
	}
	if items[1].Kind != "boost" || items[1].Author != "otherchannel" || items[1].Views != 542 {
		t.Errorf("%+v", items[1])
	}
}

func TestTelegramCollectorHandlesNoPreview(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "dfirnotes") {
			if r.URL.Query().Get("before") != "" {
				fmt.Fprint(w, `<section class="tgme_channel_history"></section>`)
				return
			}
			fmt.Fprint(w, tgPage)
			return
		}
		fmt.Fprint(w, `<div class="tgme_page_title">a user</div>`) // a user account or a private channel: no messages
	}))
	defer srv.Close()
	old := telegramBase
	telegramBase = srv.URL
	defer func() { telegramBase = old }()
	r := telegram(context.Background(), client(t), "dfirnotes")
	if len(r.Items) != 2 || r.Note != "" {
		t.Fatalf("items=%d note=%q", len(r.Items), r.Note)
	}
	r = telegram(context.Background(), client(t), "someuserhandle")
	if len(r.Items) != 0 || !strings.Contains(r.Note, "no public preview") {
		t.Errorf("no preview must be respected: %+v", r)
	}
	if r := telegram(context.Background(), client(t), "ab"); !strings.Contains(r.Note, "not a Telegram channel name") {
		t.Errorf("%+v", r)
	}
}

func TestMain(m *testing.M) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	os.Exit(m.Run())
}

func TestTelegramChannelHeaderAndForwardRelations(t *testing.T) {
	h := parseTelegramHeader(tgPage, "dfirnotes", "https://t.me/dfirnotes")
	if h == nil || h.record.Name != "DFIR Notes" || h.record.Photo != "https://cdn.example/chan.jpg" || h.details["subscribers"] != "12.3K" || h.details["photos"] != "480" ||
		!strings.Contains(h.record.Bio, "Notes on DFIR") || len(h.record.Websites) == 0 || h.record.Usernames[0] != "telegram:dfirnotes" {
		t.Fatalf("%+v", h)
	}
	if parseTelegramHeader("<div>nothing</div>", "x", "u") != nil {
		t.Error("a page without a channel card has no header")
	}
	items, _ := parseTelegram(tgPage+`<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="dfirnotes/103"><div class="tgme_widget_message_text js-message_text">see <a href="https://t.me/othernews/9">https://t.me/othernews/9</a> and @friendchannel</div><time datetime="2026-07-30T08:00:00+00:00"></time></div></div>`, "dfirnotes")
	last := items[len(items)-1]
	if len(last.Mentions) != 2 {
		t.Errorf("a link to another channel and an @name are both mentions: %+v", last.Mentions)
	}
}

func TestMastodonSaysWhyALookupFailed(t *testing.T) {
	fast(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	oldBase := mastodonBase
	mastodonBase = func(string) string { return srv.URL }
	defer func() { mastodonBase = oldBase }()
	media.AllowPrivateHostsForTests(true)
	_, _, note := mastodon(context.Background(), client(t), "ann@test.example")
	if !strings.Contains(note, "401") || !strings.Contains(note, "signing in") {
		t.Errorf("the note must give the reason, got %q", note)
	}
}

func TestNothingCopiedBecauseOfAnOptOutIsAVisibleGap(t *testing.T) {
	c := collector{module: "postsmastodon", platform: "Mastodon"}
	f := finding(c, "gargron@mastodon.social", result{URL: "https://mastodon.social/@Gargron", Note: "the account asked not to be indexed (noindex): not collected"})
	if f.Status != models.StatusError || f.Details["error"] == "" {
		t.Errorf("an opt-out must show as a gap with its reason, got %v %v", f.Status, f.Details)
	}
	g := finding(c, "nobody", result{Note: "no account with this name on the largest Mastodon servers"})
	if g.Status != models.StatusNotFound {
		t.Errorf("a missing account stays not found, got %v", g.Status)
	}
}
