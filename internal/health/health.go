// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package health probes the public services argus depends on, so an empty
// result can be told apart from a source that is down or blocking.
package health

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

// Source is one service and a cheap request that shows it is working.
type Source struct {
	Name, Used, URL string
}

// Sources are checked with plain GETs; any HTTP status below 400 counts as up.
var Sources = []Source{
	{"GitHub API", "profiles, people, activity", "https://api.github.com/rate_limit"},
	{"Wikidata", "people", "https://www.wikidata.org/w/api.php?action=query&meta=siteinfo&format=json"},
	{"Wikipedia", "people, activity", "https://en.wikipedia.org/api/rest_v1/page/summary/Earth"},
	{"ORCID", "people", "https://pub.orcid.org/v3.0/expanded-search/?q=smith&rows=1"},
	{"OpenAlex", "people", "https://api.openalex.org/authors?search=smith&per-page=1"},
	{"Crossref", "people", "https://api.crossref.org/works?rows=1"},
	{"Stack Exchange", "people", "https://api.stackexchange.com/2.3/info?site=stackoverflow"},
	{"Hugging Face", "people", "https://huggingface.co/api/quicksearch?type=user&q=smith"},
	{"Hacker News", "activity", "https://hn.algolia.com/api/v1/search?query=a&hitsPerPage=1"},
	{"Codeforces", "activity", "https://codeforces.com/api/user.info?handles=tourist"},
	{"Bluesky", "activity", "https://public.api.bsky.app/xrpc/app.bsky.actor.getProfile?actor=bsky.app"},
	{"Mastodon", "activity, webfinger", "https://mastodon.social/api/v1/instance"},
	{"Lichess", "activity", "https://lichess.org/api/user/DrNykterstein"},
	{"Nominatim", "location", "https://nominatim.openstreetmap.org/status.php?format=json"},
	{"OSM tiles", "location map", "https://tile.openstreetmap.org/0/0/0.png"},
	{"ipwho.is", "ip geolocation", "https://ipwho.is/1.1.1.1"},
	{"Internet Archive", "archive history", "https://web.archive.org/cdx/search/cdx?url=example.com&limit=1&output=json"},
	{"unavatar", "photos", "https://unavatar.io/github/github?fallback=false"},
	{"Bing", "photos, search", "https://www.bing.com/images/search?q=test"},
	{"XposedOrNot", "breach", "https://api.xposedornot.com/v1/check-email/test@example.com"},
	{"GLEIF", "company", "https://api.gleif.org/api/v1/lei-records?page%5Bsize%5D=1"},
	{"crt.sh", "domain", "https://crt.sh/?q=example.com&output=json&exclude=expired"},
	{"keys.openpgp.org", "keys (PGP)", "https://keys.openpgp.org/"},
	{"grep.app", "codesearch", "https://grep.app/api/search?q=argus"},
	{"Instagram (public pages)", "profilecard, postsinstagram", "https://www.instagram.com/instagram/"},
	{"Facebook (public pages)", "profilecard", "https://www.facebook.com/facebook"},
	{"TikTok (public pages)", "profilecard", "https://www.tiktok.com/@tiktok"},
	{"Telegram (t.me)", "profilecard, poststelegram", "https://t.me/telegram"},
	{"Steam community", "profilecard", "https://steamcommunity.com/id/gabelogannewell/?xml=1"},
	{"YouTube (public pages)", "profilecard", "https://www.youtube.com/@YouTube"},
	{"Threads (public pages)", "profilecard", "https://www.threads.net/@zuck"},
	{"Linktree", "profilecard", "https://linktr.ee/linktree"},
	{"Tumblr", "profilecard", "https://staff.tumblr.com/"},
	{"Reddit (public pages)", "postsreddit, activity", "https://www.reddit.com/user/spez/about.json"},
}

// Result is the outcome of one probe.
type Result struct {
	Name   string `json:"name"`
	Used   string `json:"used_by"`
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	MS     int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
}

// probeTimeout is how long one service may take. A service that needs longer is reported as slow, not waited for.
const probeTimeout = 8 * time.Second

// Stream probes every source (16 at a time, one attempt each) and calls emit with each result the moment it is known,
// so a slow service never holds back the others. emit is called from several goroutines, one call at a time.
func Stream(ctx context.Context, c *httpx.Client, emit func(Result)) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 16)
	for _, s := range Sources {
		wg.Add(1)
		sem <- struct{}{}
		go func(s Source) {
			defer func() { <-sem; wg.Done() }()
			r := probe(ctx, c, s)
			mu.Lock()
			emit(r)
			mu.Unlock()
		}(s)
	}
	wg.Wait()
}

func probe(ctx context.Context, c *httpx.Client, s Source) Result {
	start := time.Now()
	r := Result{Name: s.Name, Used: s.Used}
	resp, err := c.Do(ctx, httpx.Request{URL: s.URL, Timeout: probeTimeout, NoRetry: true, MaxBody: 64 << 10,
		Headers: map[string]string{"User-Agent": "argus/1.0 (+https://github.com/sudosoc/argus)"}})
	r.MS = time.Since(start).Milliseconds()
	switch {
	case err != nil:
		r.Error = err.Error()
	default:
		r.Status = resp.StatusCode
		// 404 from lookup-style APIs (e.g. no breaches) still proves the service answers
		r.OK = resp.StatusCode < 400 || resp.StatusCode == 404
		if !r.OK {
			r.Error = "HTTP " + strconv.Itoa(resp.StatusCode)
		}
	}
	return r
}

// Check probes every source and returns the results, failures first.
func Check(ctx context.Context, c *httpx.Client) []Result {
	var out []Result
	Stream(ctx, c, func(r Result) { out = append(out, r) })
	sort.SliceStable(out, func(a, b int) bool { return !out[a].OK && out[b].OK })
	return out
}
