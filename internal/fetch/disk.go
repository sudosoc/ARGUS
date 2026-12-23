// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// DiskDir, when set (ARGUS_CACHE_DIR or the -cache-dir flag), keeps successful and "not found" reads on disk so a repeated run is
// faster and lighter on the sites. It is OFF by default because the files contain the pages that were read (personal data): they are
// written 0600 in a 0700 folder, expire after DiskTTL, and the folder is held under diskMaxBytes.
var DiskDir = os.Getenv("ARGUS_CACHE_DIR")

// DiskTTL is how long a page is reused from disk (ARGUS_DISK_CACHE_TTL, seconds; default one hour).
var DiskTTL = durationEnv("ARGUS_DISK_CACHE_TTL", time.Second, time.Hour)

const (
	diskMaxBytes = 200 << 20
	diskMaxPage  = 4 << 20
)

type diskEntry struct {
	At       time.Time       `json:"at"`
	Key      string          `json:"key"`
	Body     []byte          `json:"body"`
	Status   int             `json:"status"`
	Final    string          `json:"final"`
	Access   string          `json:"access"`
	Evidence models.Evidence `json:"evidence"`
	Header   http.Header     `json:"header"`
}

func diskPath(key string) string {
	h := sha256.Sum256([]byte(key))
	return filepath.Join(DiskDir, hex.EncodeToString(h[:16])+".json")
}

func diskLookup(key string) (Page, bool) {
	if DiskDir == "" || DiskTTL <= 0 {
		return Page{}, false
	}
	b, err := os.ReadFile(diskPath(key))
	if err != nil {
		return Page{}, false
	}
	var e diskEntry
	if json.Unmarshal(b, &e) != nil || e.Key != key || time.Since(e.At) > DiskTTL {
		os.Remove(diskPath(key))
		return Page{}, false
	}
	p := Page{Body: e.Body, Status: e.Status, Final: e.Final, Access: e.Access, Evidence: e.Evidence, Header: e.Header, Cached: true}
	p.Evidence.Cached = true
	return p, true
}

func diskStore(key string, p Page) {
	if DiskDir == "" || DiskTTL <= 0 || len(p.Body) > diskMaxPage || (p.Access != OK && p.Access != NotFound) {
		return
	}
	if err := os.MkdirAll(DiskDir, 0o700); err != nil {
		return
	}
	hdr := p.Header.Clone()
	hdr.Del("Set-Cookie") // a session cookie the site set for this reader has no place on disk
	b, err := json.Marshal(diskEntry{At: time.Now().UTC(), Key: key, Body: p.Body, Status: p.Status, Final: p.Final, Access: p.Access, Evidence: p.Evidence, Header: hdr})
	if err != nil {
		return
	}
	// a unique 0600 temp file: two processes writing the same page never share one
	if f, err := os.CreateTemp(DiskDir, "*.tmp"); err == nil {
		tmp := f.Name()
		_, werr := f.Write(b)
		if cerr := f.Close(); werr == nil && cerr == nil && os.Rename(tmp, diskPath(key)) == nil {
			// stored
		} else {
			os.Remove(tmp)
		}
	}
	diskPrune()
}

// diskPrune deletes expired files, then the oldest ones until the folder is under the size limit.
func diskPrune() {
	ents, err := os.ReadDir(DiskDir)
	if err != nil {
		return
	}
	type f struct {
		path string
		size int64
		mod  time.Time
	}
	var files []f
	var total int64
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if filepath.Ext(e.Name()) == ".tmp" { // left by a crash mid-write
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
				os.Remove(filepath.Join(DiskDir, e.Name()))
			}
			continue
		}
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(DiskDir, e.Name())
		if time.Since(fi.ModTime()) > DiskTTL {
			os.Remove(p)
			continue
		}
		files = append(files, f{p, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, x := range files {
		if total <= diskMaxBytes {
			break
		}
		os.Remove(x.path)
		total -= x.size
	}
}
