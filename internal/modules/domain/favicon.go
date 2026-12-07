// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

var iconLink = regexp.MustCompile(`(?is)<link\b[^>]*\brel=["'][^"']*\bicon\b[^"']*["'][^>]*>`)
var hrefAttr = regexp.MustCompile(`(?is)\bhref=["']([^"']+)["']`)

// murmur3 is MurmurHash3 (x86, 32 bit, seed 0), the hash internet-wide scanners use to index favicons.
func murmur3(data []byte) int32 {
	const c1, c2 = 0xcc9e2d51, 0x1b873593
	var h uint32
	n := len(data) / 4
	for i := 0; i < n; i++ {
		k := uint32(data[i*4]) | uint32(data[i*4+1])<<8 | uint32(data[i*4+2])<<16 | uint32(data[i*4+3])<<24
		k *= c1
		k = k<<15 | k>>17
		k *= c2
		h ^= k
		h = h<<13 | h>>19
		h = h*5 + 0xe6546b64
	}
	tail := data[n*4:]
	var k uint32
	switch len(tail) {
	case 3:
		k ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k ^= uint32(tail[0])
		k *= c1
		k = k<<15 | k>>17
		k *= c2
		h ^= k
	}
	h ^= uint32(len(data))
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return int32(h)
}

// faviconHash is the number a scanner index stores for a favicon: murmur3 of the base64 text (76-column lines, as Python's
// encodebytes writes it) of the file. Two sites with the same favicon hash often share a template, an operator or a product.
func faviconHash(data []byte) int32 {
	b := base64.StdEncoding.EncodeToString(data)
	var sb strings.Builder
	for len(b) > 76 {
		sb.WriteString(b[:76] + "\n")
		b = b[76:]
	}
	sb.WriteString(b + "\n")
	return murmur3([]byte(sb.String()))
}

// faviconFinding fetches the page's icon (the address the page names, else /favicon.ico) and reports its hashes. The icon address
// is checked like any picture address: only public hosts are fetched. The pivot is a link to open by hand; nothing is sent to a scanner.
func faviconFinding(ctx context.Context, c *httpx.Client, pageURL, body string, emit func(models.Finding)) {
	base, err := url.Parse(pageURL)
	if err != nil {
		return
	}
	target := base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()
	if m := iconLink.FindString(body); m != "" {
		if h := hrefAttr.FindStringSubmatch(m); h != nil {
			if u, err := base.Parse(strings.TrimSpace(h[1])); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
				target = u.String()
			}
		}
	}
	if media.CheckURL(ctx, target) != nil {
		return
	}
	resp, err := c.Do(ctx, httpx.Request{URL: target, PublicOnly: true, Timeout: 10 * time.Second, MaxBody: 256 << 10})
	if err != nil || resp.StatusCode != 200 || len(resp.Body) < 16 || len(resp.Body) >= 256<<10 {
		return
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.HasPrefix(ct, "text/html") {
		return // a soft 404 page, not an icon
	}
	sum := sha256.Sum256(resp.Body)
	h := faviconHash(resp.Body)
	emit(fnd("Favicon hash", "tracking", target, 0.8, map[string]string{
		"icon address": target, "mmh3 (as scanner indexes store it)": strconv.Itoa(int(h)), "sha256": hex.EncodeToString(sum[:]), "size": strconv.Itoa(len(resp.Body)) + " bytes",
		"pivot": "search `http.favicon.hash:" + strconv.Itoa(int(h)) + "` in an internet-scan index to find sites that serve the same icon (a shared template, product or operator; a default CMS icon matches thousands of unrelated sites)",
	}))
}
