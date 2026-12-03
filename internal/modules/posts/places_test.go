// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
)

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func TestHackerNewsCommentsAndStories(t *testing.T) {
	fast(t)
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tags") != "author_pg" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"hits":[{"objectID":"11","created_at":"2026-03-01T10:00:00Z","title":"Show HN: thing","url":"https://example.org/x","points":50,"num_comments":3,"_tags":["story"]},
		{"objectID":"12","created_at":"2026-03-02T10:00:00Z","comment_text":"<p>I agree &amp; more</p>","story_id":11,"_tags":["comment"]}]}`)
	})
	old := hnBase
	hnBase = srv.URL
	defer func() { hnBase = old }()
	res := hackerNews(context.Background(), client(t), "pg")
	if len(res.Items) != 2 || res.Items[0].Kind != "post" || res.Items[1].Kind != "comment" || !strings.Contains(res.Items[1].Text, "I agree & more") || res.Items[1].ReplyTo == "" {
		t.Fatalf("%+v %q", res.Items, res.Note)
	}
	if len(res.Evidence) == 0 {
		t.Fatal("no evidence")
	}
	if r := hackerNews(context.Background(), client(t), "a b"); r.Note == "" || len(r.Items) != 0 {
		t.Fatal("bad name accepted")
	}
}

func TestStackOverflowNeedsNumericID(t *testing.T) {
	fast(t)
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/answers"):
			fmt.Fprint(w, `{"items":[{"answer_id":5,"question_id":4,"body":"<p>use <a href=\"https://go.dev\">go</a></p>","score":3,"creation_date":1772000000}]}`)
		case strings.HasSuffix(r.URL.Path, "/questions"):
			fmt.Fprint(w, `{"items":[{"question_id":9,"title":"How?","body":"<p>text</p>","score":1,"answer_count":2,"creation_date":1772100000,"tags":["go"],"link":"https://stackoverflow.com/q/9"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	old := soBase
	soBase = srv.URL
	defer func() { soBase = old }()
	res := stackOverflow(context.Background(), client(t), "123")
	if len(res.Items) != 2 || res.Items[0].Kind != "answer" || res.Items[1].Kind != "question" || res.Items[1].Tags[0] != "go" {
		t.Fatalf("%+v %q", res.Items, res.Note)
	}
	if r := stackOverflow(context.Background(), client(t), "jon"); !strings.Contains(r.Note, "numeric") {
		t.Fatalf("name must be refused: %q", r.Note)
	}
}

func TestLemmyAndWikipediaNeedServers(t *testing.T) {
	fast(t)
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/user":
			fmt.Fprint(w, `{"posts":[{"post":{"id":1,"name":"Title","body":"body https://example.org/p","published":"2026-03-01T10:00:00Z","ap_id":"https://l.example/post/1"},"counts":{"score":7,"comments":2},"community":{"name":"golang"}}],
			"comments":[{"comment":{"id":2,"content":"hi","published":"2026-03-02T10:00:00Z","ap_id":"https://l.example/comment/2"},"counts":{"score":1},"post":{"ap_id":"https://l.example/post/1"},"community":{"name":"golang"}}]}`)
		case "/w/api.php":
			fmt.Fprint(w, `{"query":{"usercontribs":[{"title":"Go","timestamp":"2026-03-01T10:00:00Z","comment":"fix typo","revid":77,"sizediff":3}]}}`)
		default:
			http.NotFound(w, r)
		}
	})
	oldL, oldW := lemmyBase, wikiBase
	lemmyBase = func(string) string { return srv.URL }
	wikiBase = func(string) string { return srv.URL }
	defer func() { lemmyBase, wikiBase = oldL, oldW }()
	l := lemmy(context.Background(), client(t), "ann@lemmy.example")
	if len(l.Items) != 2 || l.Items[0].Tags[0] != "golang" || l.Items[1].Kind != "comment" {
		t.Fatalf("%+v %q", l.Items, l.Note)
	}
	if r := lemmy(context.Background(), client(t), "ann"); r.Note == "" {
		t.Fatal("lemmy needs a server")
	}
	w := wikipedia(context.Background(), client(t), "Ann")
	if len(w.Items) != 1 || w.Items[0].Kind != "edit" || !strings.Contains(w.Items[0].Text, "fix typo") {
		t.Fatalf("%+v %q", w.Items, w.Note)
	}
	if r := wikipedia(context.Background(), client(t), "Ann@evil.example"); r.Note == "" {
		t.Fatal("foreign host must be refused")
	}
}

func TestFeedsAndHandleRules(t *testing.T) {
	fast(t)
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><item><title>First</title><link>https://x.example/1</link><pubDate>Mon, 02 Mar 2026 10:00:00 GMT</pubDate><description>&lt;p&gt;hello&lt;/p&gt;</description></item></channel></rss>`)
	})
	old := feedBase
	feedBase = func(string) string { return srv.URL }
	defer func() { feedBase = old }()
	res := feedSources[0].fetch(context.Background(), client(t), "ann")
	if len(res.Items) != 1 || !strings.Contains(res.Items[0].Text, "First") {
		t.Fatalf("%+v %q", res.Items, res.Note)
	}
	if r := youtube(context.Background(), client(t), "@handle"); r.Note == "" {
		t.Fatal("youtube needs channel id")
	}
	if y := youtube(context.Background(), client(t), "UC"+strings.Repeat("a", 22)); y.Note != "" && len(y.Items) == 0 && !strings.Contains(y.Note, "feed") {
		t.Fatalf("%q", y.Note)
	}
	for _, s := range New() {
		at := strings.Contains(s.Description(), "name@server") || s.Name() == "postsmastodon" || s.Name() == "postswikipedia"
		if s.c.atHost != at {
			t.Errorf("%s atHost=%v", s.Name(), s.c.atHost)
		}
	}
}
