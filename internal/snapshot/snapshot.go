// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package snapshot keeps a dated copy of one public page as evidence: a WARC file with the response as read, an optional screenshot,
// and a manifest with the SHA-256 of each file. It runs only when the operator names a URL; nothing here is part of a scan.
package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/warc"
)

// File is one saved file and its hash.
type File struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

// Manifest describes a snapshot.
type Manifest struct {
	Schema     string    `json:"schema"` // argus.snapshot/1
	URL        string    `json:"url"`
	Final      string    `json:"final,omitempty"`
	FetchedAt  time.Time `json:"fetched_at"`
	Status     int       `json:"status"`
	Access     string    `json:"access"`
	BodySHA256 string    `json:"body_sha256"`
	Files      []File    `json:"files"`
	Archive    string    `json:"archive_url,omitempty"` // where the Internet Archive kept it, when asked
	Notes      []string  `json:"notes,omitempty"`
}

// Extra holds the steps that send something to a third party. Both are off unless the operator asks.
type Extra struct {
	Timestamp bool // send the SHA-256 of the page (only the hash) to public OpenTimestamps calendars
	Archive   bool // ask the Internet Archive to save the page (sends the address)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func hashFile(path string) (File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	h := sha256.Sum256(b)
	return File{Name: filepath.Base(path), SHA256: hex.EncodeToString(h[:]), Bytes: len(b)}, nil
}

// Take reads rawURL as a visitor (public hosts only, through the shared fetcher) and writes the snapshot into dir.
// withScreenshot also asks the local browser for a PNG; if no browser is installed that is noted, not fatal.
func Take(ctx context.Context, c *httpx.Client, rawURL, dir string, withScreenshot bool, version string, extra ...Extra) (*Manifest, error) {
	var ex Extra
	if len(extra) > 0 {
		ex = extra[0]
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("give a full http(s) address")
	}
	page := fetch.For(c).Get(ctx, rawURL, fetch.Options{NoCache: true, Module: "snapshot", MaxBody: 20 << 20})
	if page.Access == fetch.Unsafe {
		return nil, errors.New("that address is not a public host and will not be read")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	at := page.Evidence.FetchedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	base := unsafeName.ReplaceAllString(u.Hostname()+u.EscapedPath(), "_")
	if len(base) > 60 {
		base = base[:60]
	}
	base = fmt.Sprintf("%s-%s", strings.Trim(base, "_"), at.UTC().Format("20060102T150405Z"))
	m := &Manifest{Schema: "argus.snapshot/1", URL: rawURL, Final: page.Final, FetchedAt: at, Status: page.Status, Access: page.Access, BodySHA256: page.Evidence.SHA256}
	if len(page.Body) > 0 {
		wp := filepath.Join(dir, base+".warc")
		fh, err := os.OpenFile(wp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		w := warc.New(fh)
		err = w.Info(at, "SUDOSOC ARGUS "+version, "single public page captured by the operator")
		if err == nil {
			err = w.Response(rawURL, at, page.Status, page.Header, page.Body)
		}
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		if f, err := hashFile(wp); err == nil {
			m.Files = append(m.Files, f)
		}
	} else {
		m.Notes = append(m.Notes, "the page gave no body ("+page.Access+"): no WARC was written")
	}
	if withScreenshot {
		bin, err := browser.Find()
		if err == nil && page.Access == fetch.OK && strings.HasPrefix(rawURL, "https://") {
			png := filepath.Join(dir, base+".png")
			if err = browser.Screenshot(ctx, bin, rawURL, png); err == nil {
				if f, herr := hashFile(png); herr == nil {
					m.Files = append(m.Files, f)
				}
			}
		}
		if err != nil {
			m.Notes = append(m.Notes, "no screenshot: "+err.Error())
		} else if page.Access != fetch.OK || !strings.HasPrefix(rawURL, "https://") {
			m.Notes = append(m.Notes, "no screenshot: only an https page that was read successfully is captured")
		}
	}
	if ex.Timestamp && m.BodySHA256 != "" {
		if f, err := timestamp(ctx, c, dir, base, m.BodySHA256); err != nil {
			m.Notes = append(m.Notes, "no timestamp: "+err.Error())
		} else {
			m.Files = append(m.Files, f)
			m.Notes = append(m.Notes, "timestamp is pending: it names Bitcoin only after a few hours; upgrade it with the OpenTimestamps client (`ots upgrade`)")
		}
	}
	if ex.Archive && page.Access == fetch.OK {
		if loc, err := saveToArchive(ctx, c, rawURL); err != nil {
			m.Notes = append(m.Notes, "not saved to the Internet Archive: "+err.Error())
		} else {
			m.Archive = loc
		}
	}
	js, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, base+".manifest.json"), js, 0o600); err != nil {
		return nil, err
	}
	return m, nil
}
