// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
)

var tagStrip = regexp.MustCompile(`(?s)<[^>]*>`)

// stripTags turns an HTML fragment (bios are often HTML) into plain text.
func stripTags(s string) string {
	s = tagStrip.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

func emailsIn(s string) []string { return extract.Emails(s) }

// timeFromUnix writes a Unix time as a UTC date.
func timeFromUnix(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02") }
