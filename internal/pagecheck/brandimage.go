// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pagecheck

import (
	_ "embed"
	"math/bits"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// avatarURL matches addresses that are meant to serve a profile picture (also through a resolver such as unavatar.io).
var avatarURL = regexp.MustCompile(`(?i)(unavatar\.io/|avatar|profile[-_]?(image|pic)|pfp|userpic|headshot)`)

//go:embed brandhashes.txt
var embeddedBrandHashes string

var (
	brandMu     sync.Mutex
	brandHashes []uint64
	brandLoaded bool
)

// AddBrandHashes registers perceptual hashes (16 hex digits) of site artwork that is known to stand in for a missing avatar.
func AddBrandHashes(hexes ...string) {
	brandMu.Lock()
	defer brandMu.Unlock()
	for _, h := range hexes {
		if v, err := strconv.ParseUint(strings.TrimSpace(h), 16, 64); err == nil && len(strings.TrimSpace(h)) == 16 {
			brandHashes = append(brandHashes, v)
		}
	}
}

func loadBrandHashes() {
	if brandLoaded {
		return
	}
	brandLoaded = true
	var toks []string
	for _, ln := range strings.Split(embeddedBrandHashes, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" && !strings.HasPrefix(ln, "#") {
			toks = append(toks, ln)
		}
	}
	toks = append(toks, strings.Split(os.Getenv("ARGUS_BRAND_HASHES"), ",")...)
	for _, h := range toks {
		h = strings.TrimSpace(h)
		if v, err := strconv.ParseUint(h, 16, 64); err == nil && len(h) == 16 {
			brandHashes = append(brandHashes, v)
		}
	}
}

// BrandImage judges a downloaded picture by its properties, whatever address it was served from (a resolver's address
// says nothing about what it returned). It returns the reason the picture is a site's artwork or a shared default, or "".
//   - its perceptual hash is within 4 bits of a known brand/default picture;
//   - it was meant as a profile picture (the address says so, or it came from an avatar collector) but is clearly not a portrait shape (a 262x200 banner is no avatar);
//   - the same picture was served for `sameAcross` or more different accounts (a default shown to everyone).
func BrandImage(url string, avatar bool, width, height int, dhash string, sameAcross int) string {
	if len(dhash) == 16 {
		if v, err := strconv.ParseUint(dhash, 16, 64); err == nil {
			brandMu.Lock()
			loadBrandHashes()
			for _, k := range brandHashes {
				if bits.OnesCount64(k^v) <= 4 {
					brandMu.Unlock()
					return "matches a known site default or brand picture"
				}
			}
			brandMu.Unlock()
		}
	}
	if width > 0 && height > 0 && (avatar || avatarURL.MatchString(url)) {
		r := float64(width) / float64(height)
		if r > 1.25 || r < 0.8 {
			return "not a portrait shape (" + strconv.Itoa(width) + "x" + strconv.Itoa(height) + "): site artwork, not a profile picture"
		}
	}
	if sameAcross >= 3 {
		return "the same picture was served for " + strconv.Itoa(sameAcross) + " different accounts: a shared default"
	}
	return ""
}
