// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

// noteDead records that a definition was found gone in this run and returns the definitions that have now been found gone in two
// runs at least an hour apart, which are safe to switch off. The store is a small JSON file next to the disabled list.
func noteDead(path string, names []string, now time.Time) (disable []string) {
	if path == "" || len(names) == 0 {
		return nil
	}
	store := map[string]deadRecord{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &store)
	}
	for _, n := range names {
		r := store[n]
		if r.Last.IsZero() || now.Sub(r.Last) >= time.Hour {
			r.Runs++
			r.Last = now
		}
		store[n] = r
		if r.Runs >= 2 {
			disable = append(disable, n)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		b, _ := json.MarshalIndent(store, "", "  ")
		_ = os.WriteFile(path, b, 0o644)
	}
	return disable
}
