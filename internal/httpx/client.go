// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package httpx provides the hardened HTTP client used by every module:
// tuned timeouts and connection reuse, per-request User-Agent rotation,
// browser-like header spoofing, retry with jittered backoff, and HTTP/SOCKS5
// proxy rotation.
package httpx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/hostgov"
	"github.com/sudosoc/argus/internal/netguard"
)

// Options configures a Client. Zero values select sensible defaults.
type Options struct {
	Timeout      time.Duration // whole-request timeout (default 12s)
	DialTimeout  time.Duration // TCP/TLS connect timeout (default 6s)
	Retries      int           // extra attempts on network error / 429 / 502-504 (default 1)
	MaxBodyBytes int64         // response body cap (default 512 KiB)
	MaxRedirects int           // redirects followed when enabled (default 8)
	MaxDials     int           // simultaneous connection attempts incl. DNS lookups (default 96)
	MaxInFlight  int           // simultaneous requests across all modules (default 110)
	Proxies      []string      // http://, https://, socks5:// or socks5h:// ; rotated round-robin
	InsecureTLS  bool          // skip certificate verification (off by default)
}

func (o *Options) defaults() {
	if o.Timeout <= 0 {
		o.Timeout = 12 * time.Second
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = 6 * time.Second
	}
	if o.Retries < 0 {
		o.Retries = 0
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = 512 << 10
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = 8
	}
	if o.MaxDials <= 0 {
		o.MaxDials = 96
	}
	if o.MaxInFlight <= 0 {
		o.MaxInFlight = 110
	}
}

// Request describes one HTTP call.
type Request struct {
	Method     string // default GET
	URL        string
	Headers    map[string]string // override the spoofed defaults
	Body       string
	NoRedirect bool          // return the first response instead of following redirects
	Timeout    time.Duration // per-call override of the client timeout (0 = client default)
	MaxBody    int64         // per-call override of the response size cap (0 = client default)
	NoRetry    bool          // make one attempt only (status probes: a slow answer is the answer)
	// PublicOnly refuses, at connect time, any address that is not on the public internet (DNS-rebinding guard for
	// URLs that came from target-controlled content). Leave it off for hosts the operator typed. It cannot apply
	// when a proxy is configured, because then the proxy resolves the host.
	PublicOnly bool
	// Spaced says the caller has already waited for the host governor's turn (internal/fetch does), so Do must not wait again.
	Spaced bool
}

// Response is the (body-capped) result of a Request.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
	FinalURL   string
	Elapsed    time.Duration
}

// Client is safe for concurrent use.
type Client struct {
	opts     Options
	slots    chan struct{} // limits requests in flight; waiting here does not count against a request's timeout
	follow   *http.Client
	noFollow *http.Client
	// guarded twins use a transport whose dialer checks resolved addresses; separate pools so a connection opened
	// without the check is never reused for a guarded request.
	gFollow   *http.Client
	gNoFollow *http.Client
	hosts     sync.Map // host -> chan struct{}: at most perHost requests to one site at once

	// Shared holds per-client state that other packages keep next to the client (the page reader's cache), so it is
	// released with the client instead of living in a global registry for the life of the process.
	Shared sync.Map

	// Gov remembers which hosts asked for fewer requests and spaces later requests to them out. Never nil.
	Gov *hostgov.Gov
}

// perHost bounds simultaneous requests to a single host. Many site definitions share one platform (forums, Discourse
// communities, wikis); hammering it with dozens of probes at once is what turns a working site into a stream of 429s.
const perHost = 6

func (c *Client) hostSlot(raw string) chan struct{} {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	v, _ := c.hosts.LoadOrStore(strings.ToLower(u.Host), make(chan struct{}, perHost))
	return v.(chan struct{})
}

// New builds a Client. It returns an error for malformed proxy URLs.
func New(o Options) (*Client, error) {
	o.defaults()

	proxies, err := parseProxies(o.Proxies)
	if err != nil {
		return nil, err
	}

	tr := &http.Transport{
		DialContext:           limitedDial(&net.Dialer{Timeout: o.DialTimeout, KeepAlive: 30 * time.Second}, o.MaxDials),
		TLSHandshakeTimeout:   o.DialTimeout,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          2048,
		MaxIdleConnsPerHost:   8,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: o.InsecureTLS}, //nolint:gosec // opt-in flag
	}
	if len(proxies) > 0 {
		var n atomic.Uint64
		tr.Proxy = func(*http.Request) (*url.URL, error) {
			return proxies[(n.Add(1)-1)%uint64(len(proxies))], nil
		}
	}

	// guarded transport: same settings, dialer resolves and checks the address itself
	gt := tr.Clone()
	baseDial := limitedDial(&net.Dialer{Timeout: o.DialTimeout, KeepAlive: 30 * time.Second}, o.MaxDials)
	gt.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return netguard.GuardedDial(ctx, dialFunc(baseDial), net.DefaultResolver, network, addr)
	}

	maxRedir := o.MaxRedirects
	checkRedirect := func(_ *http.Request, via []*http.Request) error {
		if len(via) >= maxRedir {
			return errors.New("too many redirects")
		}
		return nil
	}
	return &Client{
		Gov:       hostgov.New(),
		gFollow:   &http.Client{Transport: gt, CheckRedirect: checkRedirect},
		gNoFollow: &http.Client{Transport: gt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		opts:      o,
		slots:     make(chan struct{}, o.MaxInFlight),
		follow: &http.Client{
			Transport: crossHost{own: tr, other: gt, proxied: len(proxies) > 0},
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= maxRedir {
					return errors.New("too many redirects")
				}
				return nil
			},
		},
		noFollow: &http.Client{
			Transport:     tr,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// crossHost sends a redirect that leaves the host of the first request through the guarded transport, so a public page
// cannot send an unguarded request (a host the operator typed) on to a loopback, link-local or private address. Same-host
// redirects keep the plain transport; with a proxy configured the proxy resolves names and the guard cannot apply.
type crossHost struct {
	own, other http.RoundTripper
	proxied    bool
}

func (t crossHost) RoundTrip(r *http.Request) (*http.Response, error) {
	first := r
	for first.Response != nil && first.Response.Request != nil {
		first = first.Response.Request
	}
	if !t.proxied && !strings.EqualFold(first.URL.Host, r.URL.Host) {
		return t.other.RoundTrip(r)
	}
	return t.own.RoundTrip(r)
}

type publicOnlyKey struct{}

// WithPublicOnly makes every request made under ctx PublicOnly: for targets that were discovered, not typed.
func WithPublicOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, publicOnlyKey{}, true)
}

func parseProxies(raw []string) ([]*url.URL, error) {
	var out []*url.URL
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		u, err := url.Parse(p)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("invalid proxy %q", p)
		}
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return nil, fmt.Errorf("unsupported proxy scheme %q (use http, https, socks5, socks5h)", u.Scheme)
		}
		out = append(out, u)
	}
	return out, nil
}

// Do executes req, retrying transient failures. A non-nil Response is
// returned even for 4xx/5xx statuses; err is only for transport failures.
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	for attempt := 0; ; attempt++ {
		var resp *Response
		var err error
		host := hostKey(req.URL)
		if !req.Spaced && host != "" {
			if w := c.Gov.Reserve(host, 0); w > 0 {
				t := time.NewTimer(w)
				select {
				case <-ctx.Done():
					t.Stop()
					return nil, ctx.Err()
				case <-t.C:
				}
			}
		}
		if hs := c.hostSlot(req.URL); hs != nil {
			select {
			case hs <- struct{}{}:
				resp, err = c.once(ctx, req)
				<-hs
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		} else {
			resp, err = c.once(ctx, req)
		}

		if err == nil && host != "" {
			c.Gov.Report(host, SignalFor(resp.StatusCode), retryAfterRaw(resp.Header))
		}
		retryable := err != nil ||
			resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode >= 502 && resp.StatusCode <= 504)
		if !retryable || req.NoRetry || attempt >= c.opts.Retries {
			return resp, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		backoff := time.Duration(1<<attempt)*400*time.Millisecond +
			time.Duration(rand.Int64N(int64(300*time.Millisecond)))
		if err == nil && resp.StatusCode == http.StatusTooManyRequests {
			// a site that says how long to wait is obeyed (capped), otherwise a rate limit gets a longer pause than a network blip
			if w := retryAfter(resp.Header); w > 0 {
				backoff = w
			} else {
				backoff *= 3
			}
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

func (c *Client) once(ctx context.Context, r Request) (*Response, error) {
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	// The deadline lives on the context (not http.Client.Timeout) so a single
	// request can ask for longer than the client default.
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = c.opts.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, method, r.URL, body)
	if err != nil {
		return nil, err
	}
	spoofHeaders(hr.Header)
	for k, v := range r.Headers {
		hr.Header.Set(k, v)
	}

	hc := c.follow
	if r.NoRedirect {
		hc = c.noFollow
	}
	ctxOnly, _ := ctx.Value(publicOnlyKey{}).(bool)
	if (r.PublicOnly || ctxOnly) && len(c.opts.Proxies) == 0 {
		hc = c.gFollow
		if r.NoRedirect {
			hc = c.gNoFollow
		}
	}

	start := time.Now()
	resp, err := hc.Do(hr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	limit := c.opts.MaxBodyBytes
	if r.MaxBody > 0 {
		limit = r.MaxBody
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	return &Response{
		StatusCode: resp.StatusCode,
		Header:     resp.Header,
		Body:       data,
		FinalURL:   resp.Request.URL.String(),
		Elapsed:    time.Since(start),
	}, nil
}

// spoofHeaders sets a browser-like navigation header set with a fresh
// User-Agent. Accept-Encoding is deliberately left unset so Go negotiates and
// transparently decodes gzip itself.
func spoofHeaders(h http.Header) {
	h.Set("User-Agent", RandomUserAgent())
	h.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	h.Set("Accept-Language", randomAcceptLanguage())
	h.Set("Upgrade-Insecure-Requests", "1")
	h.Set("Sec-Fetch-Dest", "document")
	h.Set("Sec-Fetch-Mode", "navigate")
	h.Set("Sec-Fetch-Site", "none")
	h.Set("Sec-Fetch-User", "?1")
	h.Set("DNT", "1")
}

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

func (f dialFunc) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

// limitedDial caps concurrent connection attempts. Hundreds of simultaneous
// DNS lookups overwhelm many local resolvers and show up as bogus
// "no such host" errors; queueing the dials keeps results trustworthy.
func limitedDial(d *net.Dialer, max int) func(ctx context.Context, network, addr string) (net.Conn, error) {
	sem := make(chan struct{}, max)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return d.DialContext(ctx, network, addr)
	}
}

// hostKey is the name the governor knows a host by.
func hostKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// SignalFor maps an HTTP status to what the host governor learns from it. 404 and the like are normal answers.
func SignalFor(status int) hostgov.Signal {
	switch {
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return hostgov.RateLimit
	case status == http.StatusForbidden:
		return hostgov.Refusal
	}
	return hostgov.OK
}

// retryAfterRaw is the host's own Retry-After (seconds or HTTP-date), not capped: the governor applies its own ceiling.
func retryAfterRaw(h http.Header) time.Duration {
	return hostgov.ParseRetryAfter(h.Get("Retry-After"), time.Now())
}

// retryAfter reads a Retry-After header (seconds or an HTTP-date); the wait inside one request is capped at 6 s so one
// slow site cannot stall a scan. The governor applies the host's full request (up to its own ceiling) to later requests.
func retryAfter(h http.Header) time.Duration {
	d := retryAfterRaw(h)
	if d > 6*time.Second {
		d = 6 * time.Second
	}
	return d
}
