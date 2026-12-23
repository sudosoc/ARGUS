// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

// A site definition whose domain no longer exists answers every check with a DNS error. That is not a coverage gap of the run, it is a
// dead definition. A single failed lookup proves nothing (a flaky resolver looks the same), so a name is called gone only when
//   - the resolver says "no such host" twice, a moment apart, and
//   - a control name (one that surely exists) resolves at the same time, so the resolver itself is working;
//
// and a definition is switched off for later runs only after it was found gone in two different runs at least an hour apart.

type hostResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
}

var (
	dnsResolver hostResolver = net.DefaultResolver
	deadPause                = 1500 * time.Millisecond
	controlHost              = "example.com"
)

func notFound(err error) bool {
	var de *net.DNSError
	if e, ok := err.(*net.DNSError); ok {
		de = e
	}
	return de != nil && de.IsNotFound
}

// confirmGone reports whether the host's name no longer exists.
func confirmGone(ctx context.Context, r hostResolver, host string) bool {
	if host == "" {
		return false
	}
	if _, err := r.LookupHost(ctx, host); !notFound(err) {
		return false
	}
	if _, err := r.LookupHost(ctx, controlHost); err != nil {
		return false // the resolver is not working: nothing can be concluded
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(deadPause):
	}
	_, err := r.LookupHost(ctx, host)
	return notFound(err)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// goneHosts remembers, for one run, which hosts were confirmed gone (or not), so each is asked about once.
type goneHosts struct {
	mu   sync.Mutex
	seen map[string]bool
	site map[string]string // host -> a site definition that uses it
}

func (g *goneHosts) check(ctx context.Context, host, site string) bool {
	g.mu.Lock()
	if g.seen == nil {
		g.seen, g.site = map[string]bool{}, map[string]string{}
	}
	if v, ok := g.seen[host]; ok {
		g.mu.Unlock()
		return v
	}
	g.mu.Unlock() // the lookups take seconds: not under the lock
	v := confirmGone(ctx, dnsResolver, host)
	g.mu.Lock()
	g.seen[host] = v
	if v {
		g.site[host] = site
	}
	g.mu.Unlock()
	return v
}

// deadRecord is what the store keeps for one definition.
type deadRecord struct {
	Runs int       `json:"runs"`
	Last time.Time `json:"last"`
}

// deadForget is how long a sighting counts: a definition found gone once long ago and fine since is not "gone in two runs".
const deadForget = 30 * 24 * time.Hour

// deadMu serialises the read-change-write of the store within one process (pivot rounds and two web scans can end together).
var deadMu sync.Mutex

// noteDead records that a definition was found gone in this run and returns the definitions that have now been found gone in two
// runs at least an hour apart, which are safe to switch off. The store is a small JSON file next to the disabled list, written
// atomically; a file that exists but cannot be read is left alone (nothing is recorded, nothing disabled) instead of being
// replaced by this run's names alone.
func noteDead(path string, names []string, now time.Time) (disable []string) {
	if path == "" || len(names) == 0 {
		return nil
	}
	deadMu.Lock()
	defer deadMu.Unlock()
	store := map[string]deadRecord{}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &store) != nil {
			return nil
		}
		if store == nil { // "null"
			store = map[string]deadRecord{}
		}
	}
	for _, n := range names {
		r := store[n]
		if !r.Last.IsZero() && now.Sub(r.Last) >= deadForget {
			r = deadRecord{} // an old sighting is forgotten
		}
		if r.Last.IsZero() || now.Sub(r.Last) >= time.Hour {
			r.Runs++
			r.Last = now
		}
		store[n] = r
		if r.Runs >= 2 {
			disable = append(disable, n)
		}
	}
	if b, err := json.MarshalIndent(store, "", "  "); err == nil {
		_ = writeAtomic(path, b)
	}
	return disable
}

// dohSaysGone asks a resolver outside the operator's network (DNS over HTTPS) whether host has no address. A DNS filter at home or at
// the ISP answers "no such host" for a blocked site that is alive; only a second opinion from outside can tell. It reports true only
// when that resolver also answers NXDOMAIN (Status 3); any other answer, or none, is "not gone". The request goes through the scan's
// own client, so a configured proxy is honoured.
func dohSaysGone(ctx context.Context, c *httpx.Client, base, host string) bool {
	if c == nil || host == "" {
		return false
	}
	resp, err := c.Do(ctx, httpx.Request{URL: base + "?name=" + url.QueryEscape(host) + "&type=A", Timeout: 10 * time.Second,
		Headers: map[string]string{"Accept": "application/dns-json"}})
	if err != nil || resp.StatusCode != 200 {
		return false
	}
	var r struct {
		Status int `json:"Status"`
	}
	return json.Unmarshal(resp.Body, &r) == nil && r.Status == 3
}

// dohBase is the public DNS-over-HTTPS JSON endpoint used for the second opinion.
const dohBase = "https://dns.google/resolve"
