// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package netguard

import (
	"net/netip"
	"testing"
)

func TestReservedRangesAreNotPublic(t *testing.T) {
	for _, s := range []string{"240.0.0.1", "0.1.2.3", "192.0.2.1", "2001:db8::1", "2002:7f00:1::", "2001:0:a00:1::", "::127.0.0.1"} {
		if Public(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as public", s)
		}
	}
	if !Public(netip.MustParseAddr("8.8.8.8")) || !Public(netip.MustParseAddr("2606:4700:4700::1111")) {
		t.Error("ordinary public address refused")
	}
}
