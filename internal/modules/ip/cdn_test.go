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

func TestHostingProvider(t *testing.T) {
	for _, c := range []struct{ org, want string }{
		{"Amazon.com, Inc.", "Amazon AWS"}, {"Hetzner Online GmbH", "Hetzner"}, {"DigitalOcean, LLC", "DigitalOcean"},
		{"Google Cloud", "Google Cloud"}, {"GitHub, Inc.", "GitHub"},
		{"Google LLC", ""}, {"Microsoft Corporation", ""}, {"Telecom Egypt", ""},
	} {
		if got := hostingProvider(c.org, "", ""); got != c.want {
			t.Errorf("hostingProvider(%q) = %q, want %q", c.org, got, c.want)
		}
	}
}
