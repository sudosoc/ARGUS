// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package ip

import "testing"

func TestCdnProvider(t *testing.T) {
	if cdnProvider("", "Cloudflare, Inc.") != "Cloudflare" || cdnProvider("Akamai Technologies") != "Akamai" {
		t.Error("known CDNs must be named")
	}
	if cdnProvider("Hetzner Online GmbH", "") != "" {
		t.Error("an ordinary host is not a CDN")
	}
}
