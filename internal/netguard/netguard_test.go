// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

type fakeResolver map[string][]string

func (f fakeResolver) LookupIPAddr(_ context.Context, h string) ([]net.IPAddr, error) {
	v, ok := f[h]
	if !ok {
		return nil, errors.New("no such host")
	}
	var out []net.IPAddr
	for _, s := range v {
		out = append(out, net.IPAddr{IP: net.ParseIP(s)})
	}
	return out, nil
}

type recDialer struct{ got []string }

func (r *recDialer) DialContext(_ context.Context, _, addr string) (net.Conn, error) {
	r.got = append(r.got, addr)
	return nil, errors.New("dial stub")
}

func TestPublic(t *testing.T) {
	for s, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.0.1": false, "169.254.169.254": false, "::1": false,
		"100.64.0.1": false, "198.18.0.1": false, "64:ff9b::a00:1": false, "::ffff:10.0.0.1": false, "0.0.0.0": false,
	} {
		if got := Public(netip.MustParseAddr(s)); got != want {
			t.Errorf("Public(%s) = %v, want %v", s, got, want)
		}
	}
}

// A name that resolves to a private address at connect time (rebinding) is refused and never dialled.
func TestGuardedDialRefusesRebinding(t *testing.T) {
	d := &recDialer{}
	r := fakeResolver{"evil.example": {"8.8.8.8", "10.0.0.5"}, "ok.example": {"8.8.4.4"}, "lo.example": {"127.0.0.1"}}
	for _, h := range []string{"evil.example", "lo.example"} {
		if _, err := GuardedDial(context.Background(), d, r, "tcp", h+":443"); !errors.Is(err, ErrNotPublic) {
			t.Errorf("%s: err = %v, want ErrNotPublic", h, err)
		}
	}
	if _, err := GuardedDial(context.Background(), d, r, "tcp", "127.0.0.1:80"); !errors.Is(err, ErrNotPublic) {
		t.Errorf("literal loopback not refused: %v", err)
	}
	if len(d.got) != 0 {
		t.Fatalf("dialled despite refusal: %v", d.got)
	}
	GuardedDial(context.Background(), d, r, "tcp", "ok.example:443")
	if len(d.got) != 1 || d.got[0] != "8.8.4.4:443" {
		t.Fatalf("must dial the checked address, got %v", d.got)
	}
}

func TestGuardedDialTestHook(t *testing.T) {
	AllowPrivateForTests(true)
	defer AllowPrivateForTests(false)
	d := &recDialer{}
	GuardedDial(context.Background(), d, fakeResolver{}, "tcp", "127.0.0.1:80")
	if len(d.got) != 1 {
		t.Fatal("test hook should allow loopback")
	}
}
