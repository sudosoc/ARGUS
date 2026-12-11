// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// fediServer is a fediverse server that does not speak the Mastodon API: WebFinger, an actor, NodeInfo and a two-page outbox.
func fediServer(t *testing.T, mod func(w http.ResponseWriter, r *http.Request) bool) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		mu.Unlock()
		if mod != nil && mod(w, r) {
			return
		}
		u := srv.URL
		public := `"to":["https://www.w3.org/ns/activitystreams#Public"],"cc":["` + u + `/users/ann/followers"]`
		switch r.URL.Path {
		case "/api/v1/accounts/lookup":
			http.NotFound(w, r)
		case "/.well-known/webfinger":
			if r.URL.Query().Get("resource") != "acct:ann@pix.example" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"subject":"acct:ann@pix.example","links":[{"rel":"http://webfinger.net/rel/profile-page","type":"text/html","href":"%[1]s/ann"},{"rel":"self","type":"application/activity+json","href":"%[1]s/users/ann"}]}`, u)
		case "/users/ann":
			if !strings.Contains(r.Header.Get("Accept"), "activity+json") {
				t.Errorf("the actor must be asked for ActivityPub JSON, got Accept %q", r.Header.Get("Accept"))
			}
			fmt.Fprintf(w, `{"@context":"https://www.w3.org/ns/activitystreams","id":"%[1]s/users/ann","type":"Person","preferredUsername":"ann","url":"%[1]s/ann","outbox":"%[1]s/users/ann/outbox"}`, u)
		case "/.well-known/nodeinfo":
			fmt.Fprintf(w, `{"links":[{"rel":"http://nodeinfo.diaspora.software/ns/schema/2.0","href":"%s/nodeinfo/2.0"}]}`, u)
		case "/nodeinfo/2.0":
			fmt.Fprint(w, `{"software":{"name":"pixelfed","version":"0.12"}}`)
		case "/users/ann/outbox":
			if r.URL.Query().Get("page") == "" {
				fmt.Fprintf(w, `{"type":"OrderedCollection","totalItems":6,"first":"%s/users/ann/outbox?page=1"}`, u)
				return
			}
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprintf(w, `{"type":"OrderedCollectionPage","next":"%[1]s/users/ann/outbox?page=2","orderedItems":[
				 {"type":"Create","id":"%[1]s/a/1","actor":"%[1]s/users/ann",%[2]s,"object":{"type":"Note","id":"%[1]s/p/1","url":"%[1]s/p/1","published":"2026-11-03T09:00:00Z",%[2]s,
				   "content":"<p>Sunrise over the bay <a href=\"%[1]s/tags/photo\">#photo</a> https://blog.example/sunrise</p>","contentMap":{"en":"x"},
				   "tag":[{"type":"Hashtag","name":"#Photo"},{"type":"Mention","name":"@bob@other.example"}],
				   "attachment":[{"type":"Image","mediaType":"image/jpeg","url":"%[1]s/media/1.jpg"},{"type":"Document","mediaType":"video/mp4","url":"%[1]s/media/2.mp4"}]}},
				 {"type":"Create","id":"%[1]s/a/2","actor":"%[1]s/users/ann","to":["%[1]s/users/ann/followers"],"object":{"type":"Note","id":"%[1]s/p/2","published":"2026-11-02T09:00:00Z","content":"followers only"}},
				 {"type":"Announce","id":"%[1]s/a/3","actor":"%[1]s/users/ann",%[2]s,"published":"2026-11-01T09:00:00Z","object":{"type":"Note","id":"https://other.example/n/9","attributedTo":"https://other.example/users/bob","published":"2026-10-30T09:00:00Z","content":"someone else's words"}},
				 {"type":"Create","id":"%[1]s/a/4","actor":"%[1]s/users/ann",%[2]s,"object":"%[1]s/objects/article"},
				 {"type":"Like","id":"%[1]s/a/5","object":"https://other.example/n/1"}]}`, u, public)
				return
			}
			fmt.Fprintf(w, `{"type":"OrderedCollectionPage","orderedItems":[
			 {"type":"Create","id":"%[1]s/a/6","actor":"%[1]s/users/ann",%[2]s,"object":{"type":"Note","id":"%[1]s/p/6","published":"2026-10-01T09:00:00Z","inReplyTo":"https://other.example/n/1",%[2]s,"content":"<p>a reply</p>"}}]}`, u, public)
		case "/objects/article":
			fmt.Fprintf(w, `{"type":"Article","id":"%[1]s/objects/article","url":[{"type":"Link","mediaType":"text/html","href":"%[1]s/blog/long-read"}],"name":"A long read","published":"2026-10-20T09:00:00Z",%[2]s,"content":"<p>Body of the article</p>"}`, u, public)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &paths
}

func useServer(t *testing.T, srv *httptest.Server) {
	t.Helper()
	old := mastodonBase
	mastodonBase = func(string) string { return srv.URL }
	t.Cleanup(func() { mastodonBase = old })
}

func TestFediverseOutboxIsReadWhenTheMastodonAPIIsNotThere(t *testing.T) {
	fast(t)
	srv, _ := fediServer(t, nil)
	useServer(t, srv)
	res := fediverse(context.Background(), client(t), "ann@pix.example")
	if res.Platform != "Pixelfed" || res.URL != srv.URL+"/ann" || len(res.Items) != 4 {
		t.Fatalf("platform=%q url=%q items=%d note=%q: %+v", res.Platform, res.URL, len(res.Items), res.Note, res.Items)
	}
	by := map[string]models.Post{}
	for _, p := range res.Items {
		by[p.ID] = p
		if strings.Contains(p.Text, "followers only") {
			t.Fatal("an item not addressed to the public was copied")
		}
		if p.Platform != "Pixelfed" || p.Handle != "ann@pix.example" {
			t.Fatalf("posts carry the server's platform and the account: %+v", p)
		}
	}
	p := by[srv.URL+"/p/1"]
	if p.Kind != "post" || p.Time != "2026-11-03T09:00:00Z" || !strings.HasPrefix(p.Text, "Sunrise over the bay #photo") || p.Lang != "en" ||
		len(p.Tags) != 1 || p.Tags[0] != "photo" || len(p.Mentions) != 1 || p.Mentions[0] != "bob@other.example" ||
		len(p.Media) != 1 || p.Media[0] != srv.URL+"/media/1.jpg" || len(p.Links) != 1 || p.Links[0] != "https://blog.example/sunrise" {
		t.Errorf("note: %+v", p)
	}
	if b := by["https://other.example/n/9"]; b.Kind != "boost" || b.Author != "https://other.example/users/bob" {
		t.Errorf("a reshare of someone else's note is a boost: %+v", b)
	}
	if a := by[srv.URL+"/objects/article"]; a.Kind != "post" || a.URL != srv.URL+"/blog/long-read" || !strings.HasPrefix(a.Text, "A long read\nBody") {
		t.Errorf("an article named by its address is fetched from the same server: %+v", a)
	}
	if r := by[srv.URL+"/p/6"]; r.Kind != "reply" {
		t.Errorf("second page, a reply: %+v", r)
	}
	f := finding(collector{module: "postsmastodon", platform: "Mastodon"}, "ann@pix.example", res)
	if f.PostSource.Platform != "Pixelfed" || f.Source != "Pixelfed public posts" || f.Status != models.StatusFound {
		t.Errorf("the finding names the server's platform: %+v %+v", f.PostSource, f)
	}
}

func TestFediverseServerThatNeedsSignedRequestsIsSkipped(t *testing.T) {
	fast(t)
	srv, _ := fediServer(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/v1/accounts/lookup" {
			return false
		}
		w.WriteHeader(401)
		return true
	})
	useServer(t, srv)
	res := fediverse(context.Background(), client(t), "ann@pix.example")
	if len(res.Items) != 0 || !strings.Contains(res.Note, "signed") || !strings.Contains(res.Note, "401") {
		t.Fatalf("a server that answers only signed requests is skipped and noted: %+v", res)
	}
	f := finding(collector{module: "postsmastodon", platform: "Mastodon"}, "ann@pix.example", res)
	if f.Status != models.StatusError {
		t.Errorf("it is a visible gap, not 'nothing found': %v", f.Status)
	}
}

func TestFediverseOutboxIsCappedAndHonoursNoindex(t *testing.T) {
	fast(t)
	pages := 0
	srv, _ := fediServer(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/users/ann/outbox" && r.URL.Query().Get("page") != "" {
			pages++
			// a server that never ends its outbox
			fmt.Fprintf(w, `{"type":"OrderedCollectionPage","next":"http://%s/users/ann/outbox?page=%d","orderedItems":[]}`, r.Host, pages+1)
			return true
		}
		return false
	})
	useServer(t, srv)
	_ = fediverse(context.Background(), client(t), "ann@pix.example")
	if pages > maxOutboxPages {
		t.Fatalf("read %d outbox pages, the cap is %d", pages, maxOutboxPages)
	}

	srv2, _ := fediServer(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/users/ann" {
			fmt.Fprintf(w, `{"id":"http://%[1]s/users/ann","type":"Person","noindex":true,"outbox":"http://%[1]s/users/ann/outbox"}`, r.Host)
			return true
		}
		return false
	})
	useServer(t, srv2)
	res := fediverse(context.Background(), client(t), "ann@pix.example")
	if len(res.Items) != 0 || !strings.Contains(res.Note, "noindex") {
		t.Fatalf("an account that asked not to be indexed is not collected: %+v", res)
	}
}

func TestFediverseUnknownAccountKeepsTheMastodonReason(t *testing.T) {
	fast(t)
	srv, _ := fediServer(t, nil)
	useServer(t, srv)
	res := fediverse(context.Background(), client(t), "nobody@pix.example")
	if len(res.Items) != 0 || !strings.Contains(res.Note, "no account with this name") || res.Platform != "" {
		t.Fatalf("no actor anywhere: the API's reason stands: %+v", res)
	}
}
