// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func resp(code int, body string) *httpx.Response {
	return &httpx.Response{StatusCode: code, Body: []byte(body)}
}

func TestClassify(t *testing.T) {
	site := &Site{ECode: 200, EString: "profile-of", MCode: 404, MString: "no such user"}
	cases := []struct {
		name string
		r    *httpx.Response
		want verdict
	}{
		{"exists", resp(200, "<h1>profile-of bob</h1>"), vPresent},
		{"missing marker wins over 200", resp(200, "no such user profile-of"), vAbsent},
		{"soft 404 shell", resp(200, "<html>generic</html>"), vAbsent},
		{"404", resp(404, ""), vAbsent},
		{"410", resp(410, ""), vAbsent},
		{"rate limited", resp(429, ""), vBlocked},
		{"waf", resp(403, ""), vBlocked},
		{"unavailable", resp(503, ""), vBlocked},
		{"odd status", resp(418, ""), vUnknown},
	}
	for _, c := range cases {
		if got := classify(site, c.r); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestClassifyStatusOnlySite(t *testing.T) {
	site := &Site{ECode: 200, MCode: 404}
	if classify(site, resp(200, "anything")) != vPresent {
		t.Error("200 with no marker should be present")
	}
	if classify(site, resp(404, "")) != vAbsent {
		t.Error("404 should be absent")
	}
}

func TestSiteURLs(t *testing.T) {
	s := &Site{URICheck: "https://x.example/api/{account}", URIPretty: "https://x.example/@{account}"}
	if got := s.checkURL("bob"); got != "https://x.example/api/bob" {
		t.Errorf("checkURL: %s", got)
	}
	if got := s.prettyURL("bob"); got != "https://x.example/@bob" {
		t.Errorf("prettyURL: %s", got)
	}
	s.URIPretty = ""
	if got := s.prettyURL("bob"); got != "https://x.example/api/bob" {
		t.Errorf("prettyURL fallback: %s", got)
	}
}

func TestApplicable(t *testing.T) {
	s := &Site{subdomain: true}
	if !s.applicable("bob-1") || s.applicable("john.doe") || s.applicable("a/b") {
		t.Error("subdomain sites must reject dots and slashes")
	}
	if !(&Site{}).applicable("john.doe") {
		t.Error("path sites accept dots")
	}
}

func TestLoadSitesEmbedded(t *testing.T) {
	sites, err := LoadSites("")
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) < 5000 {
		t.Fatalf("embedded list suspiciously small: %d", len(sites))
	}
	seen := map[string]bool{}
	tiers := map[int]int{}
	for _, s := range sites {
		tiers[s.tier()]++
		if s.Name == "" || s.URICheck == "" {
			t.Fatalf("site without name or URL: %+v", s)
		}
		if !contains(s.URICheck+s.PostBody, "{account}") {
			t.Errorf("%s: neither uri_check nor post_body has {account}", s.Name)
		}
		if seen[s.Name] {
			t.Errorf("duplicate site name %q", s.Name)
		}
		seen[s.Name] = true
	}
	if tiers[TierCore] < 1000 || tiers[TierExtended] < 1500 || tiers[TierAll] < 5000 {
		t.Errorf("tier split looks wrong: %v", tiers)
	}
}

func TestTierFilter(t *testing.T) {
	var counts []int
	for lv := LevelQuick; lv <= LevelAll; lv++ {
		sc, err := New(Config{Tier: lv})
		if err != nil {
			t.Fatal(err)
		}
		counts = append(counts, sc.SiteCount())
	}
	for i := 1; i < len(counts); i++ {
		if counts[i-1] >= counts[i] {
			t.Errorf("strength levels must nest and grow: %v", counts)
		}
	}
	if def, _ := New(Config{}); def.SiteCount() != counts[LevelExtended-1] {
		t.Errorf("the default must be the extended level")
	}
	if ParseLevel("Wide") != LevelWide || ParseLevel("1") != LevelQuick || ParseLevel("zzz") != LevelExtended {
		t.Error("ParseLevel")
	}
}

func TestSearchEndpointsAreFuzzy(t *testing.T) {
	for _, u := range []string{
		"https://mastodon.social/api/v2/search?q=Seif&limit=1&type=accounts",
		"https://api.stackexchange.com/2.3/users?order=desc&sort=name&inname=Seif&site=stackoverflow",
		"https://dota2.ru/forum/search?type=user&keywords=Seif&sort_by=username",
		"https://archive.org/advancedsearch.php?q=Seif&output=json",
		"https://forum.example.org/search.php?author=Seif",
	} {
		if !isSearchURL(u) {
			t.Errorf("%s should read as a search endpoint", u)
		}
	}
	for _, u := range []string{"https://github.com/Seif", "https://forum.arduino.cc/u/Seif/summary", "https://www.chess.com/member/Seif"} {
		if isSearchURL(u) {
			t.Errorf("%s is a profile address", u)
		}
	}
}

func TestClassifyMultiMarker(t *testing.T) {
	site := &Site{ECode: 200, EStrings: []string{"profilePage", "memberHeader"}, MStrings: []string{"not found", "no such member"}}
	cases := map[string]struct {
		r    *httpx.Response
		want verdict
	}{
		"present marker 2": {resp(200, "<div class='memberHeader'>"), vPresent},
		"absent marker 2":  {resp(200, "Sorry, no such member"), vAbsent},
		"neither":          {resp(200, "<html>shell</html>"), vAbsent},
	}
	for n, c := range cases {
		if got := classify(site, c.r); got != c.want {
			t.Errorf("%s: got %v want %v", n, got, c.want)
		}
	}
}

func TestClassifyBlockedErrorsAndIgnore403(t *testing.T) {
	site := &Site{ECode: 200, Errors: []string{"captcha required"}}
	if classify(site, resp(200, "please solve: captcha required")) != vBlocked {
		t.Error("error marker must classify as blocked")
	}
	f := &Site{ECode: 200, EStrings: []string{"profilePage"}, Ignore403: true}
	if classify(f, resp(403, "profilePage")) != vPresent || classify(f, resp(403, "denied")) != vAbsent {
		t.Error("ignore403 must judge a 403 page by its content")
	}
}

func TestClassifyRedirectCheck(t *testing.T) {
	site := &Site{Check: checkRedirect}
	for code, want := range map[int]verdict{200: vPresent, 302: vAbsent, 404: vAbsent, 429: vBlocked, 500: vBlocked, 401: vBlocked} {
		if got := classify(site, resp(code, "")); got != want {
			t.Errorf("redirect check %d: got %v want %v", code, got, want)
		}
	}
}

func TestRegexAndStrip(t *testing.T) {
	s := &Site{Regex: `^[a-z0-9]{3,10}$`, Strip: ".-"}
	_ = s.compile()
	if !s.applicable("ab-c.d") || s.applicable("ab") || s.applicable("UPPER") {
		t.Error("regex is checked after stripping disallowed characters")
	}
	if got := s.clean("a.b-c"); got != "abc" {
		t.Errorf("clean: %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestLoadSitesFormats(t *testing.T) {
	dir := t.TempDir()
	obj := filepath.Join(dir, "obj.json")
	arr := filepath.Join(dir, "arr.json")
	_ = os.WriteFile(obj, []byte(`{"sites":[{"name":"A","uri_check":"https://a/{account}","e_code":200,"m_code":404}]}`), 0o600)
	_ = os.WriteFile(arr, []byte(`[{"name":"B","uri_check":"https://b/{account}"}]`), 0o600)
	if s, err := LoadSites(obj); err != nil || len(s) != 1 || s[0].Name != "A" {
		t.Errorf("object form: %v %v", s, err)
	}
	if s, err := LoadSites(arr); err != nil || len(s) != 1 || s[0].Name != "B" {
		t.Errorf("array form: %v %v", s, err)
	}
	if _, err := LoadSites(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("missing file should error")
	}
}

func TestDisabledRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "disabled.json")
	if m := LoadDisabled(p); len(m) != 0 {
		t.Errorf("missing file: %v", m)
	}
	if err := SaveDisabled(p, []string{"Foo", "Bar"}); err != nil {
		t.Fatal(err)
	}
	m := LoadDisabled(p)
	if !m["Foo"] || !m["Bar"] || len(m) != 2 {
		t.Errorf("round trip: %v", m)
	}
}

func TestRandomCanary(t *testing.T) {
	a, b := randomCanary(), randomCanary()
	if a == b || len(a) < 8 {
		t.Errorf("canaries must be unique and long: %q %q", a, b)
	}
}

func TestEmbeddedSitesAreWellFormed(t *testing.T) {
	sites, err := LoadSites("")
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, s := range sites {
		u := strings.ReplaceAll(s.URICheck, "{account}", "someone")
		pu, err := url.Parse(u)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Hostname() == "" || strings.ContainsAny(u, " \t\n") {
			t.Errorf("%s: bad URL %q", s.Name, s.URICheck)
			bad++
		}
		if s.Regex != "" && s.re == nil {
			t.Errorf("%s: username pattern %q did not compile", s.Name, s.Regex)
		}
		hasSignal := s.MString != "" || len(s.MStrings) > 0 || s.EString != "" || len(s.EStrings) > 0 || s.MCode != 0 || s.Check == checkRedirect || s.ECode != 0
		if !hasSignal {
			t.Errorf("%s: no signature at all", s.Name)
		}
		if s.PostBody != "" && !strings.Contains(s.PostBody, "{account}") && !strings.Contains(s.URICheck, "{account}") {
			t.Errorf("%s: POST body without a username placeholder", s.Name)
		}
		if bad > 20 {
			t.Fatal("too many malformed sites")
		}
	}
}

func TestScanKeepsTheFullTableOfOutcomes(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/found/"):
			_, _ = w.Write([]byte("profile-of-user"))
		case strings.HasPrefix(r.URL.Path, "/absent/"):
			w.WriteHeader(404)
		case strings.HasPrefix(r.URL.Path, "/limited/"):
			w.WriteHeader(429)
		default:
			w.WriteHeader(418) // matches no signature and is not a success code
		}
	}))
	defer srv.Close()
	list := `[{"name":"Found","uri_check":"` + srv.URL + `/found/{account}","e_code":200,"e_string":"profile-of","m_code":404},
	 {"name":"Absent","uri_check":"` + srv.URL + `/absent/{account}","e_code":200,"m_code":404},
	 {"name":"Limited","uri_check":"` + srv.URL + `/limited/{account}","e_code":200,"m_code":404},
	 {"name":"Odd","uri_check":"` + srv.URL + `/odd/{account}","e_code":200,"m_code":404}]`
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte(list), 0o600)
	sm, err := New(Config{SitesFile: path})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var got []models.Finding
	var mu sync.Mutex
	err = sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); got = append(got, f); mu.Unlock() })
	if err != nil {
		t.Fatal(err)
	}
	var table string
	for _, f := range got {
		if f.Category == "toolrun" && f.Source == "social: every check" {
			table = f.Details["output"]
		}
	}
	for _, want := range []string{"Found\tbob\tfound\t200", "Absent\tbob\tnot found\t404", "Limited\tbob\tblocked: too many requests (HTTP 429)\t429", "Odd\tbob\tinconclusive: the response matched no signature\t418"} {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}
}

func TestIsWallByTitleOnly(t *testing.T) {
	for _, b := range []string{"<title>Just a moment...</title>", "<title>Log in</title>", "<title>Вход</title>", "<title>Security Verification</title>", "<title>Account Suspended</title>", "<title>Making sure you&#39;re not a bot!</title>", "<title>x</title><meta property=\"og:title\" content=\"Sign In\">"} {
		if !isWall(b) {
			t.Errorf("%q should be a wall", b)
		}
	}
	for _, b := range []string{"<title>alice (@alice) - Profile</title><p>log in to follow</p>", "no title at all"} {
		if isWall(b) {
			t.Errorf("%q should not be a wall", b)
		}
	}
}

func TestIsMissingTitle(t *testing.T) {
	for _, b := range []string{"<title>User not found | Hashnode</title>", "<title>Parece que esta página não existe</title>", "<title>404 - Not Found</title>"} {
		if !isMissingTitle(b) {
			t.Errorf("%q should read as missing", b)
		}
	}
	if isMissingTitle("<title>alice - Profile</title>") {
		t.Error("a normal profile title must not read as missing")
	}
}

// P1: a site whose signature cannot tell a profile from its own sign-up/landing page (status-only check) must not report
// the account as found, and the platform's logo is never kept as the account's avatar.
func TestGenericPagesAreNotFoundAccounts(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../pagecheck/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/signup/"):
			_, _ = w.Write([]byte(read("replit_signup.html")))
		case strings.HasPrefix(r.URL.Path, "/landing/"):
			_, _ = w.Write([]byte(read("taplink_landing.html")))
		case r.URL.Path == "/real/sudosoc": // only the real name has a page; a random one is a 404
			_, _ = w.Write([]byte(read("profile_ok.html")))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	list := `[{"name":"Signup","uri_check":"` + srv.URL + `/signup/{account}","e_code":200,"m_code":404},
	 {"name":"Landing","uri_check":"` + srv.URL + `/landing/{account}","e_code":200,"m_code":404},
	 {"name":"Real","uri_check":"` + srv.URL + `/real/{account}","e_code":200,"m_code":404}]`
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte(list), 0o600)
	sm, err := New(Config{SitesFile: path})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	got := map[string]models.Finding{}
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: "sudosoc"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); got[f.Source] = f; mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Signup", "Landing"} {
		if got[s].Status != models.StatusNotFound {
			t.Errorf("%s: a sign-up or landing page is not an account: %+v", s, got[s])
		}
	}
	if got["Real"].Status != models.StatusFound {
		t.Errorf("a real profile must still be found: %+v", got["Real"])
	}
}

// P2: a status-only signature on a site that answers 200 for any name (typical forum template) is rejected by the
// automatic control check; the same site with a real answer is kept and marked as confirmed.
func TestStatusOnlyHitsAreCheckedWithARandomName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/anything/"):
			_, _ = w.Write([]byte("<html><title>Member list</title>welcome</html>")) // 200 for every name
		case r.URL.Path == "/strict/bob":
			_, _ = w.Write([]byte("<html><title>bob</title>bob's page</html>"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	list := `[{"name":"Forum Template","uri_check":"` + srv.URL + `/anything/{account}","e_code":200,"m_code":404,"tags":["forum"]},
	 {"name":"Strict","uri_check":"` + srv.URL + `/strict/{account}","e_code":200,"m_code":404}]`
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte(list), 0o600)
	sm, err := New(Config{SitesFile: path, Tier: LevelAll})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	got := map[string]models.Finding{}
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); got[f.Source] = f; mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	if f := got["Forum Template"]; f.Status != models.StatusNotFound {
		t.Errorf("a site that answers 200 for any name must not give a hit: %+v", f)
	}
	f := got["Strict"]
	if f.Status != models.StatusFound || !strings.HasPrefix(f.Details["verification"], "confirmed") || f.Details["unverified"] != "" {
		t.Errorf("a confirmed hit: %+v", f)
	}
}

// P2: one site described several times (Peoople: Star, Unicorn, Influencer, Creator) is one finding for one profile.
func TestOneSiteWithSeveralDefinitionsIsReportedOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/bob/") {
			_, _ = w.Write([]byte(`<html><title>bob</title>"@type":"BreadcrumbList"</html>`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	var defs []string
	for _, k := range []string{"star", "unicorn", "influencer", "creator"} {
		defs = append(defs, `{"name":"Peoople (`+k+`)","uri_check":"`+srv.URL+`/en/`+k+`/{account}/","e_code":200,"e_string":"BreadcrumbList","m_code":404}`)
	}
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte("["+strings.Join(defs, ",")+"]"), 0o600)
	sm, err := New(Config{SitesFile: path})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var found []models.Finding
	var table string
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) {
		mu.Lock()
		defer mu.Unlock()
		if f.Status == models.StatusFound && f.Category != "toolrun" {
			found = append(found, f)
		}
		if f.Source == "social: every check" {
			table = f.Details["output"]
		}
	}); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("the same site must be reported once, got %d: %+v", len(found), found)
	}
	if strings.Count(table, "the same profile as") != 3 {
		t.Errorf("the other definitions stay visible in the table of checks:\n%s", table)
	}
}

// scanSites runs the module over a one-off site list and returns every finding.
func scanSites(t *testing.T, defs []string, cfg Config) []models.Finding {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte("["+strings.Join(defs, ",")+"]"), 0o600)
	cfg.SitesFile = path
	sm, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var out []models.Finding
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) {
		mu.Lock()
		out = append(out, f)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRateLimitedChecksAreRetriedAndBotChecksAreNot(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/flaky/"): // limited once, fine afterwards
			if n == 1 {
				w.WriteHeader(429)
				return
			}
			w.WriteHeader(404)
		case strings.HasPrefix(r.URL.Path, "/limited/"): // limited every time
			w.WriteHeader(429)
		case strings.HasPrefix(r.URL.Path, "/botcheck/"):
			_, _ = w.Write([]byte(`<html><title>Just a moment...</title>Checking your browser</html>`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	def := func(n string) string {
		return `{"name":"` + n + `","uri_check":"` + srv.URL + `/` + n + `/{account}","e_code":200,"e_string":"x","m_code":404}`
	}
	fs := scanSites(t, []string{def("flaky"), def("limited"), def("botcheck")}, Config{})
	got := map[string]models.Finding{}
	for _, f := range fs {
		got[f.Source] = f
	}
	if f := got["flaky"]; f.Status != models.StatusNotFound {
		t.Errorf("a rate limit that clears must end as a normal answer, got %s %v", f.Status, f.Details)
	}
	if f := got["limited"]; f.Status != models.StatusError || models.CauseOf(f.Details["error"]) != models.CauseRateLimited {
		t.Errorf("a site that keeps limiting is a rate_limited gap, got %s %v", f.Status, f.Details)
	}
	if hits["/limited/bob"] != 2 {
		t.Errorf("limited site: first pass plus one retry, got %d requests", hits["/limited/bob"])
	}
	if hits["/botcheck/bob"] != 1 {
		t.Errorf("a bot check is never retried or worked around, got %d requests", hits["/botcheck/bob"])
	}
	if f := got["botcheck"]; models.CauseOf(f.Details["error"]) != models.CauseBotCheck {
		t.Errorf("bot check cause: %v", f.Details)
	}
}

func TestOnlySitesKeepsJustTheNamedSites(t *testing.T) {
	defs := []string{`{"name":"A","uri_check":"http://a.invalid/{account}","e_code":200,"m_code":404}`,
		`{"name":"B","uri_check":"http://b.invalid/{account}","e_code":200,"m_code":404}`}
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte("["+strings.Join(defs, ",")+"]"), 0o600)
	sm, err := New(Config{SitesFile: path, OnlySites: []string{"B"}})
	if err != nil {
		t.Fatal(err)
	}
	if sm.SiteCount() != 1 || sm.sites[0].Name != "B" {
		t.Errorf("only B expected, got %d", sm.SiteCount())
	}
}

type fakeDNS struct {
	mu    sync.Mutex
	calls map[string]int
	gone  map[string]bool
	down  bool // the resolver itself fails
}

func (f *fakeDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[host]++
	if f.down {
		return nil, &net.DNSError{Err: "server misbehaving", Name: host}
	}
	if f.gone[host] {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return []string{"192.0.2.1"}, nil
}

func TestADefinitionIsDeadOnlyWhenDNSSaysSoTwiceAndTheResolverWorks(t *testing.T) {
	oldPause, oldRes := deadPause, dnsResolver
	deadPause = 0
	defer func() { deadPause, dnsResolver = oldPause, oldRes }()
	ctx := context.Background()
	if !confirmGone(ctx, &fakeDNS{gone: map[string]bool{"dead.example": true}}, "dead.example") {
		t.Error("two NXDOMAIN answers and a working control mean the name is gone")
	}
	if confirmGone(ctx, &fakeDNS{gone: map[string]bool{}}, "alive.example") {
		t.Error("a name that resolves is not gone")
	}
	if confirmGone(ctx, &fakeDNS{gone: map[string]bool{"dead.example": true}, down: true}, "dead.example") {
		t.Error("a broken resolver proves nothing")
	}
}

func TestDeadDefinitionsAreSwitchedOffOnlyAfterTwoSeparateRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dead.json")
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if off := noteDead(path, []string{"Gone"}, t0); len(off) != 0 {
		t.Fatalf("one run is not enough: %v", off)
	}
	if off := noteDead(path, []string{"Gone"}, t0.Add(10*time.Minute)); len(off) != 0 {
		t.Fatalf("the same hour is the same run: %v", off)
	}
	if off := noteDead(path, []string{"Gone"}, t0.Add(3*time.Hour)); len(off) != 1 || off[0] != "Gone" {
		t.Fatalf("a second run confirms it: %v", off)
	}
}

func TestDeadHostIsReportedAsADeadDefinition(t *testing.T) {
	oldPause, oldRes := deadPause, dnsResolver
	deadPause, dnsResolver = 0, &fakeDNS{gone: map[string]bool{"gone.invalid": true}}
	oldRetry := retryPause
	retryPause = 0
	defer func() { deadPause, dnsResolver, retryPause = oldPause, oldRes, oldRetry }()
	fs := scanSites(t, []string{`{"name":"Gone","uri_check":"http://gone.invalid/{account}","e_code":200,"m_code":404}`}, Config{})
	var got models.Finding
	for _, f := range fs {
		if f.Source == "Gone" {
			got = f
		}
	}
	if got.Status != models.StatusError || models.CauseOf(got.Details["error"]) != models.CauseDead {
		t.Errorf("a gone host is a dead definition, not a plain DNS gap: %v", got.Details)
	}
}

// B7: a page that matches neither signature is only worth keeping when the site answers a random name differently.
func TestUnknownAnswerIsCheckedAgainstARandomName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/tpl/"): // the same template for any name
			w.WriteHeader(203)
			_, _ = w.Write([]byte("<html><title>Members</title>" + strings.Repeat("x", 400) + "</html>"))
		case strings.HasPrefix(r.URL.Path, "/diff/bob"):
			w.WriteHeader(203)
			_, _ = w.Write([]byte("<html><title>bob - Members</title>" + strings.Repeat("profile ", 300) + "</html>"))
		case strings.HasPrefix(r.URL.Path, "/diff/"):
			w.WriteHeader(203)
			_, _ = w.Write([]byte("<html><title>No such member</title>short</html>"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	list := `[{"name":"Template Forum","uri_check":"` + srv.URL + `/tpl/{account}","e_code":200,"m_code":404},
	 {"name":"Different Forum","uri_check":"` + srv.URL + `/diff/{account}","e_code":200,"m_code":404}]`
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte(list), 0o600)
	sm, err := New(Config{SitesFile: path, Tier: LevelAll})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	got := map[string]models.Finding{}
	var mu sync.Mutex
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); got[f.Source] = f; mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	if f := got["Template Forum"]; f.Status != models.StatusNotFound {
		t.Errorf("the same template for a random name is no evidence: %+v", f)
	}
	f := got["Different Forum"]
	if f.Status != models.StatusUncertain || f.Confidence != 0.5 || f.Details["unverified"] != "yes" || !strings.Contains(f.Details["verification"], "different page") {
		t.Errorf("a differing answer lifts the hit but keeps it unverified: %+v", f)
	}
}

// A few sites that never answer must not keep the second pass (and the collector) busy: it stops at its time budget, says which
// phase it is in, and reports the sites it did not get to as gaps with the reason.
func TestRetryPhaseStopsAtItsBudgetAndNamesTheGaps(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		if n == 1 { // first look: the connection drops, a transient failure
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					_ = c.Close()
					return
				}
			}
		}
		if strings.HasPrefix(r.URL.Path, "/fast/") {
			w.WriteHeader(404)
			return
		}
		select { // a host that answers the second look only after many seconds
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	defer srv.Close()
	def := func(n string) string {
		return `{"name":"` + n + `","uri_check":"` + srv.URL + `/` + n + `/{account}","e_code":200,"e_string":"x","m_code":404}`
	}
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte("["+strings.Join([]string{def("fast"), def("slow1"), def("slow2"), def("slow3")}, ",")+"]"), 0o600)
	sm, err := New(Config{SitesFile: path, RetryBudget: 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	type ph struct {
		name  string
		n     int
		until time.Time
	}
	var phases []ph
	var out []models.Finding
	var emu sync.Mutex
	start := time.Now()
	err = sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p,
		Phase: func(name string, n int, until time.Time) {
			emu.Lock()
			phases = append(phases, ph{name, n, until})
			emu.Unlock()
		}},
		func(f models.Finding) { emu.Lock(); out = append(out, f); emu.Unlock() })
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took > 5*time.Second {
		t.Fatalf("the second pass was not capped: scan took %s", took)
	}
	var names []string
	for _, x := range phases {
		names = append(names, x.name)
	}
	if strings.Join(names, ",") != "scan,retry,finish" || phases[1].n != 4 || phases[1].until.Before(start) {
		t.Errorf("phases %+v", phases)
	}
	gaps := 0
	for _, f := range out {
		switch f.Source {
		case "fast":
			if f.Status != models.StatusNotFound {
				t.Errorf("a site that answers on the second look ends as a normal answer: %s %v", f.Status, f.Details)
			}
		case "slow1", "slow2", "slow3":
			if f.Status != models.StatusError || !strings.Contains(f.Details["error"], "retry budget exhausted") || models.CauseOf(f.Details["error"]) != models.CauseRetryBudget {
				t.Errorf("%s: %s %v", f.Source, f.Status, f.Details)
			}
			gaps++
		}
	}
	if gaps != 3 {
		t.Errorf("want 3 gaps, got %d in %+v", gaps, out)
	}
	if !models.Transient(models.CauseRetryBudget) {
		t.Error("a gap left by the budget must be retryable")
	}
}

// More slow sites than the second pass runs at once: those it never started are gaps too, and the pass still ends at its budget.
func TestRetryBudgetCoversSitesThatNeverStarted(t *testing.T) {
	old := retryPause
	retryPause = 0
	defer func() { retryPause = old }()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		if hj, ok := w.(http.Hijacker); ok && n == 1 {
			if c, _, err := hj.Hijack(); err == nil {
				_ = c.Close()
				return
			}
		}
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	defer srv.Close()
	var defs []string
	for i := 0; i < 20; i++ {
		n := "s" + strconv.Itoa(i)
		defs = append(defs, `{"name":"`+n+`","uri_check":"`+srv.URL+`/`+n+`/{account}","e_code":200,"e_string":"x","m_code":404}`)
	}
	start := time.Now()
	fs := scanSites(t, defs, Config{RetryBudget: 300 * time.Millisecond})
	if time.Since(start) > 5*time.Second {
		t.Fatalf("not capped: %s", time.Since(start))
	}
	gaps := 0
	for _, f := range fs {
		if f.Status == models.StatusError && strings.Contains(f.Details["error"], "retry budget exhausted") {
			gaps++
		}
	}
	if gaps != 20 {
		t.Errorf("want 20 gaps with the reason, got %d", gaps)
	}
}
