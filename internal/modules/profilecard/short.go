// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// shorteners are services whose addresses hide where they lead.
var shorteners = map[string]bool{
	"bit.ly": true, "t.co": true, "tinyurl.com": true, "goo.gl": true, "ow.ly": true, "lnkd.in": true, "buff.ly": true, "is.gd": true,
	"cutt.ly": true, "rebrand.ly": true, "shorturl.at": true, "t.ly": true, "rb.gy": true, "bit.do": true, "tiny.cc": true, "s.id": true, "fb.me": true,
	"youtu.be": false, // a video address, not a hiding place
}

// IsShortener reports whether an address is from a link shortener.
func IsShortener(u string) bool { return shorteners[hostOf(u)] }

// maxExpand is how many shortened addresses a profile may make ARGUS follow.
const maxExpand = 3

// expandShort follows the shortened addresses in links (checked as public hosts, redirects by hand, nothing downloaded beyond
// the first answer) and returns where they lead. The original and the destination are both recorded on the finding.
func expandShort(ctx context.Context, c *httpx.Client, links []string, f *models.Finding) []string {
	var out []string
	n := 0
	for _, l := range links {
		if n >= maxExpand || !IsShortener(l) {
			continue
		}
		n++
		pg := fetch.For(c).Get(ctx, l, fetch.Options{Timeout: 12 * time.Second, MaxBody: 64 << 10, Module: "profilecard"})
		f.Evidence = append(f.Evidence, pg.Evidence)
		if pg.Final != "" && pg.Final != l && pg.Access != fetch.Unsafe {
			if u, err := url.Parse(pg.Final); err == nil && u.Hostname() != "" {
				out = append(out, pg.Final)
				f.Details["expanded: "+strings.TrimPrefix(strings.TrimPrefix(l, "https://"), "http://")] = pg.Final
			}
		}
	}
	return out
}
