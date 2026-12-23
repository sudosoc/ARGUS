// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package netguard holds the one definition of "a public internet address" and a dial-time check built on it.
// media.CheckURL uses it before a request; httpx uses it again when the connection is made, so a host name that
// answered with a public address when checked cannot answer with a private one when dialled (DNS rebinding).
package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"

	"github.com/sudosoc/argus/internal/intel"
)

// ErrNotPublic is returned when a host resolves to an address outside the public internet.
var ErrNotPublic = errors.New("refusing to connect: not a public address")

var allowPrivate atomic.Bool

// AllowPrivateForTests lets tests reach a loopback httptest server. Never call it outside tests.
func AllowPrivateForTests(v bool) { allowPrivate.Store(v) }

// PrivateAllowed reports whether the test hook is on.
func PrivateAllowed() bool { return allowPrivate.Load() }

// extraNonPublic lists ranges that intel.PublicIP calls global unicast but that are not the public internet:
// carrier-grade NAT, protocol assignments, benchmarking, NAT64 (can embed a private IPv4) and the old IPv6 site-local range.
var extraNonPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("fec0::/10"),
	// reserved or documentation ranges, and IPv6 forms that can embed a private IPv4 (6to4, Teredo, IPv4-compatible)
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

// Public reports whether a is a globally routable address that is not in one of the extra reserved ranges.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !intel.PublicIP(a) {
		return false
	}
	for _, p := range extraNonPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Resolver looks up host names (net.DefaultResolver in production; replaced in tests).
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// Dialer is the part of net.Dialer that GuardedDial needs.
type Dialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// GuardedDial resolves the host in addr itself, refuses the connection when any resolved address is not public,
// and dials the checked address directly, so the address that was checked is the address that is used.
func GuardedDial(ctx context.Context, d Dialer, r Resolver, network, addr string) (net.Conn, error) {
	if allowPrivate.Load() {
		return d.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else {
		ips, err := r.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if a, ok := netip.AddrFromSlice(ip.IP); ok {
				addrs = append(addrs, a.Unmap())
			}
		}
	}
	if len(addrs) == 0 {
		return nil, errors.New("no addresses for " + host)
	}
	for _, a := range addrs {
		if !Public(a) {
			return nil, ErrNotPublic
		}
	}
	var last error
	for _, a := range addrs {
		c, err := d.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			return c, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}
