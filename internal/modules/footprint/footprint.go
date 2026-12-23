// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package footprint maps the public digital footprint of an email address or
// phone number using only public, unauthenticated sources: DNS, Gravatar's
// public avatar endpoint, and search-engine scraping whose hits are verified
// by fetching each page and confirming the identifier really appears on it.
//
// It deliberately does not query or download breach/credential databases.
package footprint

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/dorks"
	"github.com/sudosoc/argus/internal/scanner"
)

// Config tunes the module.
type Config struct {
	Searcher   *dorks.Searcher // shared scraper (recommended); a default is built when nil
	MaxResults int             // search hits examined per query (default 8)
}

// Scanner is the digital-footprint module.
type Scanner struct {
	cfg    Config
	search *dorks.Searcher
}

var _ scanner.Scanner = (*Scanner)(nil)

// New builds the module.
func New(cfg Config) (*Scanner, error) {
	if cfg.MaxResults <= 0 {
		cfg.MaxResults = 8
	}
	if cfg.Searcher == nil {
		s, err := dorks.NewSearcher(nil, 0)
		if err != nil {
			return nil, err
		}
		cfg.Searcher = s
	}
	return &Scanner{cfg: cfg, search: cfg.Searcher}, nil
}

func (s *Scanner) Name() string { return "footprint" }
func (s *Scanner) Description() string {
	return "email/phone public footprint: MX, Gravatar, verified web mentions"
}
func (s *Scanner) CanRun(t models.Target) bool { return t.Email != "" || t.Phone != "" }

// Scan queues every check on the shared pool.
func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var jobs []func()
	seen := &sync.Map{} // result URL -> struct{}
	stEmail, stPhone := &mentionStats{}, &mentionStats{}

	if e := t.Email; strings.Contains(e, "@") {
		jobs = append(jobs,
			func() { emit(emailMX(ctx, e)) },
			func() { gravatar(ctx, d.HTTP, e, emit) },
			func() { infostealer(ctx, d.HTTP, e, emit) },
			func() { githubByEmail(ctx, d.HTTP, e, emit) })
		m, is := emailMatcher(e), emailTest(e)
		for _, q := range emailQueries(e) {
			jobs = append(jobs, func() { s.mentions(ctx, d.HTTP, "email", q, m, is, seen, stEmail, emit) })
		}
	}
	if t.Phone != "" {
		pi := parsePhoneFor(t)
		m, is := pi.matcher(), phoneTest(pi)
		variants := pi.variants()
		if len(pi.digits) < 7 { // "12345" or "+" cannot be told from a postcode or a price
			variants = nil
			emit(models.Finding{Source: "mention search (phone)", Category: "phone-mention", Status: models.StatusError,
				Details: map[string]string{"error": "the number has fewer than 7 digits, too short to search the web for without matching unrelated pages (postcodes, prices); it was not searched"}})
		}
		for _, v := range variants {
			jobs = append(jobs, func() { s.mentions(ctx, d.HTTP, "phone", `"`+v+`"`, m, is, seen, stPhone, emit) })
		}
	}

	var (
		wg   sync.WaitGroup
		done atomic.Int64
	)
	for _, job := range jobs {
		wg.Add(1)
		err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			job()
			if d.Progress != nil {
				d.Progress(s.Name(), int(done.Add(1)), len(jobs))
			}
		})
		if err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, x := range []struct {
		kind string
		st   *mentionStats
		used bool
	}{{"email", stEmail, strings.Contains(t.Email, "@")}, {"phone", stPhone, t.Phone != ""}} {
		if !x.used {
			continue
		}
		if g, ok := x.st.gap(x.kind); ok {
			emit(g)
		}
		if x.st.verified.Load() == 0 && x.st.searches.Load() > 0 {
			emit(models.Finding{Source: "mention search (" + x.kind + ")", Category: x.kind + "-mention", Status: models.StatusNotFound, Confidence: 0.3,
				Details: map[string]string{"result": "no page the search engines returned contains this " + x.kind + " (" + strconv.FormatInt(x.st.searches.Load(), 10) +
					" searches). Search engines index little of the web and block automated readers, so this is not proof that nothing is published"}})
		}
	}
	return nil
}

// mentions searches for query, fetches each hit, and emits only pages whose
// text really contains the identifier. This is what separates a verified
// public mention from a search engine's guess. What sits next to the identifier
// on the page (names, business, address, profile links, other contact details)
// is attached as leads; see extract.go for the confidence rules.
func (s *Scanner) mentions(ctx context.Context, c *httpx.Client, kind, query string, m matcher, is idTest, seen *sync.Map, st *mentionStats, emit func(models.Finding)) {
	results, engine, err := s.search.Search(ctx, c, query)
	if err != nil {
		if ctx.Err() == nil {
			st.searchErrs.Add(1)
			emit(models.Finding{Source: "mention search: " + query, Category: kind + "-mention",
				Status: models.StatusError, Details: map[string]string{"error": err.Error()}})
		}
		return
	}
	st.searches.Add(1)
	if len(results) > s.cfg.MaxResults {
		results = results[:s.cfg.MaxResults]
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for rank, r := range results {
		if _, dup := seen.LoadOrStore(kind+" "+r.URL, struct{}{}); dup {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if f, ok := s.verifyPage(ctx, c, kind, query, engine, rank, r.URL, r.Title, m, is, st); ok {
				st.verified.Add(1)
				emit(f)
			}
		}()
	}
	wg.Wait()
}

var contactHref = regexp.MustCompile(`(?i)<a\s[^>]*?href=["'](?:mailto|tel):([^"'?]+)[^>]*>`)

// mentionStats counts what the mention searches did, so a run with no verified page can say why.
type mentionStats struct {
	searches, searchErrs, verified atomic.Int64
	mu                             sync.Mutex
	unreadable                     map[string]int // access outcome -> pages
}

func (st *mentionStats) miss(access string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.unreadable == nil {
		st.unreadable = map[string]int{}
	}
	st.unreadable[access]++
}

// gap reports the pages that could not be read (sign-in wall, bot check, blocked...) as one coverage gap, never as silence.
func (st *mentionStats) gap(kind string) (models.Finding, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.unreadable) == 0 {
		return models.Finding{}, false
	}
	var parts []string
	total := 0
	for _, a := range []string{fetch.SignIn, fetch.Challenge, fetch.RateLimited, fetch.Blocked, fetch.Timeout, fetch.Network, fetch.Error, fetch.NotFound, fetch.Unsafe, "not text"} {
		if n := st.unreadable[a]; n > 0 {
			total += n
			parts = append(parts, strconv.Itoa(n)+" "+strings.ReplaceAll(a, "_", " "))
		}
	}
	return models.Finding{Source: "mention pages not read (" + kind + ")", Category: kind + "-mention", Status: models.StatusError,
		Details: map[string]string{"error": strconv.Itoa(total) + " search result pages could not be read, so they were not checked for the " + kind + ": " + strings.Join(parts, ", ") +
			". A page that is behind a sign-in or a bot check is not opened."}}, true
}

// verifyPage reads one result and returns a finding when the page itself contains the identifier.
func (s *Scanner) verifyPage(ctx context.Context, c *httpx.Client, kind, query, engine string, rank int, link, title string, m matcher, is idTest, st *mentionStats) (models.Finding, bool) {
	pr, ok := readPage(ctx, c, link)
	if !ok {
		if ctx.Err() == nil {
			if pr.page.Access == fetch.OK || pr.page.Access == "" {
				st.miss("not text")
			} else {
				st.miss(pr.page.Access)
			}
		}
		return models.Finding{}, false
	}
	lo, hi, conf, found := m.locate(pr.text)
	if !found { // "Email me" / "Call": the identifier is only in the link itself
		pr.text = visibleText(contactHref.ReplaceAllString(pr.raw, " $1 $0"))
		lo, hi, conf, found = m.locate(pr.text)
	}
	if !found {
		return models.Finding{}, false
	}
	a, b := runeStart(pr.text, lo-70), runeStart(pr.text, hi+70)
	d := map[string]string{
		"title": title, "context": strings.TrimSpace(pr.text[a:b]), "query": query,
		"engine": engine, "rank": strconv.Itoa(rank + 1),
		"note": "the " + kind + " is printed on this page. Anything listed below as 'next to it' only appears beside it: a lead, not proof that it belongs to the same person",
	}
	x := extractNear(pr, kind, is, m, lo, hi)
	for k, v := range x.details {
		d[k] = v
	}
	return models.Finding{
		Source: "mention (" + kind + ")", Category: kind + "-mention", URL: link,
		Status: models.StatusFound, Confidence: conf, Details: d, Entities: x.ents,
		Evidence: []models.Evidence{pr.page.Evidence},
	}, true
}
