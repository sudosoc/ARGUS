// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package warc writes WARC 1.1 files (ISO 28500), the standard archive format for captured web pages, with the standard library only.
package warc

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Writer appends records to w.
type Writer struct{ w io.Writer }

// New returns a Writer.
func New(w io.Writer) *Writer { return &Writer{w: w} }

func id() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	h := hex.EncodeToString(b)
	return "<urn:uuid:" + h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:] + ">"
}

// Digest is the WARC payload digest label for body (sha-256, base32 as the specification's examples use).
func Digest(body []byte) string {
	s := sha256.Sum256(body)
	return "sha256:" + base32.StdEncoding.EncodeToString(s[:])
}

func (x *Writer) record(typ string, fields map[string]string, block []byte) error {
	var b bytes.Buffer
	b.WriteString("WARC/1.1\r\n")
	fmt.Fprintf(&b, "WARC-Type: %s\r\nWARC-Record-ID: %s\r\n", typ, id())
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\r\n", k, strings.NewReplacer("\r", " ", "\n", " ").Replace(fields[k]))
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n", len(block))
	b.Write(block)
	b.WriteString("\r\n\r\n")
	_, err := x.w.Write(b.Bytes())
	return err
}

// Info writes the leading warcinfo record that says what made the file.
func (x *Writer) Info(at time.Time, software, note string) error {
	body := "software: " + software + "\r\nformat: WARC File Format 1.1\r\n"
	if note != "" {
		body += "description: " + strings.NewReplacer("\r", " ", "\n", " ").Replace(note) + "\r\n"
	}
	return x.record("warcinfo", map[string]string{"WARC-Date": at.UTC().Format(time.RFC3339), "Content-Type": "application/warc-fields"}, []byte(body))
}

// Response writes one captured HTTP response. The headers are those the server sent (the body is stored as read, after any
// decompression the HTTP client did, so Content-Encoding and Content-Length are left out).
func (x *Writer) Response(url string, at time.Time, status int, h http.Header, body []byte) error {
	var blk bytes.Buffer
	fmt.Fprintf(&blk, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
	names := make([]string, 0, len(h))
	for k := range h {
		switch strings.ToLower(k) {
		case "content-encoding", "content-length", "transfer-encoding", "set-cookie":
			continue
		}
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		for _, v := range h[k] {
			fmt.Fprintf(&blk, "%s: %s\r\n", k, strings.NewReplacer("\r", " ", "\n", " ").Replace(v))
		}
	}
	fmt.Fprintf(&blk, "Content-Length: %d\r\n\r\n", len(body))
	blk.Write(body)
	return x.record("response", map[string]string{
		"WARC-Target-URI": url, "WARC-Date": at.UTC().Format(time.RFC3339), "Content-Type": "application/http; msgtype=response",
		"WARC-Payload-Digest": Digest(body),
	}, blk.Bytes())
}
