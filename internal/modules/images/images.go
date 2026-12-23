// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package images hunts for pictures of the subject beyond what the profile
// collectors already return:
//
//   - avatars for the given handle on major services (via unavatar.io, a public
//     avatar resolver, so no site-by-site scraping or login is needed);
//   - web image search results for the full name, filtered to pages whose
//     title actually contains the name.
//
// Neither is proof of identity. A handle can belong to someone else and a web
// image of a common name can show a stranger, so every result is labelled with
// how it was found, emitted as an unverified candidate, and left to the photo
// stage (which groups identical pictures) and the operator to judge.
package images

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/scanner"
)

// Scanner is the images module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "images" }
func (s *Scanner) Description() string {
	return "pictures of the subject: avatars for a handle on major services and web image search for the name"
}

func (s *Scanner) CanRun(t models.Target) bool {
	return len(strings.Fields(t.FullName)) >= 2 || strings.TrimSpace(t.Username) != "" || strings.TrimSpace(t.Alias) != ""
}

// avatarServices are services unavatar.io can resolve by handle.
var avatarServices = []string{"github", "x", "gitlab", "reddit", "twitch", "youtube", "tiktok", "telegram", "soundcloud", "substack", "dribbble", "behance", "medium", "deviantart", "pinterest", "spotify", "patreon", "linktree"}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var handles []string
	for _, h := range []string{t.Username, t.Alias} {
		h = strings.TrimPrefix(strings.TrimSpace(h), "@")
		if h != "" && !strings.ContainsAny(h, " /@") && !contains(handles, h) {
			handles = append(handles, h)
		}
	}
	type job func()
	var jobs []job
	run := &avatarRun{}
	for _, h := range handles {
		for _, svc := range avatarServices {
			h, svc := h, svc
			jobs = append(jobs, func() { avatar(ctx, d.HTTP, svc, h, emit, run) })
		}
	}
	if len(strings.Fields(t.FullName)) >= 2 {
		jobs = append(jobs, func() { bingImages(ctx, d.HTTP, t, emit) })
	}
	var (
		wg   sync.WaitGroup
		done atomic.Int64
	)
	for _, j := range jobs {
		wg.Add(1)
		j := j
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			j()
			if d.Progress != nil {
				d.Progress(s.Name(), int(done.Add(1)), len(jobs))
			}
		}); err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	// Never end silently: when the resolver refused, say that pictures are missing because of it, and how many were found another way.
	if run.limited.Load() && ctx.Err() == nil {
		msg := "photos unavailable: unavatar.io answered HTTP 429 (too many requests)"
		if n := run.own.Load(); n > 0 {
			msg += "; " + strconv.Itoa(int(n)) + " avatar(s) were read from the platforms' own public addresses instead, the rest could not be fetched this time"
		} else {
			msg += ", and the platforms' own public addresses gave no picture; run again later"
		}
		emit(models.Finding{Source: "Avatars (unavatar.io)", Category: "photo", Status: models.StatusError, Details: map[string]string{"error": msg}})
	}
	return ctx.Err()
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// avatar asks the resolver for a handle's picture. fallback=false makes it
// answer 404 instead of a generic placeholder.
func avatar(ctx context.Context, c *httpx.Client, svc, handle string, emit func(models.Finding), run *avatarRun) {
	if !run.limited.Load() { // once the resolver has said "too many requests", asking again only makes it worse
		u := unavatarBase + "/" + svc + "/" + url.PathEscape(handle) + "?fallback=false"
		resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second, NoRetry: true})
		switch {
		case err == nil && resp.StatusCode == 200 && strings.HasPrefix(resp.Header.Get("Content-Type"), "image/"):
			emitAvatar(emit, svc, handle, u, "resolved by unavatar.io")
			return
		case err == nil && resp.StatusCode == 404:
			return // the resolver says there is no such avatar
		case err == nil && resp.StatusCode == 429:
			run.limited.Store(true)
		}
	}
	// The resolver is rate-limited or failed: ask the platform itself for the address it publishes.
	if u := ownAvatar(ctx, c, svc, handle); u != "" {
		run.own.Add(1)
		emitAvatar(emit, svc, handle, u, "the address "+svc+" itself publishes")
	}
}

// unavatarBase is the resolver's address (a variable so tests can point it at a local server).
var unavatarBase = "https://unavatar.io"

// avatarRun is the state shared by one scan's avatar lookups.
type avatarRun struct {
	limited atomic.Bool  // unavatar.io answered 429
	own     atomic.Int64 // avatars found from the platforms' own addresses
}

// directAvatar are platforms that serve a handle's picture from a fixed public address (it redirects to the image).
var directAvatar = map[string]string{
	"github": "https://github.com/%s.png?size=256",
	"gitlab": "https://gitlab.com/%s.png",
}

// profilePage are platforms whose public profile page names the picture in its Open Graph metadata.
var profilePage = map[string]string{
	"telegram": "https://t.me/%s", "soundcloud": "https://soundcloud.com/%s", "medium": "https://medium.com/@%s",
	"youtube": "https://www.youtube.com/@%s", "dribbble": "https://dribbble.com/%s", "behance": "https://www.behance.net/%s",
	"deviantart": "https://www.deviantart.com/%s", "pinterest": "https://www.pinterest.com/%s/", "patreon": "https://www.patreon.com/%s",
	"linktree": "https://linktr.ee/%s", "substack": "https://%s.substack.com/", "twitch": "https://www.twitch.tv/%s", "tiktok": "https://www.tiktok.com/@%s",
}

// ownAvatar returns the picture address a platform itself publishes for a handle, or "". Pages are read the way a visitor sees them
// (no sign-in); a sign-up, landing or "no such account" page and a site logo are never a person's picture.
func ownAvatar(ctx context.Context, c *httpx.Client, svc, handle string) string {
	if f, ok := directAvatar[svc]; ok {
		u := fmt.Sprintf(f, url.PathEscape(handle))
		pg := fetch.For(c).Get(ctx, u, fetch.Options{Timeout: 15 * time.Second, Module: "images", MaxBody: 2 << 20})
		if pg.Access == fetch.OK && len(pg.Body) > 0 {
			return u
		}
		return ""
	}
	tpl, ok := profilePage[svc]
	if !ok {
		return ""
	}
	page := fmt.Sprintf(tpl, url.PathEscape(handle))
	pg := fetch.For(c).Get(ctx, page, fetch.Options{Timeout: 15 * time.Second, Module: "images"})
	if pg.Access != fetch.OK || pagecheck.Page(string(pg.Body), svc) != pagecheck.OK {
		return ""
	}
	img := strings.TrimSpace(html.UnescapeString(extract.ParseMeta(string(pg.Body)).OGImage))
	if img == "" || !strings.HasPrefix(img, "http") || pagecheck.Brand(img, page) {
		return ""
	}
	return img
}

func emitAvatar(emit func(models.Finding), svc, handle, u, how string) {
	emit(models.Finding{Source: "Avatar: " + svc, Category: "photo", URL: u, Status: models.StatusUncertain, Confidence: 0.4,
		Details: map[string]string{"handle": handle, "service": svc,
			"note": "avatar of this handle on " + svc + " (" + how + "); the handle may belong to someone else"},
		Entities: []models.Entity{{Type: models.EntImage, Value: u}}})
}

var bingTile = regexp.MustCompile(`(?s)class="iusc"[^>]*\sm="([^"]+)"`)

type bingMeta struct {
	Murl string `json:"murl"`
	Turl string `json:"turl"`
	Purl string `json:"purl"`
	T    string `json:"t"`
}

// bingImages runs a web image search for the quoted name and keeps results
// whose page title contains every word of the name.
func bingImages(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	q := `"` + t.FullName + `"`
	names := []string{t.FullName}
	if v := identity.SearchVariants(t.FullName, 1); len(v) > 0 { // Elsayed / Alsayed: one search for both spellings
		q = `(` + q + ` OR "` + v[0] + `")`
		names = append(names, v[0])
	}
	if t.Company != "" {
		q += " " + t.Company
	}
	u := "https://www.bing.com/images/search?form=HDRSC2&q=" + url.QueryEscape(q)
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 25 * time.Second, MaxBody: 4 << 20,
		Headers: map[string]string{"Accept-Language": "en-US,en;q=0.9"}})
	if err != nil || resp.StatusCode != 200 {
		if ctx.Err() == nil {
			why := "could not be reached"
			if err == nil {
				why = "answered HTTP " + strconv.Itoa(resp.StatusCode)
			}
			emit(models.Finding{Source: "Web image search", Category: "photo", Status: models.StatusError,
				Details: map[string]string{"error": "the image search " + why + ": nothing was searched, which is not the same as no pictures"}})
		}
		return
	}
	n := 0
	seen := map[string]bool{}
	for _, m := range bingTile.FindAllStringSubmatch(string(resp.Body), -1) {
		var meta bingMeta
		if json.Unmarshal([]byte(html.UnescapeString(m[1])), &meta) != nil || meta.Turl == "" {
			continue
		}
		// the page names the person: every word of the typed name, or of its other spelling, in any spelling that counts as the same name
		if !identity.NameInText(meta.T, names...) || seen[meta.Murl] {
			continue
		}
		seen[meta.Murl] = true
		det := map[string]string{"page": meta.Purl, "title": meta.T, "original image": meta.Murl,
			"note": "found by web image search for the name; unverified, may show a different person with the same name"}
		emit(models.Finding{Source: "Web image search", Category: "photo", URL: meta.Purl, Status: models.StatusUncertain, Confidence: 0.3,
			Details: det, Entities: []models.Entity{{Type: models.EntImage, Value: meta.Turl}}})
		if n++; n >= 12 {
			break
		}
	}
}
