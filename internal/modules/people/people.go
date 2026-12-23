// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package people finds *candidate profiles* of a person and returns them as
// structured Records for identity resolution: LinkedIn's public profile view,
// ORCID, Wikidata, OpenAlex, GitHub, personal CV documents.
//
// A name is ambiguous. Nothing here decides which "Jane Roe" the operator
// means: every candidate is returned as its own record, and the identity
// package keeps different people apart and ranks them against what the
// operator supplied (location, employer, e-mail, …).
package people

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/dorks"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// Config tunes the module.
type Config struct {
	Searcher *dorks.Searcher // shared scraper, used by the CV finder; optional
	Browser  bool            // fall back to the local headless browser when LinkedIn refuses the HTTP client
}

// Scanner is the people module.
type Scanner struct{ cfg Config }

var _ scanner.Scanner = (*Scanner)(nil)

// New builds the module.
func New(cfg Config) *Scanner { return &Scanner{cfg: cfg} }

func (s *Scanner) Name() string { return "people" }
func (s *Scanner) Description() string {
	return "candidate profiles for a name: LinkedIn public view, ORCID, Wikidata, OpenAlex, GitHub, CVs"
}

func hasLinkedIn(t models.Target) bool {
	for _, l := range t.Links {
		if strings.Contains(strings.ToLower(l), "linkedin.com/") {
			return true
		}
	}
	return false
}

func (s *Scanner) CanRun(t models.Target) bool {
	return len(strings.Fields(t.FullName)) >= 2 || hasLinkedIn(t) || strings.TrimSpace(t.Username) != "" || len(t.Links) > 0 || strings.TrimSpace(t.Notes) != ""
}

type job struct {
	name string
	run  func(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding))
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	jobs := []job{
		{"linkedin", func(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
			linkedIn(ctx, c, t, emit, s.cfg.Browser)
		}},
		{"orcid", orcid},
		{"wikidata", wikidata},
		{"openalex", openAlex},
		{"dblp", dblp},
		{"openlibrary", openLibrary},
		{"semanticscholar", semanticScholar},
		{"zenodo", zenodo},
		{"github", githubPeople},
		{"notes", pastedProfile},
		{"crossref", crossref},
		{"wikipedia", wikipediaPerson},
		{"archiveorg", archiveOrg},
		{"arxiv", arxiv},
		{"europepmc", europePMC},
		{"inspire", inspire},
		{"frcompanies", franceCompanies},
		{"musicbrainz", musicBrainz},
		{"bluesky", blueskySearch},
		{"mastodon", mastodonSearch},
		{"stackoverflow", stackExchange},
		{"huggingface", huggingFace},
		{"webfinger", webfinger},
		{"archive", archived},
	}
	if s.cfg.Searcher != nil {
		search := s.cfg.Searcher
		jobs = append(jobs, job{"cv", func(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
			cvFinder(ctx, c, search, t, emit)
		}})
	}
	// Other spellings of the name (Mohamed / Muhammad, Arabic / Latin) get the
	// registry lookups too; identity resolution knows they are the same name.
	type run struct {
		job
		t models.Target
	}
	var runs []run
	for _, j := range jobs {
		runs = append(runs, run{j, t})
	}
	for _, v := range identity.SearchVariants(t.FullName, 3) {
		tv := t
		tv.FullName = v
		for _, j := range jobs {
			switch j.name {
			case "orcid", "wikidata", "openalex", "crossref", "wikipedia", "stackoverflow", "huggingface", "bluesky", "mastodon", "arxiv", "europepmc", "inspire", "frcompanies", "musicbrainz":
				runs = append(runs, run{j, tv})
			}
		}
	}
	var (
		wg   sync.WaitGroup
		done atomic.Int64
	)
	typed := t.FullName
	gaps := &gapSet{m: map[string]string{}}
	out := &gate{emit: emit, typed: typed, seen: map[string]bool{}}
	for _, r := range runs {
		wg.Add(1)
		j, t := r.job, r.t
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			jc := context.WithValue(ctx, jobKey{}, &jobInfo{name: j.name, gaps: gaps})
			via := ""
			if t.FullName != typed {
				via = t.FullName
			}
			j.run(jc, d.HTTP, t, func(f models.Finding) { out.send(f, via) })
			if d.Progress != nil {
				d.Progress(s.Name(), int(done.Add(1)), len(runs))
			}
		}); err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	// A refused or rate-limited service must not read as "nothing found".
	if ctx.Err() == nil {
		for _, name := range gaps.names() {
			emit(errFinding("People search: "+name, gaps.m[name]))
		}
	}
	return ctx.Err()
}

type jobKey struct{}

type jobInfo struct {
	name string
	gaps *gapSet
}

// gapSet remembers, per service, that a name search was refused, rate limited or unreachable.
type gapSet struct {
	mu sync.Mutex
	m  map[string]string
}

func (g *gapSet) add(name, msg string) {
	g.mu.Lock()
	if _, ok := g.m[name]; !ok {
		g.m[name] = msg
	}
	g.mu.Unlock()
}

func (g *gapSet) names() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for k := range g.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// noteGap records a refusal for the running job (no-op outside Scan).
func noteGap(ctx context.Context, status int, err error) {
	ji, _ := ctx.Value(jobKey{}).(*jobInfo)
	if ji == nil || ctx.Err() != nil {
		return
	}
	switch {
	case err != nil:
		ji.gaps.add(ji.name, "the service could not be reached, so this name was not searched there")
	case status == 403 || status == 429 || status >= 500:
		ji.gaps.add(ji.name, "HTTP "+strconv.Itoa(status)+": refused or rate limited, so this name was not (fully) searched there")
	}
}

// gate is the one place every people finding passes: one finding per source and address, and a result found only through
// another spelling is graded against the name the operator typed, not against the spelling that was searched.
type gate struct {
	emit  func(models.Finding)
	typed string
	mu    sync.Mutex
	seen  map[string]bool
}

func (g *gate) send(f models.Finding, via string) {
	if f.Record != nil && f.URL != "" {
		k := f.Source + "|" + strings.ToLower(f.URL)
		g.mu.Lock()
		dup := g.seen[k]
		g.seen[k] = true
		g.mu.Unlock()
		if dup {
			return
		}
	}
	if via != "" && f.Record != nil && g.typed != "" && identity.MatchNames(g.typed, f.Record.Name) != identity.NameStrong {
		d := make(map[string]string, len(f.Details)+2)
		for k, v := range f.Details {
			d[k] = v
		}
		d["found by"] = "another spelling: " + via
		d["name match"] = "similar spelling only; may be a different person"
		f.Details = d
		if f.Confidence > 0.3 {
			f.Confidence = 0.3
		}
		ents := append([]models.Entity(nil), f.Entities...)
		for i := range ents {
			ents[i].Strong = false
		}
		f.Entities = ents
	}
	g.emit(f)
}

// ------------------------------------------------------------------ helpers

func getJSON(ctx context.Context, c *httpx.Client, u string, hdr map[string]string, out any) bool {
	if hdr == nil {
		hdr = map[string]string{}
	}
	if hdr["Accept"] == "" {
		hdr["Accept"] = "application/json"
	}
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 25 * time.Second, Headers: hdr})
	if err != nil {
		noteGap(ctx, 0, err)
		return false
	}
	if resp.StatusCode != 200 {
		noteGap(ctx, resp.StatusCode, nil)
		return false
	}
	return json.Unmarshal(resp.Body, out) == nil
}

func esc(s string) string { return url.QueryEscape(s) }

func nameMatches(a, b string) bool { return identity.MatchNames(a, b) == identity.NameStrong }

// trusted reports whether a candidate record already agrees with what the
// operator supplied strongly enough that its leads (e-mail, website, handles)
// may be followed automatically. Everything else is shown but not followed
// until identity resolution picks that person.
func trusted(rec models.Record, t models.Target) bool {
	if t.FullName != "" && identity.MatchNames(t.FullName, rec.Name) != identity.NameStrong {
		return false
	}
	res := identity.Resolve([]identity.Input{{Rec: rec}}, identity.FromTarget(t))
	if len(res.Identities) == 0 {
		return false
	}
	m := res.Identities[0].Matched
	for _, k := range m {
		if k != "name" && k != "name (partial)" {
			return true
		}
	}
	return false
}

// finding turns a Record into a finding with a readable detail summary, and
// entities for its contact points (strong only when the record is trusted).
func finding(source, category string, conf float64, rec models.Record, t models.Target) models.Finding {
	d := map[string]string{}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			d[k] = v
		}
	}
	set("name", rec.Name)
	set("headline", rec.Headline)
	set("current roles", strings.Join(rec.Roles, "; "))
	set("employers", strings.Join(rec.Employers, "; "))
	set("location", rec.Location)
	set("education", strings.Join(rec.Education, "; "))
	set("interests", strings.Join(rec.Interests, ", "))
	set("emails", strings.Join(rec.Emails, ", "))
	set("phones", strings.Join(rec.Phones, ", "))
	set("websites", strings.Join(rec.Websites, ", "))
	set("about", util.Clip(rec.Bio, 400))
	set("avatar", rec.Photo)
	for k, v := range rec.IDs {
		set(k+" id", v)
	}
	var ents []models.Entity
	strong := trusted(rec, t)
	for _, e := range rec.Emails {
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: e, Strong: strong})
	}
	for _, p := range rec.Phones {
		ents = append(ents, models.Entity{Type: models.EntPhone, Value: p})
	}
	for _, w := range rec.Websites {
		if dom := domainOf(w); dom != "" {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom, Strong: strong})
		}
	}
	if rec.Name != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: rec.Name})
	}
	if rec.Location != "" {
		ents = append(ents, models.Entity{Type: models.EntLocation, Value: rec.Location})
	}
	for _, e := range rec.Employers {
		ents = append(ents, models.Entity{Type: models.EntOrg, Value: e})
	}
	r := rec
	return models.Finding{Source: source, Category: category, URL: rec.URL, Status: models.StatusFound,
		Confidence: conf, Details: d, Entities: ents, Record: &r}
}

func domainOf(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch h {
	case "", "twitter.com", "x.com", "github.com", "linkedin.com", "facebook.com", "instagram.com", "youtube.com", "medium.com", "gitlab.com", "orcid.org", "scholar.google.com", "researchgate.net":
		return ""
	}
	if !strings.Contains(h, ".") {
		return ""
	}
	return h
}

func errFinding(source string, msg string) models.Finding {
	return models.Finding{Source: source, Category: "identity", Status: models.StatusError, Details: map[string]string{"error": msg}}
}
