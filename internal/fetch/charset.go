// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
)

var metaCharset = regexp.MustCompile(`(?i)<meta[^>]+charset\s*=\s*["']?\s*([A-Za-z0-9_\-]+)`)

// toUTF8 converts a page served in another character set (windows-1251, Shift_JIS, …) to UTF-8, using the charset from
// the Content-Type header or the first <meta>. Pages that are already valid UTF-8 are returned unchanged, and anything
// that cannot be converted is left as served.
func toUTF8(b []byte, contentType string) []byte {
	if len(b) == 0 || utf8.Valid(b) {
		return b
	}
	name := ""
	if i := strings.Index(strings.ToLower(contentType), "charset="); i >= 0 {
		name = strings.Trim(strings.TrimSpace(contentType[i+8:]), `"' ;`)
	}
	if name == "" {
		head := b
		if len(head) > 4096 {
			head = head[:4096]
		}
		if m := metaCharset.FindSubmatch(head); m != nil {
			name = string(m[1])
		}
	}
	if name == "" {
		return b
	}
	enc, err := htmlindex.Get(name)
	if err != nil {
		return b
	}
	out, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		return b
	}
	return out
}
