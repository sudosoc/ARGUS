// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

const igPage = `<html><head><title>Layla Hassan (@lhassan) • Instagram photos and videos</title>
<meta property="og:title" content="Layla Hassan (@lhassan) • Instagram photos and videos" />
<meta property="og:description" content="1,234 Followers, 321 Following, 87 Posts - Layla Hassan (@lhassan) on Instagram: &quot;Security engineer. Cairo. layla@example-lab.org&quot;" />
<meta property="og:image" content="https://cdn.example/ig/lhassan.jpg" /></head><body></body></html>`

func TestInstagramCard(t *testing.T) {
	c := tidy(parseInstagram(igPage, "lhassan"), specs[0])
	if c.Name != "Layla Hassan" || c.Numbers["followers"] != "1,234" || c.Numbers["following"] != "321" || c.Numbers["posts"] != "87" ||
		c.Bio != "Security engineer. Cairo. layla@example-lab.org" || c.Photo != "https://cdn.example/ig/lhassan.jpg" {
		t.Fatalf("%+v", c)
	}
	f := build(models.Finding{Source: "Instagram profile card", Details: map[string]string{}}, specs[0], "lhassan", c)
	if f.Record == nil || f.Record.Usernames[0] != "instagram:lhassan" || len(f.Record.Emails) != 1 || f.Record.Emails[0] != "layla@example-lab.org" || f.Details["followers"] != "1,234" {
		t.Errorf("record %+v details %v", f.Record, f.Details)
	}
	var img bool
	for _, e := range f.Entities {
		img = img || (e.Type == models.EntImage && e.Value == "https://cdn.example/ig/lhassan.jpg")
	}
	if !img {
		t.Error("the profile picture should be handed to the picture stage")
	}
}

func TestThreadsCard(t *testing.T) {
	doc := `<meta property="og:title" content="Layla Hassan (@lhassan) • Threads, Say more"><meta property="og:description" content="2.5K Followers • 14 Threads • Blue team. Coffee. See the latest conversations with @lhassan.">`
	c := parseThreads(doc, "lhassan")
	if c.Name != "Layla Hassan" || c.Numbers["followers"] != "2.5K" || c.Numbers["threads"] != "14" || c.Bio != "Blue team. Coffee." {
		t.Fatalf("%+v", c)
	}
}

func TestTikTokCard(t *testing.T) {
	doc := `<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">{"__DEFAULT_SCOPE__":{"webapp.user-detail":{"userInfo":{"user":{"uniqueId":"lhassan","nickname":"Layla","signature":"DFIR notes","avatarLarger":"https://p16.example/a.jpeg","verified":true,"privateAccount":false,"bioLink":{"link":"https://layla.example"},"region":"EG","language":"ar","createTime":1630713600},"stats":{"followerCount":9100,"followingCount":12,"heartCount":50000,"videoCount":33}}}}}</script>`
	c := parseTikTok(doc, "lhassan")
	if c.Created != "2021-09-04" || c.Name != "Layla" || c.Bio != "DFIR notes" || c.Numbers["followers"] != "9100" || c.Numbers["videos"] != "33" || !c.Verified || c.Extra["region"] != "EG" || len(c.Links) != 1 {
		t.Fatalf("%+v", c)
	}
}

func TestTelegramCardAndPlaceholder(t *testing.T) {
	doc := `<div class="tgme_page_photo"><img class="tgme_page_photo_image" src="https://cdn.example/t.jpg"></div>
<div class="tgme_page_title" dir="auto"><span dir="auto">Layla Channel</span></div>
<div class="tgme_page_extra">1 234 subscribers</div>
<div class="tgme_page_description" dir="auto">Notes on DFIR.<br/>Site: <a href="https://layla.example">layla.example</a></div>`
	c := parseTelegram(doc, "lhassan")
	if c.Name != "Layla Channel" || c.Numbers["audience"] != "1 234 subscribers" || c.Photo != "https://cdn.example/t.jpg" || !strings.Contains(c.Bio, "Notes on DFIR") {
		t.Fatalf("%+v", c)
	}
	if got := parseTelegram(`<div class="tgme_page_title"><span>@lhassan</span></div>`, "lhassan"); !got.empty() {
		t.Errorf("an unused name must not be reported as an account: %+v", got)
	}
}

func TestSteamXML(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?><profile><steamID64>7656119800000001</steamID64><steamID><![CDATA[lhassan]]></steamID><privacyState>public</privacyState>
<avatarFull><![CDATA[https://avatars.example/s.jpg]]></avatarFull><memberSince>March 3, 2015</memberSince><location><![CDATA[Cairo, Egypt]]></location><realname><![CDATA[Layla Hassan]]></realname><summary><![CDATA[Hello <b>there</b>]]></summary></profile>`
	c := parseSteam(doc, "lhassan")
	if c.Name != "Layla Hassan" || c.Created != "2015-03-03" || c.Extra["location"] != "Cairo, Egypt" || c.Extra["member since"] != "March 3, 2015" || c.Bio != "Hello there" || c.Photo != "https://avatars.example/s.jpg" {
		t.Fatalf("%+v", c)
	}
}

func TestLinkPageAndRelMe(t *testing.T) {
	doc := `<html><head><meta property="og:title" content="Layla | Linktree"><meta property="og:image" content="https://cdn.example/l.png">
<link rel="me" href="https://mastodon.example/@layla"></head><body><a rel="me nofollow" href="https://github.com/lhassan">gh</a>
<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"account":{"username":"lhassan"},"links":[{"title":"Blog","url":"https://layla.example/blog"},{"title":"X","url":"https://x.com/lhassan"}],"socialLinks":[{"type":"INSTAGRAM","url":"https://instagram.com/lhassan"}]}}}</script></body></html>`
	c := tidy(parseLinkPage(doc, "lhassan"), specs[12])
	got := strings.Join(dedupe(c.Links), " ")
	for _, want := range []string{"https://mastodon.example/@layla", "https://github.com/lhassan", "https://layla.example/blog", "https://x.com/lhassan", "https://instagram.com/lhassan"} {
		if !strings.Contains(got, want) {
			t.Errorf("link %s not read: %s", want, got)
		}
	}
	if c.Name != "Layla" {
		t.Errorf("name %q", c.Name)
	}
}

func TestJSONLDPerson(t *testing.T) {
	doc := `<script type="application/ld+json">{"@context":"https://schema.org","@type":"ProfilePage","mainEntity":{"@type":"Person","name":"Layla Hassan","description":"Engineer","image":"https://cdn.example/p.jpg","sameAs":["https://github.com/lhassan"]}}</script>`
	c := parseOG(doc, "x")
	if c.Name != "Layla Hassan" || c.Bio != "Engineer" || c.Photo != "https://cdn.example/p.jpg" || len(c.Links) != 1 {
		t.Fatalf("%+v", c)
	}
}

// the whole flow against a local server: a readable page, a sign-in wall, a missing account and a refusal
func TestScanFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/instagram/"):
			w.Write([]byte(igPage))
		case strings.HasPrefix(r.URL.Path, "/facebook/"):
			w.Write([]byte(`<html><head><title>Facebook – log in or sign up</title></head></html>`))
		case strings.HasPrefix(r.URL.Path, "/pinterest/"):
			w.WriteHeader(429)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := fetch.Rewrite
	fetch.Rewrite = func(u string) string { // https://www.instagram.com/x/ -> <server>/instagram/x/
		rest := strings.TrimPrefix(u, "https://")
		host, path, _ := strings.Cut(rest, "/")
		host = strings.TrimPrefix(host, "www.")
		return srv.URL + "/" + strings.SplitN(host, ".", 2)[0] + "/" + path
	}
	defer func() { fetch.Rewrite = old }()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wp := pool.New(4, 16)
	defer wp.Close()
	var mu sync.Mutex
	got := map[string]models.Finding{}
	err = New().Scan(context.Background(), models.Target{Username: "lhassan"}, scanner.Deps{HTTP: c, Pool: wp}, func(f models.Finding) {
		mu.Lock()
		got[f.Source] = f
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	if f := got["Instagram profile card"]; f.Status != models.StatusFound || f.Record == nil || f.Record.Name != "Layla Hassan" {
		t.Errorf("instagram: %+v", f)
	}
	if f := got["Facebook profile card"]; f.Status != models.StatusError || !strings.Contains(f.Details["error"], "sign-in") {
		t.Errorf("a sign-in wall must be a coverage gap, not 'not found': %+v", f)
	}
	if f := got["Pinterest profile card"]; f.Status != models.StatusError || !strings.Contains(f.Details["error"], "refused") {
		t.Errorf("a refusal must be reported: %+v", f)
	}
	if f := got["Medium profile card"]; f.Status != models.StatusNotFound {
		t.Errorf("404 is not found: %+v", f)
	}
	// 'lhassan' is not a valid Facebook/Steam... name for every place: those are skipped, not asked
	if _, asked := got["Carrd profile card"]; !asked {
		t.Error("carrd accepts this name")
	}
}

func TestOnlyTypedUsernames(t *testing.T) {
	m := New()
	if m.CanRun(models.Target{Aliases: []string{"guess1"}}) {
		t.Error("derived aliases must not be read")
	}
	if got := handles(models.Target{Username: "@ann", Alias: "ann"}); len(got) != 1 || got[0] != "ann" {
		t.Errorf("%v", got)
	}
	_ = context.Background
	_ = pool.New
	_ = scanner.Deps{}
}

// A bio link is read, and what its site says is attributed to the profile only when the site links back.
func TestFollowLinkOnlyTrustedWhenItLinksBack(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(true)
	linktree := `<meta property="og:title" content="Layla | Linktree"><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"links":[{"title":"Site","url":"https://layla.example/"},{"title":"Other","url":"https://other.example/"}]}}}</script>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/linktr/"):
			w.Write([]byte(linktree))
		case strings.HasPrefix(r.URL.Path, "/layla/"):
			w.Write([]byte(`<html><head><title>Layla Hassan, DFIR</title><meta name="description" content="Notes on incident response"><link rel="me" href="https://linktr.ee/lhassan"></head>
<body>Contact: layla@layla.example <a href="https://github.com/lhassan">GitHub</a> <a href="https://mastodon.example/@layla" rel="me">Mastodon</a></body></html>`))
		case strings.HasPrefix(r.URL.Path, "/other/"):
			w.Write([]byte(`<html><head><title>Somebody else</title></head><body>Mail: someone@other.example <a href="https://github.com/someoneelse">GitHub</a></body></html>`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := fetch.Rewrite
	fetch.Rewrite = func(u string) string {
		rest := strings.TrimPrefix(u, "https://")
		host, path, _ := strings.Cut(rest, "/")
		return srv.URL + "/" + strings.SplitN(strings.TrimPrefix(host, "www."), ".", 2)[0] + "/" + path
	}
	defer func() { fetch.Rewrite = old }()
	c, _ := httpx.New(httpx.Options{})
	var sp spec
	for _, s := range specs {
		if s.name == "Linktree" {
			sp = s
		}
	}
	f := read(context.Background(), c, sp, "lhassan")
	if f.Status != models.StatusFound || f.Record == nil {
		t.Fatalf("%+v", f)
	}
	d := f.Details
	if !strings.Contains(d["verified by their own site"], "layla.example") || f.Confidence < 0.9 {
		t.Errorf("a site that links back should verify the profile: %v", d)
	}
	hasMail, hasGH := false, false
	for _, e := range f.Record.Emails {
		hasMail = hasMail || e == "layla@layla.example"
	}
	for _, w := range f.Record.Websites {
		hasGH = hasGH || w == "https://github.com/lhassan"
	}
	if !hasMail || !hasGH {
		t.Errorf("the verified site's e-mail and accounts belong to the record: %+v", f.Record)
	}
	for _, e := range f.Record.Emails {
		if strings.Contains(e, "other.example") {
			t.Error("an e-mail from a site that does not link back must not be attributed")
		}
	}
	var strongDomain, strongHandle bool
	for _, e := range f.Entities {
		strongDomain = strongDomain || (e.Type == models.EntDomain && e.Value == "layla.example" && e.Strong)
		strongHandle = strongHandle || (e.Type == models.EntUsername && e.Value == "lhassan" && e.Strong)
		if e.Type == models.EntDomain && e.Value == "other.example" {
			t.Error("a site that does not link back must not become a lead to follow")
		}
	}
	if !strongDomain || !strongHandle {
		t.Errorf("a verified site's domain and accounts are worth following: %+v", f.Entities)
	}
	if !strings.Contains(d["site other.example back-link"], "does not link back") || !strings.Contains(d["site other.example e-mail (not confirmed)"], "someone@other.example") {
		t.Errorf("the unverified site is a lead only: %v", d)
	}
	// an address that resolves to a private host is never requested
	media.AllowPrivateHostsForTests(false)
	if _, _, _, ok := fetchPublic(context.Background(), c, "http://127.0.0.1:1/"); ok {
		t.Error("loopback must be refused")
	}
	if _, _, _, ok := fetchPublic(context.Background(), c, "http://169.254.169.254/latest/meta-data/"); ok {
		t.Error("the cloud metadata address must be refused")
	}
}

func TestIsoDay(t *testing.T) {
	for in, want := range map[string]string{"1630713600": "2021-09-04", "March 3, 2015": "2015-03-03", "Mar 3, 2015": "2015-03-03", "2019-07-01": "2019-07-01", "nonsense": "", "": ""} {
		if got := isoDay(in); got != want {
			t.Errorf("isoDay(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestYouTubeJoinedAndSubscribers(t *testing.T) {
	doc := `<meta property="og:title" content="Layla - YouTube"><script>var x={"subscriberCountText":{"simpleText":"1.2K subscribers"},"joinedDateText":{"content":"Joined Mar 3, 2015"},"videosCountText":{"runs":[{"text":"88"}]}}</script>`
	c := parseYouTube(doc, "layla")
	if c.Numbers["subscribers"] != "1.2K" || c.Created != "2015-03-03" {
		t.Fatalf("%+v", c)
	}
}

// The accounts the username scan found are read too: a real profile is kept, sign-in and "no such user" pages are not.
func TestEnrichDiscoveredAccounts(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/good/"):
			w.Write([]byte(`<title>Layla Hassan on GoodSite</title><meta property="og:title" content="Layla Hassan"><meta property="og:description" content="DFIR. Cairo. lhassan is my handle"><meta property="og:image" content="https://cdn.example/g.png">`))
		case strings.HasPrefix(r.URL.Path, "/wall/"):
			w.Write([]byte(`<meta property="og:title" content="Log in to WallSite"><body>lhassan</body>`))
		case strings.HasPrefix(r.URL.Path, "/soft/"):
			w.Write([]byte(`<meta property="og:title" content="User not found"><body>lhassan</body>`))
		case strings.HasPrefix(r.URL.Path, "/nohandle/"):
			w.Write([]byte(`<meta property="og:title" content="A nice landing page"><meta property="og:description" content="Welcome">`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := fetch.Rewrite
	fetch.Rewrite = func(u string) string {
		rest := strings.TrimPrefix(u, "https://")
		host, path, _ := strings.Cut(rest, "/")
		return srv.URL + "/" + strings.SplitN(strings.TrimPrefix(host, "www."), ".", 2)[0] + "/" + path
	}
	defer func() { fetch.Rewrite = old }()
	mk := func(site, host string) models.Finding {
		return models.Finding{Module: "social", Source: site + " profile", Status: models.StatusFound, URL: "https://" + host + "/lhassan", Details: map[string]string{"username": "lhassan"}}
	}
	rep := &models.Report{Findings: []models.Finding{
		mk("GoodSite", "good.example"), mk("WallSite", "wall.example"), mk("SoftSite", "soft.example"), mk("NoHandle", "nohandle.example"),
		mk("Instagram", "www.instagram.com"), // read in depth by the card reader already
		{Module: "profiles", Source: "Dev profile", Status: models.StatusFound, URL: "https://dev.example/lhassan", Record: &models.Record{Platform: "Dev"}},
		mk("Dev", "dev.example"), // already has a record
	}}
	c, _ := httpx.New(httpx.Options{})
	var got []models.Finding
	enrich(context.Background(), c, rep, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Source != "GoodSite profile card" || got[0].Record == nil || got[0].Record.Name != "Layla Hassan" || got[0].Record.Usernames[0] != "goodsite:lhassan" {
		t.Fatalf("only the real profile should be kept: %+v", got)
	}
}

// enrich does every read enrichJobs picks, one after the other, as the enrich stage would.
func enrich(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding)) {
	for _, j := range enrichJobs(rep) {
		for _, f := range enrichRead(ctx, c, j) {
			emit(f)
		}
	}
}

func TestEnrichJobsAreStableAndCapped(t *testing.T) {
	var fs []models.Finding
	for i := 0; i < maxEnrich+10; i++ {
		fs = append(fs, models.Finding{Module: "social", Source: "Site profile", Status: models.StatusFound, URL: "https://site" + strconv.Itoa(i) + ".example/ali", Details: map[string]string{"username": "ali"}})
	}
	rep := &models.Report{Findings: fs}
	a, b := enrichJobs(rep), enrichJobs(rep)
	if len(a) != maxEnrich || len(b) != maxEnrich {
		t.Fatalf("want %d jobs, got %d and %d", maxEnrich, len(a), len(b))
	}
	for i := range a {
		if a[i].Key != b[i].Key {
			t.Fatalf("job %d differs between two calls on the same case: %q vs %q", i, a[i].Key, b[i].Key)
		}
	}
	// a prefix of the case gives a prefix of the jobs, so a read started on the case so far is the read the finished case asks for
	part := enrichJobs(&models.Report{Findings: fs[:5]})
	for i := range part {
		if part[i].Key != a[i].Key {
			t.Fatalf("job %d on the partial case is not the finished case's job: %q vs %q", i, part[i].Key, a[i].Key)
		}
	}
}

func TestMain(m *testing.M) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0 // every test reads its own server, and fast
	media.AllowPrivateHostsForTests(true)     // the test servers are on loopback; individual tests switch the guard back on
	os.Exit(m.Run())
}

func TestMissingTitleRegex(t *testing.T) {
	for _, bad := range []string{"User not found", "Not Found - Lnk.Bio", "Page not found | Site", "404", "Profile unavailable"} {
		if !missingTitle.MatchString(bad) {
			t.Errorf("%q should read as a missing profile", bad)
		}
	}
	for _, good := range []string{"Instagram", "Layla Hassan", "Notre Dame Fans", "Telegram News ✔"} {
		if missingTitle.MatchString(good) {
			t.Errorf("%q is a real name", good)
		}
	}
}

func TestOwnLinksDropsPlatformChrome(t *testing.T) {
	got := ownLinks([]string{
		"https://www.deviantart.com",
		"https://www.deviantart.com/about/terms",
		"https://www.instagram.com/deviantart/",
		"https://example.org/me",
		"https://github.com/someone",
	}, "https://www.deviantart.com/alice", "DeviantArt")
	want := []string{"https://example.org/me", "https://github.com/someone"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestJSONLDLocationIsRead(t *testing.T) {
	for doc, want := range map[string]string{
		`<script type="application/ld+json">{"@type":"Person","name":"A B","homeLocation":{"@type":"Place","address":{"addressLocality":"Lyon","addressCountry":"FR"}}}</script>`: "Lyon, FR",
		`<script type="application/ld+json">{"@type":"Person","name":"A B","address":"Cairo, Egypt"}</script>`:                                                                    "Cairo, Egypt",
		`<script type="application/ld+json">{"@type":"Organization","name":"Acme","address":"Springfield"}</script>`:                                                              "",
	} {
		if got := parseOG(doc, "x").Extra["location"]; got != want {
			t.Errorf("location = %q, want %q for %s", got, want, doc[:70])
		}
	}
}
