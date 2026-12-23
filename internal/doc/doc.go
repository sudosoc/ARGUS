// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package doc downloads a document (PDF or HTML page) safely and returns its
// text. Used to read CVs / resumes found on the web.
package doc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

const (
	maxBytes = 3 << 20
	maxPages = 50
	maxText  = 200 << 10
)

// FetchText downloads rawURL (public hosts only) and returns its text. PDFs
// are text-extracted (first pages only); HTML is reduced to visible text.
func FetchText(ctx context.Context, c *httpx.Client, rawURL string) (string, error) {
	// Redirects are followed by hand: every hop is checked, so a public page cannot send the reader to a private address.
	var resp *httpx.Response
	cur := rawURL
	for hop := 0; ; hop++ {
		if err := media.CheckURL(ctx, cur); err != nil {
			return "", err
		}
		r, err := c.Do(ctx, httpx.Request{URL: cur, PublicOnly: true, Timeout: 30 * time.Second, MaxBody: maxBytes + 1, NoRedirect: true,
			Headers: map[string]string{"Accept": "application/pdf,text/html;q=0.9,*/*;q=0.5"}})
		if err != nil {
			return "", err
		}
		if r.StatusCode >= 300 && r.StatusCode < 400 {
			loc := r.Header.Get("Location")
			if loc == "" || hop >= 4 {
				return "", errors.New("redirect without a destination, or too many redirects")
			}
			base, err := url.Parse(cur)
			if err != nil {
				return "", err
			}
			next, err := base.Parse(loc)
			if err != nil {
				return "", err
			}
			cur = next.String()
			continue
		}
		resp = r
		break
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if len(resp.Body) > maxBytes {
		return "", errors.New("document too large")
	}
	if bytes.HasPrefix(resp.Body, []byte("%PDF")) {
		return pdfText(resp.Body)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.Contains(ct, "html") || strings.Contains(ct, "text/") {
		return clip(extract.Text(string(resp.Body))), nil
	}
	return "", errors.New("unsupported document type")
}

func clip(s string) string {
	if len(s) > maxText {
		return s[:maxText]
	}
	return s
}

// PDFText extracts the text of an in-memory PDF (the first pages, capped).
func PDFText(data []byte) (string, error) { return pdfText(data) }
