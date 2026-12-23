// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package company researches an organisation name: likely web domains
// (verified against the live site), Wikipedia/Wikidata entries and the
// GitHub organisation, and hands the discovered domains and e-mail addresses
// to the engine as follow-up leads.
package company

import (
	"unicode"

	"context"
	"golang.org/x/text/unicode/norm"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/probe"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// Scanner is the company module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New builds the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "company" }
func (s *Scanner) Description() string {
	return "organisation: likely websites, Wikipedia/Wikidata, GitHub org, registered networks (PeeringDB)"
}
func (s *Scanner) CanRun(t models.Target) bool { return t.Company != "" }

var legalSuffix = map[string]bool{"inc": true, "llc": true, "ltd": true, "limited": true, "corp": true,
	"corporation": true, "co": true, "company": true, "gmbh": true, "sa": true, "plc": true, "ag": true,
	"bv": true, "srl": true, "pty": true, "llp": true, "lp": true, "the": true, "and": false}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// fold lower-cases and removes accents (Société -> societe), so the typed name and a registry's spelling compare equal.
func fold(s string) string {
	d := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d").Replace(b.String())
}

// compact is fold without any character that is not a letter or digit ("The Coca-Cola Company" -> thecocacolacompany).
func compact(s string) string { return nonAlnum.ReplaceAllString(fold(s), "") }

// nameMatches reports whether a registry or page text contains every token of the typed name. A name whose only token is shorter
// than three characters (H&M, 3M) must be the start of the compact text instead.
func nameMatches(text string, tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	c := compact(text)
	if len(tokens) == 1 && len(tokens[0]) < 3 {
		return strings.HasPrefix(c, tokens[0]) || strings.HasPrefix(strings.TrimPrefix(c, "the"), tokens[0])
	}
	for _, t := range tokens {
		if !strings.Contains(c, t) {
			return false
		}
	}
	return true
}

// slugs returns candidate host labels for a company name.
func slugs(name string) []string {
	var words []string
	for _, w := range strings.Fields(fold(name)) {
		w = nonAlnum.ReplaceAllString(w, "")
		if w != "" && !legalSuffix[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return nil
	}
	out := []string{strings.Join(words, "")}
	if len(words) > 1 {
		out = append(out, strings.Join(words, "-"))
	}
	return out
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	name := t.Company
	type job func()
	var jobs []job

	// Candidate websites are buffered: guessed domains routinely include
	// parked or look-alike sites whose pages merely mention the name, so only
	// the single best match may become a followed lead.
	var (
		cmu   sync.Mutex
		cands []models.Finding
	)
	collect := func(f models.Finding) {
		cmu.Lock()
		cands = append(cands, f)
		cmu.Unlock()
	}
	tokens := nameTokens(name)
	for _, slug := range slugs(name) {
		for _, tld := range tldOrder {
			host := slug + "." + tld
			jobs = append(jobs, func() { candidateSite(ctx, d.HTTP, host, tokens, collect) })
		}
	}
	jobs = append(jobs,
		func() { wikipedia(ctx, d.HTTP, name, emit) },
		func() { wikidata(ctx, d.HTTP, name, emit) },
		func() { gleif(ctx, d.HTTP, name, tokens, emit) },
		func() { networks(ctx, d.HTTP, name, tokens, emit) },
	)
	for _, slug := range slugs(name) {
		jobs = append(jobs, func() { githubOrg(ctx, d.HTTP, slug, emit) })
	}

	var (
		wg   sync.WaitGroup
		done atomic.Int64
	)
	for _, j := range jobs {
		wg.Add(1)
		err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			j()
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
	for _, f := range pickBest(cands, t.Domain) {
		emit(f)
	}
	return nil
}

var tldOrder = []string{"com", "org", "io", "net", "co", "ai", "app", "dev", "eu"}

func tldRank(host string) int {
	for i, t := range tldOrder {
		if strings.HasSuffix(host, "."+t) {
			return i
		}
	}
	return len(tldOrder)
}

// pickBest keeps every candidate in the report but lets at most one verified
// website (the operator's own domain if it is among them, else the most
// "official-looking" TLD) carry a strong, followed domain entity.
func pickBest(cands []models.Finding, known string) []models.Finding {
	isStrong := func(f models.Finding) bool { return len(f.Entities) > 0 && f.Entities[0].Strong }
	best, bestKnown := -1, false
	for i, f := range cands {
		if !isStrong(f) {
			continue
		}
		host := f.Entities[0].Value
		isKnown := known != "" && (host == known || strings.HasSuffix(known, "."+host))
		switch {
		case best < 0:
			best, bestKnown = i, isKnown
		case isKnown && !bestKnown:
			best, bestKnown = i, true
		case isKnown == bestKnown && tldRank(host) < tldRank(cands[best].Entities[0].Value):
			best = i
		}
	}
	for i := range cands {
		if isStrong(cands[i]) && i != best {
			cands[i].Entities[0].Strong = false
			cands[i].Confidence = 0.5
			cands[i].Details["verification"] += "; another candidate domain was preferred — this one may be parked or a look-alike"
		}
	}
	sort.SliceStable(cands, func(a, b int) bool { return cands[a].Source < cands[b].Source })
	return cands
}

func nameTokens(name string) []string {
	var out []string
	for _, w := range strings.Fields(fold(name)) {
		w = nonAlnum.ReplaceAllString(w, "")
		if len(w) >= 3 && !legalSuffix[w] {
			out = append(out, w)
		}
	}
	if len(out) == 0 { // H&M, 3M: no word of three letters; the whole compact name is the token
		var words []string
		for _, w := range strings.Fields(fold(name)) {
			if w = nonAlnum.ReplaceAllString(w, ""); w != "" && !legalSuffix[w] {
				words = append(words, w)
			}
		}
		if c := strings.Join(words, ""); c != "" {
			out = []string{c}
		}
	}
	return out
}

func fnd(source, category, link string, conf float64, d map[string]string, ents ...models.Entity) models.Finding {
	return models.Finding{Source: source, Category: category, URL: link,
		Status: models.StatusFound, Confidence: conf, Details: d, Entities: ents}
}

// candidateSite checks whether a guessed domain exists and really belongs to
// the company (its title/description/site name mentions the name).
func candidateSite(ctx context.Context, c *httpx.Client, host string, tokens []string, emit func(models.Finding)) {
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ips, err := net.DefaultResolver.LookupHost(lctx, host)
	cancel()
	if err != nil || len(ips) == 0 {
		return
	}
	w, err := probe.FetchWeb(ctx, c, host)
	if err != nil {
		return
	}
	hay := w.Meta.Title + " " + w.Meta.Description + " " + w.Meta.OGSiteName
	match := nameMatches(hay, tokens)
	d := map[string]string{"final URL": w.FinalURL, "status": strconv.Itoa(w.Status)}
	util.Put(d, "title", w.Meta.Title)
	util.Put(d, "description", w.Meta.Description)
	conf := 0.3
	if match {
		conf = 0.75
		d["verification"] = "company name appears in the page title/description"
	} else {
		d["verification"] = "domain exists but the page does not mention the company name (could be unrelated)"
	}
	if emails := extract.Emails(w.Body); len(emails) > 0 {
		d["emails on page"] = strings.Join(emails, ", ")
	}
	var ents []models.Entity
	if dom, ok := intel.NormalizeDomain(host); ok {
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom, Strong: match})
	}
	emit(fnd("Possible website: "+host, "website", w.FinalURL, conf, d, ents...))
}

func wikipedia(ctx context.Context, c *httpx.Client, name string, emit func(models.Finding)) {
	var r struct {
		Type        string `json:"type"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Extract     string `json:"extract"`
		ContentURLs struct {
			Desktop struct {
				Page string `json:"page"`
			} `json:"desktop"`
		} `json:"content_urls"`
	}
	title := strings.ReplaceAll(strings.TrimSpace(name), " ", "_")
	if !util.GetJSON(ctx, c, "https://en.wikipedia.org/api/rest_v1/page/summary/"+url.PathEscape(title), &r) ||
		r.Type == "disambiguation" || r.Extract == "" {
		return
	}
	d := map[string]string{}
	util.Put(d, "title", r.Title)
	util.Put(d, "description", r.Description)
	ex := r.Extract
	if len(ex) > 5000 {
		ex = ex[:5000] + "…"
	}
	util.Put(d, "summary", ex)
	emit(fnd("Wikipedia article", "reference", r.ContentURLs.Desktop.Page, 0.6, d))
}

func wikidata(ctx context.Context, c *httpx.Client, name string, emit func(models.Finding)) {
	var r struct {
		Search []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"search"`
	}
	if !util.GetJSON(ctx, c, "https://www.wikidata.org/w/api.php?action=wbsearchentities&language=en&format=json&limit=50&search="+url.QueryEscape(name), &r) ||
		len(r.Search) == 0 {
		return
	}
	var items []string
	for _, s := range r.Search {
		items = append(items, s.Label+" — "+s.Description+" ("+s.ID+")")
	}
	sort.Strings(items)
	emit(fnd("Wikidata entities", "reference", "https://www.wikidata.org/wiki/"+r.Search[0].ID, 0.4,
		map[string]string{"matches": strings.Join(items, " | "), "note": "name matches only; verify it is the same organisation"}))
}

func githubOrg(ctx context.Context, c *httpx.Client, slug string, emit func(models.Finding)) {
	var r struct {
		Login       string `json:"login"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Blog        string `json:"blog"`
		Location    string `json:"location"`
		Email       string `json:"email"`
		Twitter     string `json:"twitter_username"`
		HTMLURL     string `json:"html_url"`
		PublicRepos int    `json:"public_repos"`
		Followers   int    `json:"followers"`
		CreatedAt   string `json:"created_at"`
	}
	if !util.GetJSON(ctx, c, "https://api.github.com/orgs/"+url.PathEscape(slug), &r) || r.Login == "" {
		return
	}
	d := map[string]string{"public repos": strconv.Itoa(r.PublicRepos), "followers": strconv.Itoa(r.Followers)}
	util.Put(d, "name", r.Name)
	util.Put(d, "description", r.Description)
	util.Put(d, "website", r.Blog)
	util.Put(d, "location", r.Location)
	util.Put(d, "public email", r.Email)
	util.Put(d, "twitter", r.Twitter)
	util.Put(d, "created", r.CreatedAt)
	var ents []models.Entity
	if dom, ok := intel.NormalizeDomain(r.Blog); ok {
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom, Strong: true})
	}
	if strings.Contains(r.Email, "@") {
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: strings.ToLower(r.Email), Strong: true})
	}
	emit(fnd("GitHub organisation", "profile", r.HTMLURL, 0.6, d, ents...))
}
