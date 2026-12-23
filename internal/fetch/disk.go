// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// DiskDir, when set (ARGUS_CACHE_DIR or the -cache-dir flag), keeps successful and "not found" reads on disk so a repeated run is
// faster and lighter on the sites. It is OFF by default because the files contain the pages that were read (personal data): they are
// written 0600 in a 0700 folder, expire after DiskTTL, and the folder is held under diskMaxBytes. A page the site marked
// "Cache-Control: no-store" is never written.
//
// File format (version 2): one line of JSON (the header: when, the key, status, evidence, validators, body length) and then the
// body bytes exactly as read, gzip-compressed when that is smaller. The body is not base64. Version-1 files (*.json) are deleted
// the first time the folder is opened.
var DiskDir = os.Getenv("ARGUS_CACHE_DIR")

// DiskTTL is how long a page is reused from disk without asking the site (ARGUS_DISK_CACHE_TTL, seconds; default one hour).
var DiskTTL = durationEnv("ARGUS_DISK_CACHE_TTL", time.Second, time.Hour)

// DiskGrace is how long after DiskTTL a page that has an ETag or Last-Modified is kept so that it can be revalidated with a
// conditional request (a 304 answer costs no body). ARGUS_DISK_CACHE_GRACE, seconds; default 24 hours.
var DiskGrace = durationEnv("ARGUS_DISK_CACHE_GRACE", time.Second, 24*time.Hour)

const (
	diskMaxBytes  = 200 << 20
	diskMaxPage   = 4 << 20
	diskExt       = ".pg"
	diskSweepEach = 200 // stores between two sweeps of the in-memory index
)

// DiskStats counts how pages were obtained since the process started (for the summary line and tests).
type DiskStats struct {
	FromCache   int64 // served from memory or disk without asking the site
	Revalidated int64 // the site confirmed (304) that the stored copy is current
	Fetched     int64 // read from the site in full
}

var cacheCount struct{ cache, reval, fetched atomic.Int64 }

// Stats reports what the page reader has done in this process.
func Stats() DiskStats {
	return DiskStats{cacheCount.cache.Load(), cacheCount.reval.Load(), cacheCount.fetched.Load()}
}

// ResetStats zeroes the counters (tests).
func ResetStats() { cacheCount.cache.Store(0); cacheCount.reval.Store(0); cacheCount.fetched.Store(0) }

type diskHeader struct {
	V            int             `json:"v"`
	At           time.Time       `json:"at"`
	Key          string          `json:"key"`
	Status       int             `json:"status"`
	Final        string          `json:"final"`
	Access       string          `json:"access"`
	Evidence     models.Evidence `json:"evidence"`
	Header       http.Header     `json:"header,omitempty"`
	ETag         string          `json:"etag,omitempty"`
	LastModified string          `json:"last_modified,omitempty"`
	Gzip         bool            `json:"gz,omitempty"`
	StoredLen    int             `json:"stored_len"` // length of the bytes after the header line (torn-file check)
}

func diskPath(key string) string {
	h := sha256.Sum256([]byte(key))
	return filepath.Join(DiskDir, hex.EncodeToString(h[:16])+diskExt)
}

// ------------------------------------------------------------------ index

type idxEnt struct {
	size int64
	mod  time.Time
}

// diskIdx remembers every file in the cache folder (name, size, time) so that keeping the folder under its size limit does not
// list the whole folder after every write. It is rebuilt from the folder when the folder changes, and swept every
// diskSweepEach stores.
type diskIdx struct {
	mu     sync.Mutex
	dir    string
	files  map[string]idxEnt
	total  int64
	stores int
}

var dix diskIdx

// open makes sure the index describes DiskDir. Called with mu held.
func (x *diskIdx) open() {
	if x.files != nil && x.dir == DiskDir {
		return
	}
	x.dir, x.files, x.total, x.stores = DiskDir, map[string]idxEnt{}, 0, 0
	ents, err := os.ReadDir(DiskDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(DiskDir, e.Name())
		switch filepath.Ext(e.Name()) {
		case ".tmp": // left by a crash mid-write
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
				os.Remove(p)
			}
		case ".json": // version 1 of the cache: a different format, not read any more
			os.Remove(p)
		case diskExt:
			if fi, err := e.Info(); err == nil {
				x.files[p] = idxEnt{fi.Size(), fi.ModTime()}
				x.total += fi.Size()
			}
		}
	}
	x.evict()
}

func (x *diskIdx) forget(p string) {
	if e, ok := x.files[p]; ok {
		x.total -= e.size
		delete(x.files, p)
	}
}

func (x *diskIdx) add(p string, size int64) {
	x.open()
	x.forget(p)
	x.files[p] = idxEnt{size, time.Now()}
	x.total += size
	x.stores++
	if x.stores >= diskSweepEach {
		x.stores = 0
		x.sweep()
	}
	if x.total > diskMaxBytes {
		x.evict()
	}
}

// sweep drops expired files and old temporary files.
func (x *diskIdx) sweep() {
	life := DiskTTL + DiskGrace
	for p, e := range x.files {
		if time.Since(e.mod) > life {
			os.Remove(p)
			x.forget(p)
		}
	}
	if ents, err := os.ReadDir(DiskDir); err == nil {
		for _, e := range ents {
			if filepath.Ext(e.Name()) == ".tmp" {
				if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
					os.Remove(filepath.Join(DiskDir, e.Name()))
				}
			}
		}
	}
}

// evict removes the oldest files until the folder is at 90 % of its limit, so the sort is paid once for many stores.
func (x *diskIdx) evict() {
	if x.total <= diskMaxBytes {
		return
	}
	type f struct {
		p string
		e idxEnt
	}
	all := make([]f, 0, len(x.files))
	for p, e := range x.files {
		all = append(all, f{p, e})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].e.mod.Before(all[j].e.mod) })
	for _, a := range all {
		if x.total <= diskMaxBytes*9/10 {
			break
		}
		os.Remove(a.p)
		x.forget(a.p)
	}
}

// ------------------------------------------------------------------ read

// readDisk parses one cache file. It returns the header and the decoded body.
func readDisk(path string) (diskHeader, []byte, error) {
	var h diskHeader
	f, err := os.Open(path)
	if err != nil {
		return h, nil, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64<<10)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return h, nil, err
	}
	if err := json.Unmarshal(line, &h); err != nil || h.V != 2 {
		return h, nil, errors.New("not a cache file")
	}
	rest, err := io.ReadAll(io.LimitReader(br, diskMaxPage+(1<<20)))
	if err != nil || len(rest) != h.StoredLen {
		return h, nil, errors.New("cache file is incomplete")
	}
	if h.Gzip {
		zr, err := gzip.NewReader(bytes.NewReader(rest))
		if err != nil {
			return h, nil, err
		}
		rest, err = io.ReadAll(io.LimitReader(zr, diskMaxPage+1))
		if err != nil {
			return h, nil, err
		}
	}
	return h, rest, nil
}

func (h diskHeader) page(body []byte) Page {
	return Page{Body: body, Status: h.Status, Final: h.Final, Access: h.Access, Evidence: h.Evidence, Header: h.Header}
}

func dropFile(path string) {
	os.Remove(path)
	dix.mu.Lock()
	dix.forget(path)
	dix.mu.Unlock()
}

// diskLookup returns the stored page when it is younger than DiskTTL.
func diskLookup(key string) (Page, bool) {
	if DiskDir == "" || DiskTTL <= 0 {
		return Page{}, false
	}
	path := diskPath(key)
	h, body, err := readDisk(path)
	if err != nil {
		if !os.IsNotExist(err) {
			dropFile(path)
		}
		return Page{}, false
	}
	if h.Key != key {
		return Page{}, false
	}
	if time.Since(h.At) > DiskTTL {
		if h.ETag == "" && h.LastModified == "" || time.Since(h.At) > DiskTTL+DiskGrace {
			dropFile(path)
		}
		return Page{}, false
	}
	p := h.page(body)
	p.Cached = true
	p.Evidence.Cached = true
	return p, true
}

// staleCopy is a stored page that has outlived DiskTTL but carries validators, so the site can be asked whether it changed.
type staleCopy struct {
	h    diskHeader
	body []byte
	path string
}

// diskStale returns the stored copy of key when it is past DiskTTL, inside the grace window and has an ETag or Last-Modified.
func diskStale(key string) (*staleCopy, bool) {
	if DiskDir == "" || DiskTTL <= 0 || DiskGrace <= 0 {
		return nil, false
	}
	path := diskPath(key)
	h, body, err := readDisk(path)
	if err != nil || h.Key != key || (h.ETag == "" && h.LastModified == "") {
		return nil, false
	}
	if age := time.Since(h.At); age <= DiskTTL || age > DiskTTL+DiskGrace {
		return nil, false
	}
	return &staleCopy{h, body, path}, true
}

// conditionalHeaders are the validators to send so the site can answer 304.
func (s *staleCopy) conditionalHeaders() map[string]string {
	m := map[string]string{}
	if s.h.ETag != "" {
		m["If-None-Match"] = s.h.ETag
	} else if s.h.LastModified != "" {
		m["If-Modified-Since"] = s.h.LastModified
	}
	return m
}

// confirmed is the stored page after the site said 304: the same bytes, with the evidence saying so, and the file's clock renewed.
func (s *staleCopy) confirmed(now time.Time) Page {
	h := s.h
	h.At = now.UTC()
	h.Evidence.Cached = true
	h.Evidence.Note = strings.TrimSpace(h.Evidence.Note + " Confirmed unchanged by the site (HTTP 304) on " + now.UTC().Format(time.RFC3339) + "; the copy was read " + s.h.Evidence.FetchedAt.Format(time.RFC3339) + ".")
	writeDisk(h, s.body)
	p := h.page(s.body)
	p.Cached = true
	return p
}

// ------------------------------------------------------------------ write

func noStore(h http.Header) bool {
	for _, v := range h.Values("Cache-Control") {
		for _, d := range strings.Split(strings.ToLower(v), ",") {
			if strings.TrimSpace(d) == "no-store" {
				return true
			}
		}
	}
	return false
}

func diskStore(key string, p Page) {
	if DiskDir == "" || DiskTTL <= 0 || len(p.Body) > diskMaxPage || (p.Access != OK && p.Access != NotFound) || noStore(p.Header) {
		return
	}
	hdr := p.Header.Clone()
	hdr.Del("Set-Cookie") // a session cookie the site set for this reader has no place on disk
	h := diskHeader{V: 2, At: time.Now().UTC(), Key: key, Status: p.Status, Final: p.Final, Access: p.Access, Evidence: p.Evidence, Header: hdr}
	if hdr != nil {
		h.ETag, h.LastModified = hdr.Get("ETag"), hdr.Get("Last-Modified")
	}
	writeDisk(h, p.Body)
}

// writeDisk writes header + body atomically (a unique 0600 temp file renamed into place: two processes never share one).
func writeDisk(h diskHeader, body []byte) {
	if err := os.MkdirAll(DiskDir, 0o700); err != nil {
		return
	}
	stored := body
	h.Gzip = false
	if len(body) > 1024 {
		var zb bytes.Buffer
		zw := gzip.NewWriter(&zb)
		if _, err := zw.Write(body); err == nil && zw.Close() == nil && zb.Len() < len(body) {
			stored, h.Gzip = zb.Bytes(), true
		}
	}
	h.StoredLen = len(stored)
	hb, err := json.Marshal(h)
	if err != nil {
		return
	}
	f, err := os.CreateTemp(DiskDir, "*.tmp")
	if err != nil {
		return
	}
	tmp := f.Name()
	_, werr := f.Write(append(hb, '\n'))
	if werr == nil {
		_, werr = f.Write(stored)
	}
	if cerr := f.Close(); werr != nil || cerr != nil {
		os.Remove(tmp)
		return
	}
	path := diskPath(h.Key)
	if os.Rename(tmp, path) != nil {
		os.Remove(tmp)
		return
	}
	dix.mu.Lock()
	dix.add(path, int64(len(hb)+1+len(stored)))
	dix.mu.Unlock()
}
