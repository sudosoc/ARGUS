// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package social implements the username-enumeration module: it probes a
// large list of platforms concurrently and decides, from the HTTP status
// code and page content, whether the account exists.
package social

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/siteid"
	"github.com/sudosoc/argus/internal/util"
)

// Config tunes the module.
type Config struct {
	SitesFile  string   // custom site list (WMN format); empty = embedded defaults
	Categories []string // restrict to these site categories; empty = all
	Verify     bool     // re-probe each hit with a random canary username to reject false positives
	// DisabledFile lists sites a self-test found unreliable; they are skipped.
	// Empty means use every site.
	DisabledFile string
	// DeadFile remembers definitions whose domain no longer exists (see dead.go); two confirmations in separate runs switch one off.
	DeadFile string
	// Tier is the scan strength level (see LevelQuick … LevelAll); 0 means extended.
	Tier int
	// OnlySites restricts the scan to these site names (the "retry the failed checks" run); empty = all.
	OnlySites []string
	// HistoryFile keeps how each site's checks went in earlier runs (see history.go), so the scan starts with the sites that usually
	// answer well. Empty keeps no history and checks the sites in the site list's order.
	HistoryFile string
	// Now is the clock the history is stamped with (nil = time.Now); tests set it.
	Now func() time.Time
	// RetryBudget is the wall-clock limit of the second pass over transient failures (0 = DefaultRetryBudget). Checks it did not get to
	// are reported as gaps with the reason "retry budget exhausted"; they can be repeated with "Retry failed checks only".
	RetryBudget time.Duration
}

// DefaultRetryBudget is how long the second pass may run: slow sites are tried once more, but a few that never answer must not keep the
// whole collector (and everything that waits for it) busy for minutes.
const DefaultRetryBudget = 90 * time.Second

// Scanner is the social-media username module.
type Scanner struct {
	cfg   Config
	sites []Site
	gone  goneHosts
}

var _ scanner.Scanner = (*Scanner)(nil)

// New loads the site list and returns a ready module.
func New(cfg Config) (*Scanner, error) {
	sites, err := LoadSites(cfg.SitesFile)
	if err != nil {
		return nil, err
	}
	if off := LoadDisabled(cfg.DisabledFile); len(off) > 0 {
		kept := sites[:0]
		for _, st := range sites {
			if !off[st.Name] {
				kept = append(kept, st)
			}
		}
		sites = kept
	}
	maxTier := cfg.Tier
	if maxTier <= 0 {
		maxTier = LevelExtended
	}
	if len(cfg.OnlySites) > 0 {
		maxTier = LevelAll // a retry names its sites; the strength level must not drop them
	}
	{
		kept := sites[:0]
		for _, st := range sites {
			if st.inLevel(maxTier) {
				kept = append(kept, st)
			}
		}
		sites = kept
	}
	if len(cfg.Categories) > 0 {
		want := map[string]bool{}
		for _, c := range cfg.Categories {
			want[strings.ToLower(strings.TrimSpace(c))] = true
		}
		filtered := sites[:0]
		for _, s := range sites {
			cat := strings.ToLower(s.Cat)
			match := want[cat] || (want["nsfw"] && isNSFW(cat))
			for _, tg := range s.Tags {
				match = match || want[strings.ToLower(tg)]
			}
			if match {
				filtered = append(filtered, s)
			}
		}
		sites = filtered
	} else {
		// Adult sites are opt-in (-categories nsfw): they add noise and are
		// rarely what an investigation needs.
		filtered := sites[:0]
		for _, s := range sites {
			if !isNSFW(strings.ToLower(s.Cat)) {
				filtered = append(filtered, s)
			}
		}
		sites = filtered
	}
	if len(cfg.OnlySites) > 0 {
		want := map[string]bool{}
		for _, n := range cfg.OnlySites {
			want[n] = true
		}
		kept := sites[:0]
		for _, st := range sites {
			if want[st.Name] {
				kept = append(kept, st)
			}
		}
		sites = kept
	}
	return &Scanner{cfg: cfg, sites: sites}, nil
}

func (s *Scanner) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

// SiteCount returns how many platforms are loaded.
func (s *Scanner) SiteCount() int { return len(s.sites) }

func (s *Scanner) Name() string                { return "social" }
func (s *Scanner) Description() string         { return "username presence across social/dev/media platforms" }
func (s *Scanner) CanRun(t models.Target) bool { return len(t.Usernames()) > 0 }

// Scan fans one task per (username, site) pair out over the shared pool.
func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	users := t.Usernames()
	total := len(users) * len(s.sites)

	var (
		wg      sync.WaitGroup
		done    atomic.Int64
		retryMu sync.Mutex
		retry   []retryJob
		tblMu   sync.Mutex
		table   []string // every check and its outcome: nothing is silent
	)
	tableLine := func(site *Site, user, outcome string, code int, link string) string {
		return site.Name + "\t" + user + "\t" + outcome + "\t" + strconv.Itoa(code) + "\t" + link
	}
	rec := func(site *Site, user, outcome string, code int, link string) {
		tblMu.Lock()
		table = append(table, tableLine(site, user, outcome, code, link))
		tblMu.Unlock()
	}
	// Several definitions can describe one site (Peoople has one per profile kind): the same profile is reported once.
	// The hits of such a site are held until the scan ends and only the best one is reported, so the answer never depends on
	// which definition happened to reply first. A site with a single definition is reported at once.
	famCount := map[string]int{}
	for _, user := range users {
		for i := range s.sites {
			if site := &s.sites[i]; site.applicable(user) {
				famCount[familyKey(site, user)]++
			}
		}
	}
	var famMu sync.Mutex
	famHeld := map[string][]heldHit{}
	hold := func(site *Site, user string, f models.Finding, code int) bool {
		k := familyKey(site, user)
		if famCount[k] < 2 {
			return false
		}
		famMu.Lock()
		famHeld[k] = append(famHeld[k], heldHit{site, user, f, code})
		famMu.Unlock()
		return true
	}
	report := func() {
		n := int(done.Add(1))
		if d.Progress != nil {
			d.Progress(s.Name(), n, total)
		}
	}
	phase := func(name string, n int, until time.Time) {
		if d.Phase != nil {
			d.Phase(name, n, until)
		}
	}
	phase("scan", total, time.Time{})

	// Each check's start, duration and outcome go to the run timeline (measured here, no extra request).
	scanStart := time.Now()
	timing := func(site *Site, user string, start time.Time, o byte, outcome string, retry bool) {
		if d.Timing == nil {
			return
		}
		st := models.SiteTime{Site: site.Name, StartMS: start.Sub(scanStart).Milliseconds(), MS: time.Since(start).Milliseconds(),
			Outcome: outcomeName(o), Hit: strings.HasPrefix(outcome, "found"), Retry: retry}
		if len(users) > 1 {
			st.User = user
		}
		d.Timing(st)
	}

	// The sites that usually answer well first, the usually blocked or slow ones last (history.go); every site is still checked.
	var order []*Site
	if s.cfg.HistoryFile != "" {
		historyMu.Lock()
		order = orderSites(s.sites, loadHistory(s.cfg.HistoryFile))
		historyMu.Unlock()
	} else {
		order = orderSites(s.sites, nil)
	}
	notes := &siteNotes{}

submit:
	for _, user := range users {
		for _, site := range order {
			wg.Add(1)
			err := d.Pool.Submit(ctx, func() {
				defer wg.Done()
				defer report()
				start, outcome := time.Now(), ""
				first := func(st *Site, u, o string, c int, l string) {
					outcome = o
					rec(st, u, o, c, l)
				}
				cause := s.check(ctx, d.HTTP, site, user, emit, false, first, hold)
				if o, ok := outcomeOf(outcome, cause, time.Since(start)); ok && ctx.Err() == nil {
					notes.add(site.Name, o)
					timing(site, user, start, o, outcome, false)
				}
				if cause != "" {
					retryMu.Lock()
					retry = append(retry, retryJob{site, user})
					retryMu.Unlock()
				}
			})
			if err != nil { // context cancelled: task was not queued
				wg.Done()
				break submit
			}
		}
	}
	wg.Wait()

	// Second pass: connection-level failures (timeouts, DNS) on a busy or congested link are usually transient. Retry just those, gently,
	// within a fixed time budget: sites that still have not answered when it ends are reported as gaps, not waited for.
	if len(retry) > 0 && ctx.Err() == nil {
		budget := s.cfg.RetryBudget
		if budget <= 0 {
			budget = DefaultRetryBudget
		}
		// Let rate limits cool down before the second look, then go gently.
		select {
		case <-ctx.Done():
		case <-time.After(retryPause):
		}
		rctx, cancel := context.WithTimeout(ctx, budget)
		phase("retry", len(retry), time.Now().Add(budget))
		exhausted := func(j retryJob) {
			msg := "retry budget exhausted: the first attempt failed, and the second pass ran out of its " + budget.String() + " limit before this site could be checked again"
			link := j.site.prettyURL(j.user)
			rec(j.site, j.user, "failed: "+msg, 0, link)
			emit(models.Finding{Source: j.site.Name, Category: j.site.Cat, URL: link, Status: models.StatusError, Details: map[string]string{"error": msg}})
		}
		sem := make(chan struct{}, 12)
		for _, j := range retry {
			if ctx.Err() != nil {
				break
			}
			acquired := false
			select {
			case sem <- struct{}{}:
				acquired = true
			case <-rctx.Done():
			}
			if !acquired || rctx.Err() != nil {
				if acquired {
					<-sem
				}
				exhausted(j)
				continue
			}
			wg.Add(1)
			go func() {
				defer func() { <-sem; wg.Done() }()
				answered := false // the check reached an outcome (found, absent or failed) and recorded it
				start, outcome := time.Now(), ""
				s.check(rctx, d.HTTP, j.site, j.user, emit, true, func(st *Site, u, o string, c int, l string) {
					answered = true
					outcome = o
					rec(st, u, o, c, l)
				}, hold)
				if !answered && rctx.Err() != nil && ctx.Err() == nil {
					exhausted(j) // cut off by the budget while waiting for the site
					timing(j.site, j.user, start, outTimeout, "", true)
				} else if o, ok := outcomeOf(outcome, "", time.Since(start)); ok && ctx.Err() == nil {
					timing(j.site, j.user, start, o, outcome, true)
				}
			}()
		}
		wg.Wait()
		cancel()
	}
	// Hits held back because the site has several definitions: the best one is reported, the others stay visible in the table.
	famKeys := make([]string, 0, len(famHeld))
	for k := range famHeld {
		famKeys = append(famKeys, k)
	}
	sort.Strings(famKeys)
	for _, k := range famKeys {
		hits := famHeld[k]
		best := 0
		for i, h := range hits {
			if h.f.Confidence > hits[best].f.Confidence || (h.f.Confidence == hits[best].f.Confidence && h.site.Name < hits[best].site.Name) {
				best = i
			}
		}
		w := hits[best]
		for i, h := range hits {
			if i == best {
				continue
			}
			old := tableLine(h.site, h.user, "found", h.code, h.f.URL)
			nu := tableLine(h.site, h.user, "found (the same profile as "+w.site.Name+", reported once)", h.code, h.f.URL)
			tblMu.Lock()
			for j := range table {
				if table[j] == old {
					table[j] = nu
					break
				}
			}
			tblMu.Unlock()
		}
		emit(w.f)
	}
	phase("finish", 0, time.Time{})
	_ = saveHistory(s.cfg.HistoryFile, notes, s.now())

	// Definitions whose site is gone: remembered, and switched off once two runs have confirmed it.
	if names := s.deadSites(); len(names) > 0 {
		if off := noteDead(s.cfg.DeadFile, names, time.Now()); len(off) > 0 && s.cfg.DisabledFile != "" {
			cur := LoadDisabled(s.cfg.DisabledFile)
			var all []string
			for n := range cur {
				all = append(all, n)
			}
			add := 0
			for _, n := range off {
				if !cur[n] {
					all = append(all, n)
					add++
				}
			}
			if add > 0 {
				_ = SaveDisabled(s.cfg.DisabledFile, all)
			}
		}
	}

	// The full table of what was checked and what came back (found, not found,
	// blocked, inconclusive, failed), kept whole in the report.
	if len(table) > 0 {
		sort.Strings(table)
		out := "site\tusername\toutcome\thttp status\turl\n" + strings.Join(table, "\n")
		emit(models.Finding{Source: "social: every check", Category: "toolrun", Status: models.StatusFound, Details: map[string]string{
			"command": strconv.Itoa(len(table)) + " site checks", "output": out, "bytes": strconv.Itoa(len(out)), "truncated": "no"}})
	}
	return ctx.Err()
}

// retryPause is how long the second pass waits before it re-checks the transient failures.
var retryPause = 3 * time.Second

// heldHit is a found result kept until the best definition of its site is known.
type heldHit struct {
	site *Site
	user string
	f    models.Finding
	code int
}

type retryJob struct {
	site *Site
	user string
}

type verdict int

const (
	vAbsent verdict = iota
	vPresent
	vBlocked // rate-limited / WAF / captcha: result untrustworthy
	vUnknown // response matched neither the "exists" nor the "missing" signature
)

// check probes one site for one username and emits the outcome. When final is
// false, a connection-level failure is not reported: check returns what went wrong
// so the caller can retry it later (and note it in the site's history); it returns
// "" when the check reached an outcome or was not made.
func (s *Scanner) check(ctx context.Context, c *httpx.Client, site *Site, user string, emit func(models.Finding), final bool, rec func(*Site, string, string, int, string), hold func(*Site, string, models.Finding, int) bool) (retry string) {
	if ctx.Err() != nil || !site.applicable(user) {
		return ""
	}
	base := models.Finding{Source: site.Name, Category: site.Cat, URL: site.prettyURL(user)}

	v, resp, err := probe(ctx, c, site, user)
	if err != nil {
		if ctx.Err() != nil {
			return ""
		}
		if !final {
			if msg := err.Error(); msg != "" {
				return msg
			}
			return "failed"
		}
		f := base
		f.Status = models.StatusError
		msg := err.Error()
		if models.CauseOf(msg) == models.CauseDNS {
			if host := site.definitionHost(); host != "" && s.gone.check(ctx, host, site.Name) {
				msg = "dead definition: " + host + " no longer exists (DNS said so twice and a control lookup worked)"
			} else if site.subdomain && host != "" {
				// The site itself resolves, the account's own sub-domain does not: the account does not exist.
				if uh := hostOf(site.checkURL(site.clean(user))); uh != "" && s.gone.check(ctx, uh, site.Name) {
					f := base
					f.Status = models.StatusNotFound
					f.Details = map[string]string{"reason": "the sub-domain " + uh + " does not exist while " + host + " does"}
					rec(site, user, "not found", 0, base.URL)
					emit(f)
					return ""
				}
			}
		}
		f.Details = map[string]string{"error": msg}
		rec(site, user, "failed: "+msg, 0, base.URL)
		emit(f)
		return ""
	}

	switch v {
	case vPresent:
		conf := 0.6 // status code alone
		state := "status code only"
		if site.hasMarker() {
			conf = 0.9 // positive content marker as well
			state = "content marker"
		}
		// A signature that is only a status code cannot tell a profile from a site that answers 200 for any name (forum
		// templates, soft 404s). Those hits are always checked with a random username: if the site also "finds" that,
		// the hit is rejected. Sites with their own content marker are checked only when the operator asked (-verify).
		if s.cfg.Verify || !site.hasMarker() || (site.MCode != 0 && site.MCode == site.ECode && site.MString == "" && len(site.MStrings) == 0) {
			canary := randomCanary()
			cv, _, cerr := probe(ctx, c, site, canary)
			switch {
			case ctx.Err() != nil:
				return ""
			case cerr == nil && cv == vPresent:
				// The site says a random string exists too: signature is useless here.
				f := base
				f.Status = models.StatusNotFound
				f.Details = map[string]string{"reason": "canary username also matched (false positive)"}
				rec(site, user, "rejected: a random username also matched", resp.StatusCode, base.URL)
				emit(f)
				return ""
			case cerr == nil && cv == vAbsent:
				conf = minF(conf+0.05, 0.95)
				state = "confirmed: a random username is absent on this site"
			default:
				// the control request failed or was inconclusive: keep the hit, but say it is unverified
				if !site.hasMarker() {
					conf = minF(conf, 0.4)
					state = "unverified: status code only, the control check was inconclusive"
				}
			}
		}
		// A 200 page that is really a sign-up, log-in, landing, parked or "no such account" page is not a profile,
		// whatever the site's signature says; a site with its own positive marker is trusted for landing copy only.
		if r := pagecheck.Page(bodyText(resp), site.Name); r != pagecheck.OK && (!site.hasMarker() || r == pagecheck.Signup || r == pagecheck.Login || r == pagecheck.Missing || r == pagecheck.Parked) {
			f := base
			f.Status = models.StatusNotFound
			f.Details = map[string]string{"reason": "the page is a " + string(r) + ", not a profile"}
			rec(site, user, "rejected: "+string(r), resp.StatusCode, base.URL)
			emit(f)
			return ""
		}
		f := base
		f.Status = models.StatusFound
		f.Confidence = conf
		f.Details = map[string]string{"username": site.clean(user), "http_status": strconv.Itoa(resp.StatusCode), "verification": state}
		if site.clean(user) != user {
			f.Details["name note"] = "the site cannot hold the character(s) " + strconv.Quote(site.Strip) + ": the name was checked as " + site.clean(user)
		}
		if strings.HasPrefix(state, "unverified") {
			f.Details["unverified"] = "yes"
		}
		if isSearchURL(f.URL) {
			// a search endpoint lists names that contain the term, so a hit may be someone else with a similar name
			f.Confidence = minF(conf, 0.45)
			f.Details["note"] = "search endpoint: it lists accounts whose name contains the term, so this may be other people; open it and check"
		}
		// Profile pages usually carry Open Graph metadata: the display name,
		// bio and avatar are useful for matching the account to the subject.
		if m := extract.ParseMeta(bodyText(resp)); m.Title != "" || m.Description != "" {
			if t := util.FirstNonEmpty(m.OGTitle, m.Title); t != "" && !strings.EqualFold(t, site.Name) {
				f.Details["page title"] = util.Clip(t, 140)
			}
			if m.Description != "" {
				f.Details["description"] = util.Clip(m.Description, 220)
			}
			if m.OGImage != "" && !pagecheck.Brand(m.OGImage, base.URL) {
				f.Details["avatar"] = util.Clip(m.OGImage, 300)
			}
		}
		rec(site, user, "found", resp.StatusCode, base.URL)
		if hold(site, user, f, resp.StatusCode) {
			return ""
		}
		emit(f)
	case vBlocked:
		// Rate limits and server trouble pass; a bot check or login wall does not (and is never worked around).
		why := blockedWhy(resp)
		if !final && models.Transient(models.CauseOf(why)) {
			return why
		}
		f := base
		f.Status = models.StatusError
		f.Details = map[string]string{"error": why, "http_status": strconv.Itoa(resp.StatusCode)}
		rec(site, user, why, resp.StatusCode, base.URL)
		emit(f)
	case vUnknown:
		// The page matched neither signature. A template that answers the same way for any name is not evidence: ask the site about a random
		// username too. Same status and a page of the same shape (title, size within 15 %) = the site says nothing about the name, so drop
		// the hit; a clearly different answer lifts it from "unverified"; no usable control leaves it as it was (unverified, 30 %).
		control := ""
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if cv, cresp, cerr := probe(ctx, c, site, randomCanary()); ctx.Err() != nil {
				return ""
			} else if cerr == nil && cresp != nil && cv != vBlocked {
				if sameShape(resp, cresp) {
					f := base
					f.Status = models.StatusNotFound
					f.Details = map[string]string{"reason": "the site answers a random username the same way: its page says nothing about this name"}
					rec(site, user, "rejected: a random username gets the same page", resp.StatusCode, base.URL)
					emit(f)
					return ""
				}
				control = "a random username gets a different page"
			}
		}
		f := base
		f.Status = models.StatusUncertain
		f.Confidence = 0.3
		if control != "" {
			f.Confidence = 0.5
		}
		f.Details = map[string]string{"username": user, "http_status": strconv.Itoa(resp.StatusCode), "note": "response matched no known signature", "unverified": "yes", "verification": "unverified: the page matched neither the found nor the missing signature"}
		if control != "" {
			f.Details["verification"] = "unverified: the page matched neither signature, but " + control
		}
		// Only surfaced when the status is a success code; other statuses are noise.
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			emit(f)
		}
		rec(site, user, "inconclusive: the response matched no signature", resp.StatusCode, base.URL)
	default:
		f := base
		f.Status = models.StatusNotFound
		rec(site, user, "not found", resp.StatusCode, base.URL)
		emit(f)
	}
	return ""
}

// probe sends the request for one (site, username) and classifies the reply.
func probe(ctx context.Context, c *httpx.Client, site *Site, user string) (verdict, *httpx.Response, error) {
	enc := url.PathEscape(site.clean(user))
	req := httpx.Request{
		Method:     "GET",
		URL:        site.checkURL(enc),
		Headers:    site.Headers,
		NoRedirect: site.Check == checkRedirect || (site.ECode >= 300 && site.ECode < 400),
	}
	if site.PostBody != "" {
		req.Method = "POST"
		req.Body = strings.ReplaceAll(site.PostBody, accountToken, site.clean(user))
	}
	resp, err := c.Do(ctx, req)
	if err != nil {
		return vUnknown, nil, err
	}
	return classify(site, resp), resp, nil
}

// blockedWhy words a refused check so the cause can be read back from it (models.CauseOf).
func blockedWhy(r *httpx.Response) string {
	switch {
	case r.StatusCode == 429:
		return "blocked: too many requests (HTTP 429)"
	case r.StatusCode >= 500:
		return "blocked: server error (HTTP " + strconv.Itoa(r.StatusCode) + ")"
	case isWall(bodyText(r)):
		return "blocked by a bot check or login page"
	case r.StatusCode == 403 || r.StatusCode == 401 || r.StatusCode == 451:
		return "blocked: forbidden (HTTP " + strconv.Itoa(r.StatusCode) + ")"
	}
	return "blocked or rate-limited"
}

// classify applies the site's signatures to a response.
func classify(site *Site, r *httpx.Response) verdict {
	body := bodyText(r)
	code := r.StatusCode
	for _, e := range site.Errors {
		if e != "" && strings.Contains(body, e) {
			return vBlocked
		}
	}
	if isWall(body) {
		return vBlocked // a bot check, login or suspension page is not an answer about the account
	}
	if site.Ignore403 && code == 403 {
		code = site.ECode
	}
	// A 200 page whose title says the user does not exist is not a profile (only for sites with no positive marker of their own).
	if code == site.ECode && !site.hasMarker() && isMissingTitle(body) {
		return vAbsent
	}

	if site.Check == checkRedirect {
		switch {
		case code >= 200 && code < 300:
			return vPresent
		case code == 403 || code == 407 || code == 429 || code == 401 || code == 451 || code >= 500:
			return vBlocked
		case code >= 300 && code < 500:
			return vAbsent
		}
		return vUnknown
	}

	// "Missing" signatures win: many sites return 200 with a "not found" page.
	if site.MString != "" && strings.Contains(body, site.MString) {
		return vAbsent
	}
	for _, m := range site.MStrings {
		if m != "" && strings.Contains(body, m) {
			return vAbsent
		}
	}
	if site.MCode != 0 && site.MCode != site.ECode && code == site.MCode && site.MString == "" && len(site.MStrings) == 0 {
		return vAbsent
	}
	if code == site.ECode && site.hasExistsMarker(body) {
		return vPresent
	}

	switch code {
	case 403, 407, 429, 503, 401, 451:
		return vBlocked
	case 404, 410:
		return vAbsent
	}
	if code >= 500 && code != site.ECode {
		return vBlocked // the site is failing: not an answer about the account, and worth a second look
	}
	// Status matched "exists" but the content marker did not: the page is a
	// generic/soft-404 shell rather than a profile.
	if code == site.ECode {
		return vAbsent
	}
	return vUnknown
}

// hasMarker reports whether the site defines any positive content marker.
func (s *Site) hasMarker() bool { return s.EString != "" || len(s.EStrings) > 0 }

// hasExistsMarker is true when the site needs no positive marker or the body has one.
func (s *Site) hasExistsMarker(body string) bool {
	if !s.hasMarker() {
		return true
	}
	if s.EString != "" && strings.Contains(body, s.EString) {
		return true
	}
	for _, m := range s.EStrings {
		if m != "" && strings.Contains(body, m) {
			return true
		}
	}
	return false
}

func randomCanary() string {
	b := make([]byte, 7)
	_, _ = rand.Read(b)
	return "zq" + hex.EncodeToString(b) // 16 chars, letters+digits, valid in subdomains
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func isNSFW(cat string) bool { return strings.Contains(cat, "nsfw") }

var (
	wallTitle    = regexp.MustCompile(`(?i)just a moment|making sure you.?re not a bot|security verification|attention required|access denied|account suspended|ddos-guard|crowdsec|verify you are (a )?human|^\s*(log ?in|sign ?in|вход)\s*([|\-–·].*)?$`)
	missingTitle = regexp.MustCompile(`(?i)(user|profile|page|account|member|player|channel)s? (was |is )?(not found|doesn.?t exist|does not exist|unavailable)|no such (user|profile|member)|^\s*404\b|page not found|não existe|no existe|n.existe pas|nicht gefunden`)
)

// bodyText is the response body as UTF-8 text (pages served as windows-1251, Shift_JIS … are converted).
// sameShape reports whether two responses are the same template: same status, same title and a body within 15 % of the same size.
func sameShape(a, b *httpx.Response) bool {
	if a.StatusCode != b.StatusCode {
		return false
	}
	ba, bb := bodyText(a), bodyText(b)
	if la, lb := float64(len(ba)), float64(len(bb)); la == 0 || lb == 0 || la/lb > 1.15 || lb/la > 1.15 {
		return false
	}
	ta, tb := titles(ba), titles(bb)
	if len(ta) != len(tb) {
		return false
	}
	for i := range ta {
		if ta[i] != tb[i] {
			return false
		}
	}
	return true
}

func bodyText(r *httpx.Response) string {
	return string(fetch.ToUTF8(r.Body, r.Header.Get("Content-Type")))
}

func titles(body string) []string {
	m := extract.ParseMeta(body)
	var out []string
	for _, t := range []string{m.Title, m.OGTitle} {
		if t = strings.TrimSpace(html.UnescapeString(t)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// isWall reports whether the page is a bot check, sign-in wall or suspension notice, judged by its titles only so that a
// profile that merely mentions these words is not taken for one.
func isWall(body string) bool {
	for _, t := range titles(body) {
		if wallTitle.MatchString(t) {
			return true
		}
	}
	return false
}

// isMissingTitle reports whether a page's title says the account does not exist.
func isMissingTitle(body string) bool {
	for _, t := range titles(body) {
		if missingTitle.MatchString(t) {
			return true
		}
	}
	return false
}

var searchURL = regexp.MustCompile(`(?i)(/search\b|search\.php|searchpage|advancedsearch|[?&](q|query|keywords|inname|search)=)`)

// isSearchURL reports whether a check address is a site search rather than a profile page.
func isSearchURL(u string) bool { return searchURL.MatchString(u) }

// familyKey identifies "the same account on the same site" across the several definitions one site may have.
func familyKey(site *Site, user string) string {
	return siteid.Family(site.Name, site.prettyURL(user), site.clean(user))
}

// deadSites lists the definitions whose host was confirmed gone in this run.
func (s *Scanner) deadSites() []string {
	s.gone.mu.Lock()
	defer s.gone.mu.Unlock()
	var out []string
	for i := range s.sites {
		if h := s.sites[i].definitionHost(); h != "" && s.gone.seen[h] {
			out = append(out, s.sites[i].Name)
		}
	}
	return out
}
