// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/jsonld"
	"github.com/sudosoc/argus/internal/models"
)

// maxLinkedInPivots is how many discovered LinkedIn profiles are read per run. LinkedIn restricts automated access, so this
// stays small and the reads are spaced (liGate).
const maxLinkedInPivots = 3

// reLinkedIn finds LinkedIn profile addresses written in a page, a bio or a list of links.
var reLinkedIn = regexp.MustCompile(`(?i)(?:https?://)?(?:[a-z]{2,3}\.)?(?:www\.)?linkedin\.com/in/[A-Za-z0-9\-_%.]+`)

// reSlug is a plausible LinkedIn vanity slug.
var reSlug = regexp.MustCompile(`^[a-z0-9\-_%.]{3,100}$`)

// pivotModules are the collectors whose links are stated by the account owner (their own page, their own profile, their own
// records). A LinkedIn address that only a search result or a third-party mention names is not read.
var pivotModules = map[string]int{"profiles": 0, "profilecard": 0, "records": 0, "domain": 1, "sitefiles": 1, "keys": 1, "idproofs": 1, "footprint": 2, "people": 2}

// LinkedInEnricher reads the logged-out public view of LinkedIn profiles that other sources linked to during the run: the
// LinkedIn link on the person's website, in a bio, or among another profile's links. It runs only when the people module ran,
// reads at most maxLinkedInPivots profiles, one at a time and spaced, and stops when LinkedIn refuses or shows its sign-in wall.
// With useBrowser, a refused page is asked of the operator's own browser (fresh empty profile, no cookies, never signed in).
func LinkedInEnricher(useBrowser bool) engine.Enricher {
	var stop atomic.Bool // LinkedIn said no (wall or refusal): never insist, whatever jobs are left
	return engine.Enricher{
		Module: "people",
		Jobs:   linkedInJobs,
		Read: func(ctx context.Context, c *httpx.Client, job engine.EnrichJob) []models.Finding {
			if stop.Load() {
				return nil
			}
			out := linkedInRead(ctx, c, job, useBrowser)
			if len(out) == 1 && out[0].Status == models.StatusError {
				stop.Store(true)
			}
			return out
		},
		Parallel:   1,
		EarlyLimit: maxLinkedInPivots,
	}
}

// liJob is one discovered LinkedIn profile to read.
type liJob struct {
	url, foundOn, source string
}

// linkedInJobs picks the LinkedIn profiles to read: linked from an owner-stated source, not given in the target (the people
// module already read those), not already read, and none at all once LinkedIn has refused or walled this run.
func linkedInJobs(rep *models.Report) []engine.EnrichJob {
	done := map[string]bool{}
	for _, l := range rep.Target.Links {
		if k := liKey(l); k != "" {
			done[k] = true
		}
	}
	for _, f := range rep.Findings {
		if f.Source != "LinkedIn public profile" {
			continue
		}
		if f.Status == models.StatusError {
			e := f.Details["error"]
			if f.Details["access"] == "sign_in" || strings.Contains(e, "blocks automated access") || strings.Contains(e, "headless browser") {
				return nil // LinkedIn already said no in this run: never insist
			}
			continue
		}
		if f.Record != nil {
			if k := f.Record.IDs["linkedin"]; k != "" {
				done[k] = true
			}
			if k := liKey(f.Record.URL); k != "" {
				done[k] = true
			}
		}
		if k := liKey(f.URL); k != "" {
			done[k] = true
		}
	}
	type cand struct {
		slug string
		job  liJob
		rank int
		pos  int
	}
	var cands []cand
	seen := map[string]bool{}
	add := func(raw string, f models.Finding, rank, pos int) {
		k := liKey(raw)
		if k == "" || !reSlug.MatchString(k) || done[k] || seen[k] {
			return
		}
		seen[k] = true
		cands = append(cands, cand{k, liJob{"https://www.linkedin.com/in/" + k + "/", f.URL, f.Source}, rank, pos})
	}
	for i, f := range rep.Findings {
		rank, ok := pivotModules[f.Module]
		if strings.HasPrefix(f.Module, "posts") {
			rank, ok = 2, true
		}
		if !ok || f.Status == models.StatusError || f.Source == "LinkedIn public profile" {
			continue
		}
		if f.Record != nil {
			for _, w := range f.Record.Websites {
				add(w, f, rank, i)
			}
			for _, m := range reLinkedIn.FindAllString(f.Record.Bio, -1) {
				add(m, f, rank, i)
			}
		}
		for _, e := range f.Entities {
			if e.Type == models.EntURL {
				add(e.Value, f, rank, i)
			}
		}
		keys := make([]string, 0, len(f.Details))
		for k := range f.Details {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, m := range reLinkedIn.FindAllString(f.Details[k], -1) {
				add(m, f, rank, i)
			}
		}
	}
	sort.SliceStable(cands, func(a, b int) bool {
		if cands[a].rank != cands[b].rank {
			return cands[a].rank < cands[b].rank
		}
		return cands[a].pos < cands[b].pos
	})
	var jobs []engine.EnrichJob
	for _, c := range cands {
		jobs = append(jobs, engine.EnrichJob{Key: "linkedin:" + c.slug, Data: c.job})
		if len(jobs) >= maxLinkedInPivots {
			break
		}
	}
	return jobs
}

// liGate spaces every LinkedIn request of the process, so discovered profiles are never read in a burst.
var liGate struct {
	sync.Mutex
	last time.Time
}

func liWait(ctx context.Context) bool {
	liGate.Lock()
	defer liGate.Unlock()
	if d := liPause - time.Since(liGate.last); d > 0 && !liGate.last.IsZero() {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
		}
	}
	liGate.last = time.Now()
	return true
}

// linkedInRead reads one discovered LinkedIn profile.
func linkedInRead(ctx context.Context, c *httpx.Client, job engine.EnrichJob, useBrowser bool) []models.Finding {
	j, ok := job.Data.(liJob)
	if !ok || ctx.Err() != nil || !liWait(ctx) {
		return nil
	}
	var bin string
	if useBrowser {
		var err error
		if bin, err = liFind(); err != nil {
			useBrowser = false
		}
	}
	r := readLinkedInPage(ctx, c, j.url, useBrowser, bin)
	switch r.outcome {
	case liWall:
		f := wallFinding(j.url)
		f.Details["found on"] = j.foundOn
		return []models.Finding{f}
	case liRefused:
		msg := "LinkedIn blocks automated access (" + j.url + "). argus does not evade this: open the profile yourself and paste its text into the Notes box, or use the manual link"
		if useBrowser {
			msg = "headless browser: " + r.err + " (" + j.url + "). argus does not log in or solve CAPTCHAs: paste the profile text into the Notes box instead"
		}
		f := errFinding("LinkedIn public profile", msg)
		f.Details["found on"] = j.foundOn
		return []models.Finding{f}
	case liOK:
	default:
		return nil
	}
	persons := jsonld.Persons(r.body)
	if len(persons) == 0 {
		return nil
	}
	rec := linkedInRecord(persons[0], extract.ParseMeta(r.body), r.final, j.url)
	// The address was stated by another source, not by the operator: its entities stay weak (an empty target trusts nothing).
	f := finding("LinkedIn public profile", "identity", 0.8, rec, models.Target{})
	f.Details["found on"] = j.foundOn
	if j.source != "" {
		f.Details["linked from"] = j.source
	}
	return []models.Finding{f}
}
