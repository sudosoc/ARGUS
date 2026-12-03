// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
)

// Calendars are the public OpenTimestamps calendar servers. Tests replace them.
var Calendars = []string{"https://alice.btc.calendar.opentimestamps.org", "https://bob.btc.calendar.opentimestamps.org"}

// ArchiveBase is where "Save Page Now" lives. Tests replace it.
var ArchiveBase = "https://web.archive.org/save/"

// otsMagic starts every .ots proof file; the version byte 1 and the "SHA-256 of the file" operation follow.
var otsMagic = []byte("\x00OpenTimestamps\x00\x00Proof\x00\xbf\x89\xe2\xe8\x84\xe8\x92\x94\x01\x08")

// timestamp sends only the 32-byte SHA-256 of the captured WARC to a calendar and keeps the answer as <base>.ots, a file the
// standard OpenTimestamps client can upgrade and verify. The digest is of the WARC file, so the proof ties to the saved copy.
func timestamp(ctx context.Context, c *httpx.Client, dir, base, _ string) (File, error) {
	warcBytes, err := os.ReadFile(filepath.Join(dir, base+".warc"))
	if err != nil {
		return File{}, errors.New("there is no WARC file to stamp")
	}
	digest := sha256.Sum256(warcBytes)
	var lastErr error
	for _, cal := range Calendars {
		resp, err := c.Do(ctx, httpx.Request{Method: http.MethodPost, URL: strings.TrimRight(cal, "/") + "/digest", Body: string(digest[:]), Timeout: 20 * time.Second, MaxBody: 1 << 20,
			Headers: map[string]string{"Accept": "application/vnd.opentimestamps.v1", "Content-Type": "application/x-www-form-urlencoded"}})
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK || len(resp.Body) < 8 {
			lastErr = fmt.Errorf("%s answered HTTP %d", cal, resp.StatusCode)
			continue
		}
		proof := append(append(append([]byte{}, otsMagic...), digest[:]...), resp.Body...)
		p := filepath.Join(dir, base+".warc.ots")
		if err := os.WriteFile(p, proof, 0o600); err != nil {
			return File{}, err
		}
		f, err := hashFile(p)
		f.Name += " (stamps the SHA-256 of the .warc: " + hex.EncodeToString(digest[:]) + ")"
		return f, err
	}
	if lastErr == nil {
		lastErr = errors.New("no calendar configured")
	}
	return File{}, lastErr
}

// saveToArchive asks the Internet Archive to take its own copy and returns where it says it kept it.
func saveToArchive(ctx context.Context, c *httpx.Client, rawURL string) (string, error) {
	resp, err := c.Do(ctx, httpx.Request{URL: ArchiveBase + rawURL, Timeout: 90 * time.Second, MaxBody: 1 << 20})
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("the Internet Archive answered HTTP %d", resp.StatusCode)
	}
	if l := resp.Header.Get("Content-Location"); strings.HasPrefix(l, "/web/") {
		return "https://web.archive.org" + l, nil
	}
	if strings.Contains(resp.FinalURL, "/web/") {
		return resp.FinalURL, nil
	}
	return "", errors.New("the Internet Archive did not say where it kept the page")
}
