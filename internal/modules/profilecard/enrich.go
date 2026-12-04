// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
)

// maxEnrich is how many discovered accounts are read per run (one page each).
const maxEnrich = 60

var notAProfile = regexp.MustCompile(`(?i)(log ?in|sign ?in|sign ?up|just a moment|access denied|attention required|captcha|are you a robot|404|not found|doesn.t exist|does not exist|no such user|page unavailable|forbidden|verify you are human|couldn.t find|this account)`)

// Enricher reads the public profile page of every account the username scan found (up to maxEnrich), turning "this
// username exists on site X" into a name, a bio, a picture and the links on the page. It runs only when profilecard was
// part of the run, asks for one page per account and skips accounts that were already read in depth.
func Enricher() engine.Enricher {
	return engine.Enricher{Module: "profilecard", Run: enrich}
}

func enrich(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding)) {
	covered := map[string]bool{"t.me": true}
	for _, sp := range specs {
		covered[hostOf(sp.url("x"))] = true
	}
	read := map[string]bool{}
	for _, f := range rep.Findings {
		if f.Record != nil && f.URL != "" {
			read[norm(f.URL)] = true
		}
	}
	type job struct {
		site, handle, page string
	}
	var jobs []job
	for _, f := range rep.Findings {
		if f.Module != "social" || f.Status != models.StatusFound || f.URL == "" {
			continue
		}
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		n := norm(f.URL)
		if covered[h] || read[n] {
			continue
		}
		read[n] = true
		handle := f.Details["username"]
		if handle == "" {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			handle = strings.TrimPrefix(parts[len(parts)-1], "@")
		}
		if handle == "" {
			handle = strings.SplitN(h, ".", 2)[0] // handle.site.com
		}
		jobs = append(jobs, job{strings.TrimSuffix(f.Source, " profile"), handle, f.URL})
		if len(jobs) >= maxEnrich {
			break
		}
	}
	if len(jobs) == 0 {
		return
	}
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, j := range jobs {
		j := j
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if ctx.Err() != nil {
				return
			}
			cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			doc, _, ev, ok := fetchPublic(cctx, c, j.page)
			if !ok {
				return
			}
			sp := spec{name: j.site}
			cd := tidy(parseOG(doc, j.handle), sp)
			if cd.empty() || !looksLikeProfile(cd, doc, j.handle, j.site) {
				return
			}
			f := models.Finding{Source: j.site + " profile card", Category: "profile", URL: j.page, Confidence: 0.55, Details: map[string]string{"account": j.handle, "found by": "the username scan"}}
			f.Evidence = append(f.Evidence, ev)
			f = build(f, sp, j.handle, cd)
			followLinks(cctx, c, &f, sp, j.handle, ownLinks(dedupe(cd.Links), f.URL, sp.name))
			mu.Lock()
			emit(f)
			mu.Unlock()
		}()
	}
	wg.Wait()
}

// looksLikeProfile rejects sign-in pages, challenges and "no such user" pages that answer 200: the page must mention the
// handle and its title and description must not read as an error or a login.
func looksLikeProfile(cd card, doc, handle, site string) bool {
	if pagecheck.Page(doc, site) != pagecheck.OK {
		return false
	}
	if notAProfile.MatchString(cd.Name) || (len(cd.Bio) < 200 && notAProfile.MatchString(cd.Bio)) {
		return false
	}
	n := strings.ToLower(strings.TrimSpace(cd.Name))
	if n == "" || n == strings.ToLower(site) {
		return false
	}
	return strings.Contains(strings.ToLower(doc), strings.ToLower(handle))
}
