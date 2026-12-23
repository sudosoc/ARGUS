// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package fetch is how ARGUS reads a public page: one place that
//
//   - refuses addresses that are not public hosts (and checks every redirect),
//   - spaces requests to the same host out (rate limiting) and limits how many run at once,
//   - keeps a short-lived cache so a page asked for twice in a few minutes is read once,
//   - names the outcome precisely (page read, not found, sign-in page, challenge, rate limited, blocked, timeout, network),
//   - and records what was read as Evidence: the address, the time, the status and a SHA-256 of the body.
//
// Nothing here signs in or sends a credential. An outcome that is not "ok" is a fact about access, never proof that a
// person or an account does not exist.
package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/hostgov"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

// Access says what happened when a page was asked for.
const (
	OK          = "ok"
	NotFound    = "not_found"
	SignIn      = "sign_in"      // the site answered with a sign-in page
	Challenge   = "challenge"    // a bot check (for example Cloudflare's "just a moment")
	RateLimited = "rate_limited" // HTTP 429
	Blocked     = "blocked"      // HTTP 401/403/451
	Timeout     = "timeout"
	Network     = "network"
	Unsafe      = "unsafe" // not a public host, or a redirect to one
	Error       = "error"  // any other HTTP status
)

// Options tune one request.
type Options struct {
	Timeout time.Duration
	MaxBody int64
	Headers map[string]string
	NoCache bool
	Module  string // recorded on the evidence
}

// Page is the result of one read.
type Page struct {
	Body     []byte
	Status   int
	Final    string
	Access   string
	Cached   bool
	Evidence models.Evidence
	Header   http.Header
}

// OKPage reports whether the page was read.
func (p Page) OKPage() bool { return p.Access == OK }

// Rewrite lets tests send every request to a local server. It is never set in production.
var Rewrite = func(u string) string { return u }

// HostInterval is the least time between two requests to the same host (ARGUS_HOST_INTERVAL_MS overrides it).
var HostInterval = durationEnv("ARGUS_HOST_INTERVAL_MS", time.Millisecond, 600*time.Millisecond)

// PerHost is how many requests to one host may be in flight at once.
var PerHost = 2

// CacheTTL is how long a read is kept (ARGUS_CACHE_TTL, in seconds; 0 switches the cache off).
var CacheTTL = durationEnv("ARGUS_CACHE_TTL", time.Second, 10*time.Minute)

const (
	cacheEntries  = 256
	cacheMaxBytes = 48 << 20
	maxRedirects  = 4
)

func durationEnv(name string, unit, def time.Duration) time.Duration {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return time.Duration(n) * unit
		}
	}
	return def
}

// Fetcher reads pages through one HTTP client. Use For to get the shared one.
type Fetcher struct {
	c     *httpx.Client
	mu    sync.Mutex
	cache map[string]cached
	order []string
	bytes int
	hosts map[string]*hostSlot
}

type cached struct {
	page Page
	at   time.Time
	neg  bool // a refusal (blocked, rate limited, bot check, sign-in): remembered only briefly and only in memory
}

// NegativeTTL is how long, inside one run, a wall (blocked, bot check, sign-in page) is remembered so the same address is not asked for again at once.
// Walls are never written to disk, and a rate limit (429) is never remembered at all: both may change by the next try.
const NegativeTTL = 5 * time.Minute

type hostSlot struct {
	sem chan struct{}
}

type sharedKeyType struct{}

var sharedKey = sharedKeyType{}

// For returns the Fetcher shared by every module that uses client c, so the cache and the per-host limits are global.
func For(c *httpx.Client) *Fetcher {
	// The Fetcher lives on the client itself: when a scan drops its client, the page cache goes with it.
	if f, ok := c.Shared.Load(sharedKey); ok {
		return f.(*Fetcher)
	}
	f := &Fetcher{c: c, cache: map[string]cached{}, hosts: map[string]*hostSlot{}}
	actual, _ := c.Shared.LoadOrStore(sharedKey, f)
	return actual.(*Fetcher)
}

// Get reads rawURL.
func (f *Fetcher) Get(ctx context.Context, rawURL string, o Options) Page {
	ev := models.Evidence{Kind: "page", URL: rawURL, FetchedAt: time.Now().UTC(), Module: o.Module}
	fail := func(access, note string) Page {
		ev.Access, ev.Note = access, note
		return Page{Access: access, Evidence: ev, Final: rawURL}
	}
	if err := media.CheckURL(ctx, rawURL); err != nil {
		if strings.Contains(err.Error(), "cannot resolve") { // a DNS problem is a network problem, not a refusal to read a private address
			return fail(Network, "the host name could not be resolved: "+err.Error())
		}
		return fail(Unsafe, "not a public host: "+err.Error())
	}
	key := rawURL
	if a := o.Headers["Accept"]; a != "" { // a different Accept can mean a different document
		key += "\x00" + a
	}
	var limit int64
	var stale *staleCopy
	if !o.NoCache && CacheTTL > 0 {
		if p, ok := f.lookup(key); ok {
			cacheCount.cache.Add(1)
			return p
		}
		stale, _ = diskStale(key) // an old copy that the site can confirm with a 304
	}
	cur := rawURL
	var resp *httpx.Response
	for hop := 0; ; hop++ {
		host := hostOf(cur)
		release, err := f.acquire(ctx, host)
		if err != nil {
			return fail(Timeout, "waiting for the host's turn: "+err.Error())
		}
		t := o.Timeout
		if t == 0 {
			t = 20 * time.Second
		}
		mb := o.MaxBody
		if mb == 0 {
			mb = 3 << 20
		}
		limit = mb
		hdr := map[string]string{"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", "Accept-Language": "en-US,en;q=0.9"}
		for k, v := range o.Headers {
			hdr[k] = v
		}
		if stale != nil && hop == 0 {
			for k, v := range stale.conditionalHeaders() {
				hdr[k] = v
			}
		}
		r, err := f.c.Do(ctx, httpx.Request{URL: Rewrite(cur), NoRedirect: true, PublicOnly: true, Spaced: true, Timeout: t, MaxBody: mb, Headers: hdr})
		release()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") || strings.Contains(strings.ToLower(err.Error()), "deadline") {
				return fail(Timeout, err.Error())
			}
			return fail(Network, err.Error())
		}
		if r.StatusCode == http.StatusNotModified && stale != nil && hop == 0 {
			p := stale.confirmed(time.Now())
			cacheCount.reval.Add(1)
			f.store(key, p)
			return p
		}
		if r.StatusCode >= 300 && r.StatusCode < 400 {
			loc := r.Header.Get("Location")
			if loc == "" || hop >= maxRedirects {
				ev.Status = r.StatusCode
				return fail(Error, "redirect without a destination, or too many redirects")
			}
			base, err := url.Parse(cur)
			if err != nil {
				return fail(Error, "bad address")
			}
			next, err := base.Parse(loc)
			if err != nil {
				return fail(Error, "bad redirect")
			}
			if err := media.CheckURL(ctx, next.String()); err != nil {
				return fail(Unsafe, "the address redirects to a host that is not public")
			}
			cur = next.String()
			continue
		}
		resp = r
		break
	}
	cacheCount.fetched.Add(1)
	sum := sha256.Sum256(resp.Body)
	ev.Final, ev.Status, ev.SHA256, ev.Bytes = cur, resp.StatusCode, hex.EncodeToString(sum[:]), len(resp.Body)
	truncated := limit > 0 && int64(len(resp.Body)) >= limit
	cbody := resp.Body
	if resp.StatusCode == 200 && isData(cbody) { // JSON or a feed: a word such as "captcha" inside a post is content, not a wall
		cbody = nil
	}
	access := Classify(resp.StatusCode, cur, cbody)
	ev.Access = access
	if access == Challenge && resp.StatusCode < 400 { // a bot check served with 200: tell the governor, the status alone would not
		f.c.Gov.Report(hostOf(cur), hostgov.Refusal, 0)
	}
	if resp.StatusCode >= 600 {
		ev.Note = fmt.Sprintf("the site answered the non-standard HTTP status %d, which is outside the standard range and is how some sites refuse automated readers%s", resp.StatusCode, bodyHint(resp.Body))
	}
	// The evidence hash above covers the bytes as served; what is read and shown is converted to UTF-8.
	resp.Body = ToUTF8(resp.Body, resp.Header.Get("Content-Type"))
	p := Page{Body: resp.Body, Status: resp.StatusCode, Final: cur, Access: access, Evidence: ev, Header: resp.Header}
	if !o.NoCache && CacheTTL > 0 && !truncated { // a page cut at this reader's limit must not be served to a reader that wants more
		switch access {
		case OK, NotFound:
			f.store(key, p)
		case Blocked, SignIn, Challenge: // walls put up on purpose; a rate limit is transient and is never remembered
			f.storeNeg(key, p)
		}
	}
	return p
}

// ------------------------------------------------------------------ classification

var (
	titleRe     = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	signInTitle = regexp.MustCompile(`(?i)^(log ?in|sign ?in|sign ?up|log ?on)\s*([•|\-–—:]|$)|\blog ?in (to|or|into|with)\b|\bsign ?in (to|or|with)\b|\bsign ?up (for|to|or)\b|\blog in or sign up\b|[•|\-–—] ?(log ?in|sign ?in)$`)
	challengeRe = regexp.MustCompile(`(?i)(just a moment\.\.\.|attention required|verify you are human|cf-chl|checking your browser|are you a robot|captcha)`)
	loginPath   = regexp.MustCompile(`(?i)/(accounts/login|login|signin|sign-in|checkpoint|i/flow/login|authwall|uas/login)(/|\?|$)`)
)

// Classify names the outcome of an answer from its status, final address and body.
func Classify(status int, final string, body []byte) string {
	switch {
	case status == 404 || status == 410:
		return NotFound
	case status == 429:
		return RateLimited
	case status == 401 || status == 403 || status == 451:
		if challengeRe.Match(head(body)) {
			return Challenge
		}
		return Blocked
	case status >= 600 || status < 100:
		// not an HTTP status at all (the standard ones end at 599): sites that answer 600 to automated readers are refusing them
		return Blocked
	case status >= 400:
		return Error
	}
	if loginPath.MatchString(final) {
		return SignIn
	}
	h := head(body)
	if challengeRe.Match(h) {
		return Challenge
	}
	if m := titleRe.FindSubmatch(h); m != nil {
		t := strings.TrimSpace(string(m[1]))
		if len(t) < 80 && signInTitle.MatchString(t) {
			return SignIn
		}
	}
	return OK
}

// isData reports a JSON document or an RSS/Atom/XML feed (not XHTML), whose text is content and never a wall page.
func isData(b []byte) bool {
	t := bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), " \t\r\n")
	if len(t) == 0 {
		return false
	}
	if t[0] == '{' || t[0] == '[' {
		return true
	}
	l := bytes.ToLower(t[:min(len(t), 400)])
	if bytes.HasPrefix(l, []byte("<rss")) || bytes.HasPrefix(l, []byte("<feed")) {
		return true
	}
	return bytes.HasPrefix(l, []byte("<?xml")) && !bytes.Contains(l, []byte("<html")) && !bytes.Contains(l, []byte("xhtml"))
}

func head(b []byte) []byte {
	if len(b) > 24<<10 {
		return b[:24<<10]
	}
	return b
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(p.Hostname())
}

// ------------------------------------------------------------------ cache

func (f *Fetcher) lookup(key string) (Page, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.cache[key]
	if !ok {
		if CacheTTL > 0 {
			return diskLookup(key)
		}
		return Page{}, false
	}
	ttl := CacheTTL
	if e.neg && NegativeTTL < ttl {
		ttl = NegativeTTL
	}
	if time.Since(e.at) > ttl {
		f.drop(key)
		return Page{}, false
	}
	p := e.page
	p.Cached = true
	p.Evidence.Cached = true // FetchedAt stays the time it was really read
	return p, true
}

// storeNeg remembers a refusal in memory only.
func (f *Fetcher) storeNeg(key string, p Page) { f.keep(key, p, true) }

func (f *Fetcher) store(key string, p Page) {
	diskStore(key, p)
	f.keep(key, p, false)
}

func (f *Fetcher) keep(key string, p Page, neg bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(p.Body) > cacheMaxBytes/4 {
		return
	}
	if _, ok := f.cache[key]; ok {
		f.drop(key)
	}
	f.cache[key] = cached{p, time.Now(), neg}
	f.order = append(f.order, key)
	f.bytes += len(p.Body)
	for (len(f.order) > cacheEntries || f.bytes > cacheMaxBytes) && len(f.order) > 0 {
		f.drop(f.order[0])
	}
}

func (f *Fetcher) drop(key string) {
	if e, ok := f.cache[key]; ok {
		f.bytes -= len(e.page.Body)
		delete(f.cache, key)
	}
	for i, k := range f.order {
		if k == key {
			f.order = append(f.order[:i], f.order[i+1:]...)
			break
		}
	}
}

// CacheStats reports how many pages and bytes are cached (for tests and the memory check).
func (f *Fetcher) CacheStats() (entries, bytes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cache), f.bytes
}

// ------------------------------------------------------------------ rate limiting

// acquire waits for this host's turn: at most PerHost requests at once and HostInterval between two starts.
func (f *Fetcher) acquire(ctx context.Context, host string) (func(), error) {
	f.mu.Lock()
	h := f.hosts[host]
	if h == nil {
		h = &hostSlot{sem: make(chan struct{}, PerHost)}
		f.hosts[host] = h
	}
	f.mu.Unlock()
	select {
	case h.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	wait := f.c.Gov.Reserve(host, HostInterval)
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			<-h.sem
			return nil, ctx.Err()
		}
	}
	return func() { <-h.sem }, nil
}

// bodyHint quotes the first words of a refusal page so the reason is visible instead of guessed.
func bodyHint(b []byte) string {
	t := strings.Join(strings.Fields(tagStrip.ReplaceAllString(string(head(b)), " ")), " ")
	if t == "" {
		return " (empty page)"
	}
	if len(t) > 120 {
		t = t[:120] + "…"
	}
	return ` (page says: "` + t + `")`
}

var tagStrip = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>|<[^>]*>`)
