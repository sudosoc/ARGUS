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
	"mime"
	"net/http"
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
	// WARCPayloadDigest is set only when the stored payload is not the served bytes (the page was converted to UTF-8).
	WARCPayloadDigest string   `json:"warc_payload_digest,omitempty"`
	Files             []File   `json:"files"`
	Archive           string   `json:"archive_url,omitempty"` // where the Internet Archive kept it, when asked
	Notes             []string `json:"notes,omitempty"`
}

// Extra holds the steps that send something to a third party. Both are off unless the operator asks.
type Extra struct {
	Timestamp bool // send the SHA-256 of the page (only the hash) to public OpenTimestamps calendars
	Archive   bool // ask the Internet Archive to save the page (sends the address)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// freeBase returns base, or base.N, so that none of the files of a snapshot with that name exists yet.
func freeBase(dir, base string) string {
	taken := func(b string) bool {
		for _, ext := range []string{".warc", ".png", ".manifest.json", ".warc.ots"} {
			if _, err := os.Lstat(filepath.Join(dir, b+ext)); err == nil {
				return true
			}
		}
		return false
	}
	if !taken(base) {
		return base
	}
	for i := 1; i < 1000; i++ {
		if b := fmt.Sprintf("%s.%d", base, i); !taken(b) {
			return b
		}
	}
	return base
}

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
	base = freeBase(dir, base) // a second snapshot of the same address within the same second gets ".1", ".2" … and never overwrites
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
			hdr, target := page.Header, rawURL
			if page.Final != "" && page.Final != rawURL {
				target = page.Final // the 200 that was read came from the final address, not from the one that redirected
				m.Notes = append(m.Notes, "the WARC record is filed under the final address "+page.Final+" (the address typed redirected there)")
			}
			if sum := sha256.Sum256(page.Body); page.Evidence.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(sum[:]), page.Evidence.SHA256) {
				stored := warc.Digest(page.Body)
				// fetch converted the page to UTF-8, so the stored bytes are not the served bytes: say so, and do not leave a header
				// that names the old character set (a replay tool would show garbled text)
				hdr = utf8Header(page.Header)
				m.WARCPayloadDigest = stored
				m.Notes = append(m.Notes, "the page was converted to UTF-8 before it was stored: the WARC payload digest ("+stored+") differs from body_sha256, which covers the bytes as served")
			}
			err = w.Response(target, at, page.Status, hdr, page.Body)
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

// utf8Header is h with the character set of Content-Type replaced by utf-8 (the body held in a snapshot has been converted).
func utf8Header(h http.Header) http.Header {
	out := h.Clone()
	if out == nil {
		out = http.Header{}
	}
	ct := out.Get("Content-Type")
	if ct == "" {
		out.Set("Content-Type", "text/html; charset=utf-8")
		return out
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return out
	}
	params["charset"] = "utf-8"
	out.Set("Content-Type", mime.FormatMediaType(mt, params))
	return out
}
