// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package warc

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// readRecords parses a WARC stream the way a reader would: header lines, Content-Length bytes, CRLFCRLF.
func readRecords(t *testing.T, b []byte) (recs []map[string]string, blocks [][]byte) {
	t.Helper()
	br := bufio.NewReader(bytes.NewReader(b))
	for {
		line, err := br.ReadString('\n')
		if err == io.EOF && line == "" {
			return
		}
		if line != "WARC/1.1\r\n" {
			t.Fatalf("record does not start with the version line: %q", line)
		}
		h := map[string]string{}
		for {
			l, err := br.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if l == "\r\n" {
				break
			}
			k, v, ok := strings.Cut(strings.TrimSuffix(l, "\r\n"), ": ")
			if !ok {
				t.Fatalf("bad header line %q", l)
			}
			h[k] = v
		}
		n, err := strconv.Atoi(h["Content-Length"])
		if err != nil {
			t.Fatal(err)
		}
		blk := make([]byte, n)
		if _, err := io.ReadFull(br, blk); err != nil {
			t.Fatalf("block shorter than Content-Length: %v", err)
		}
		end := make([]byte, 4)
		if _, err := io.ReadFull(br, end); err != nil || string(end) != "\r\n\r\n" {
			t.Fatalf("record not terminated by CRLFCRLF: %q %v", end, err)
		}
		recs, blocks = append(recs, h), append(blocks, blk)
	}
}

func TestResponseRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := New(&buf)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	if err := w.Info(at, "ARGUS test", "line1\r\nInjected: yes"); err != nil {
		t.Fatal(err)
	}
	body := []byte("<html>héllo\r\n\r\nwith blank line</html>")
	h := http.Header{}
	h.Set("Content-Type", "text/html")
	h.Set("Set-Cookie", "secret=1")
	if err := w.Response("https://example.org/p", at, 200, h, body); err != nil {
		t.Fatal(err)
	}
	recs, blocks := readRecords(t, buf.Bytes())
	if len(recs) != 2 || recs[0]["WARC-Type"] != "warcinfo" || recs[1]["WARC-Type"] != "response" {
		t.Fatalf("records: %+v", recs)
	}
	if recs[0]["WARC-Date"] != "2026-01-02T02:04:05Z" {
		t.Fatalf("date must be UTC: %q", recs[0]["WARC-Date"])
	}
	if strings.Contains(string(blocks[0]), "\r\nInjected: yes") {
		t.Fatalf("CRLF in the note became a new field: %q", blocks[0])
	}
	head, payload, _ := strings.Cut(string(blocks[1]), "\r\n\r\n")
	if payload != string(body) {
		t.Fatalf("payload changed: %q", payload)
	}
	if strings.Contains(head, "secret=1") {
		t.Fatalf("header block leaks a cookie: %q", head)
	}
	if !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") {
		t.Fatalf("status line: %q", head)
	}
	if recs[1]["WARC-Payload-Digest"] != Digest(body) || recs[1]["WARC-Target-URI"] != "https://example.org/p" {
		t.Fatalf("%+v", recs[1])
	}
	if recs[0]["WARC-Record-ID"] == recs[1]["WARC-Record-ID"] || !strings.HasPrefix(recs[1]["WARC-Record-ID"], "<urn:uuid:") {
		t.Fatalf("record ids: %q %q", recs[0]["WARC-Record-ID"], recs[1]["WARC-Record-ID"])
	}
}
