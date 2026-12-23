// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package engine is the core controller. It enriches the operator's inputs,
// picks which registered modules apply, runs them concurrently on a shared
// worker pool, aggregates their findings into a Report, and then follows the
// strongest new leads (emails, domains, IPs, usernames) in a second pass.
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sudosoc/argus/internal/dossier"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/insights"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/leads"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/tlsdiag"
)

const (
	ToolName = "SUDOSOC ARGUS"
	Version  = "0.3.0"
)

// Commit and BuildDate are set at build time (-ldflags "-X ...engine.Commit=abc123").
var (
	Commit    = ""
	BuildDate = ""
)

var (
	ErrNoInput      = errors.New("no input supplied: provide at least one of name, username, email, phone, domain, IP or company")
	ErrNothingToRun = errors.New("no module is applicable to the supplied inputs")
)

// pivotModules says which modules investigate a newly discovered entity type.
// Pivoting is deliberately narrow: it deepens what was found rather than
// re-running every module on every lead.
var pivotModules = map[string][]string{
	models.EntEmail:    {"footprint"},
	models.EntDomain:   {"domain"},
	models.EntIP:       {"ip"},
	models.EntUsername: {"social", "profiles"},
}

// Config controls an engine run.
type Config struct {
	Workers        int           // concurrent tasks in the shared pool (default 200)
	QueueSize      int           // pending-task buffer (default 4*Workers)
	Modules        []string      // restrict to these module names; empty = all applicable
	NameModules    []string      // collectors the operator ticked to search a name the run finds (plan.NamePivotModules only); added to what Modules allows
	DeriveFromName bool          // derive candidate usernames from the full name
	MaxAliases     int           // cap on derived usernames (default 6)
	KeepAll        bool          // retain not_found/error findings in the report
	Pivot          bool          // follow strong discovered entities
	Proxied        bool          // requests go through a proxy: stages that would dial directly (the certificate diagnosis) are skipped
	NoArchive      bool          // send nothing to the Internet Archive from the engine (the archive history stage)
	MaxPivots      int           // cap on followed entities over the whole run (default 10)
	PivotDepth     int           // how many rounds of following (default 2: input -> lead -> lead of the lead)
	Adaptive       bool          // keep following past PivotDepth while a round still produces new confirmed entities, up to MaxDepth
	MaxDepth       int           // ceiling for adaptive rounds (default 5)
	TimeBudget     time.Duration // time allowed for the following rounds (0 = none); the first pass is never cut short by it
	ApproveLeads   bool          // an unconfirmed lead is offered for approval instead of followed
	EarlyPivots    bool          // follow e-mails, domains and IPs the person stated as soon as they appear, while the first pass still runs (early.go)
	EarlyEnrich    bool          // start reading the accounts the first pass finds as soon as they are found, while slower collectors still run (earlyenrich.go)
	HistoryPath    string        // where earlier readings of each public profile are kept, to say what changed; empty keeps no history
}

// ModuleLive is the live state of one collector in the current run.
type ModuleLive struct {
	Name    string    `json:"name"`  // includes " ↳ via" for pivot runs
	State   string    `json:"state"` // running | done | failed
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
	Checked int       `json:"checked"`
	Found   int       `json:"found"`
	Errors  int       `json:"errors"`
	// Now is what the collector last looked at (the source of its latest result).
	Now   string    `json:"now,omitempty"`
	NowAt time.Time `json:"now_at,omitempty"`
	// Phase is the stage of a collector that works in stages ("scan", "retry", "finish"), PhaseN how many units it holds and PhaseUntil when
	// a stage with a time limit ends.
	Phase      string    `json:"phase,omitempty"`
	PhaseN     int       `json:"phase_n,omitempty"`
	PhaseUntil time.Time `json:"phase_until,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// Enricher runs after the first pass (and the pivots) and may add findings built from what the pass found: for example
// reading the profile page of every account a username scan discovered. It runs only when the module it belongs to was part
// of the run, so the plan the operator confirmed still decides what is collected.
type Enricher struct {
	Module string // the module this belongs to; it runs only if that module ran
	// AnyOf, when set, makes the enricher run when any of these modules ran, in place of Module (which still names it).
	AnyOf []string
	Run   func(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding))

	// Jobs and Read, when both are set, split the work into independent reads (one per account) and Run is not used: Jobs picks
	// the reads from the case, always the same reads for the same case, and Read does one of them. That lets the engine start a
	// read while the first pass is still running (Config.EarlyEnrich, earlyenrich.go), and still do exactly the reads Jobs picks
	// from the finished case. Read must depend only on its job, never on the rest of the case.
	Jobs func(rep *models.Report) []EnrichJob
	Read func(ctx context.Context, c *httpx.Client, job EnrichJob) []models.Finding
	// Parallel is how many reads run at once (default 6).
	Parallel int
	// EarlyLimit is the most reads started during the first pass (default 200); set it to the enricher's own limit.
	EarlyLimit int
	// Late runs the enricher after the people are resolved (Report.Identities is set) instead of after the first pass, so it can
	// read the pages of the best-matching person only. Its findings come after identity resolution and must not carry a Record:
	// they are dated facts about the person, never the person's current values. Only Run is used.
	Late bool
}

// EnrichJob is one independent read of an enricher.
type EnrichJob struct {
	Key  string // the same key always means the same read
	Data any    // what Read needs to do it
}

// split reports whether the enricher is made of independent reads.
func (en Enricher) split() bool { return en.Jobs != nil && en.Read != nil }

func (en Enricher) parallel() int {
	if en.Parallel > 0 {
		return en.Parallel
	}
	return 6
}

// readJob does one read and stamps its findings with the time they were read.
func (e *Engine) readJob(ctx context.Context, en Enricher, job EnrichJob) (out []models.Finding) {
	defer func() { // an enricher parses pages strangers wrote: one bad page must not end the process
		if r := recover(); r != nil {
			out = []models.Finding{{Source: en.Module, Status: models.StatusError, Timestamp: time.Now().UTC(), Details: map[string]string{"error": fmt.Sprintf("panic: %v", r)}}}
		}
	}()
	out = en.Read(ctx, e.http, job)
	now := time.Now().UTC()
	for i := range out {
		if out[i].Timestamp.IsZero() {
			out[i].Timestamp = now
		}
	}
	return out
}

// Engine wires scanners, the HTTP client and the worker pool together.
type Engine struct {
	cfg         Config
	http        *httpx.Client
	tlsDiagnose func(context.Context, string) tlsdiag.Result // nil: tlsdiag.Diagnose; set by tests
	scanners    []scanner.Scanner
	enrichers   []Enricher

	// Optional live hooks, called from internal goroutines (must be
	// concurrency-safe). Set before Run.
	OnFinding  func(models.Finding)
	OnProgress func(module string, done, total int)
	// OnModule reports what each collector is doing right now: it is called when a
	// collector starts, whenever it checks something, and when it ends. It may be
	// called from many goroutines at once and must be cheap.
	OnModule func(ModuleLive)
	// Journal, when set, receives every kept finding as it arrives so a crash keeps them (journal.go). Set before Run.
	Journal *Journal

	// Meta is copied into Report.Settings (set by the application so reports
	// record how they were produced).
	Meta map[string]string
}

// New creates an engine around an already-configured HTTP client.
func New(cfg Config, c *httpx.Client) *Engine {
	if cfg.Workers <= 0 {
		cfg.Workers = 200
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = cfg.Workers * 4
	}
	if cfg.MaxAliases <= 0 {
		cfg.MaxAliases = 6
	}
	if cfg.MaxPivots <= 0 {
		cfg.MaxPivots = 10
	}
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = 5
	}
	if cfg.PivotDepth <= 0 {
		cfg.PivotDepth = 2
	}
	return &Engine{cfg: cfg, http: c}
}

// Register adds a module. Call before Run.
func (e *Engine) Register(s scanner.Scanner) { e.scanners = append(e.scanners, s) }

// AddEnricher registers a post-pass enricher.
func (e *Engine) AddEnricher(en Enricher) { e.enrichers = append(e.enrichers, en) }

// enrichStage runs the enrichers whose module ran and records each as a module run, so it shows in coverage. Reads an early
// enricher already started during the first pass are taken from it instead of being done again (earlyenrich.go).
func (e *Engine) enrichStage(ctx context.Context, rep *models.Report, early *earlyEnricher) {
	defer early.close()
	for _, en := range e.enrichers {
		if !en.Late {
			e.runEnricher(ctx, rep, en, early)
		}
	}
}

// lateEnrichStage runs the Late enrichers once the people are resolved, then gives the pages they read evidence ids.
func (e *Engine) lateEnrichStage(ctx context.Context, rep *models.Report) {
	n := len(rep.Findings)
	for _, en := range e.enrichers {
		if en.Late {
			e.runEnricher(ctx, rep, en, nil)
		}
	}
	if len(rep.Findings) > n {
		// Posts copied now (the found accounts' feeds) join the case like the first pass's: what was copied from each account,
		// the items themselves once each, and the pictures and links they name.
		for _, f := range rep.Findings[n:] {
			if f.PostSource != nil {
				rep.PostSources = append(rep.PostSources, *f.PostSource)
			}
		}
		collectPosts(rep)
		rep.Entities = collectEntities(rep)
		e.evidenceStage(rep) // the earlier findings keep their ids: evidence is renumbered in the same order
	}
}

// enricherRan reports whether the module an enricher belongs to ran in the first pass.
func enricherRan(rep *models.Report, en Enricher) bool {
	after := en.AnyOf
	if len(after) == 0 {
		after = []string{en.Module}
	}
	for _, m := range rep.Modules {
		if m.Via == "" && slices.Contains(after, m.Name) {
			return true
		}
	}
	return false
}

// runEnricher runs one enricher whose module ran and records it as a module run.
func (e *Engine) runEnricher(ctx context.Context, rep *models.Report, en Enricher, early *earlyEnricher) {
	if !enricherRan(rep, en) || ctx.Err() != nil {
		return
	}
	start := time.Now()
	var mu sync.Mutex
	run := models.ModuleRun{Name: en.Module + " (enrich)", StartedAt: start.UTC()}
	var kept []models.Finding
	if e.OnModule != nil {
		e.OnModule(ModuleLive{Name: run.Name, State: "running", Started: start.UTC()})
	}
	emit := func(f models.Finding) {
		f.Module = en.Module
		if f.Timestamp.IsZero() {
			f.Timestamp = time.Now().UTC()
		}
		mu.Lock()
		defer mu.Unlock()
		run.Checked++
		switch f.Status {
		case models.StatusFound:
			run.Found++
		case models.StatusError:
			run.Errors++
		}
		if f.Status == models.StatusFound || f.Status == models.StatusUncertain {
			addImageEntities(&f)
			for k := range f.Entities {
				f.Entities[k].Source = en.Module + ": " + f.Source
			}
			kept = append(kept, f)
			if e.OnFinding != nil {
				e.OnFinding(f)
			}
		}
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				run.Error = fmt.Sprintf("panic: %v\n%s", r, debug.Stack())
			}
		}()
		if en.split() && !en.Late {
			run.Early = e.runJobs(ctx, en, rep, early, emit)
			if run.Early > 0 {
				noteEarlyEnrich(rep, en.Module, run.Early, run.Checked)
			}
		} else {
			en.Run(ctx, e.http, rep, emit)
		}
	}()
	run.DurationMS = time.Since(start).Milliseconds()
	rep.Modules = append(rep.Modules, run)
	rep.Findings = append(rep.Findings, kept...)
	if e.OnModule != nil {
		e.OnModule(ModuleLive{Name: run.Name, State: "done", Started: start.UTC(), Ended: time.Now().UTC(), Checked: run.Checked, Found: run.Found, Errors: run.Errors})
	}
}

// Scanners lists registered modules (for -list-modules).
func (e *Engine) Scanners() []scanner.Scanner { return e.scanners }

// Plan returns the modules that will run for t, plus a human-readable list of
// those skipped and why.
func (e *Engine) Plan(t models.Target) (run []scanner.Scanner, skipped []string, err error) {
	return e.plan(t, e.cfg.Modules)
}

// optIn is implemented by collectors that run only when named, because they copy content rather than look something up.
type optInner interface{ OptIn() bool }

func optIn(s scanner.Scanner) bool {
	o, ok := s.(optInner)
	return ok && o.OptIn()
}

func (e *Engine) plan(t models.Target, only []string) (run []scanner.Scanner, skipped []string, err error) {
	want := map[string]bool{}
	for _, m := range only {
		want[strings.ToLower(strings.TrimSpace(m))] = true
	}
	known := map[string]bool{}
	for _, s := range e.scanners {
		known[s.Name()] = true
	}
	for m := range want {
		if m != "" && !known[m] {
			return nil, nil, fmt.Errorf("unknown module %q", m)
		}
	}
	for _, s := range e.scanners {
		switch {
		case len(want) > 0 && !want[s.Name()]:
			skipped = append(skipped, s.Name()+": not selected")
		case len(want) == 0 && optIn(s):
			skipped = append(skipped, s.Name()+": opt-in (off unless you name it)")
		case !s.CanRun(t):
			skipped = append(skipped, s.Name()+": required input not provided")
		default:
			run = append(run, s)
		}
	}
	return run, skipped, nil
}

func statusRank(s models.Status) int {
	switch s {
	case models.StatusFound:
		return 0
	case models.StatusUncertain:
		return 1
	case models.StatusNotFound:
		return 2
	default:
		return 3
	}
}

type counts struct{ checked, found, errors int }

// Run executes the plan for t, then (if enabled) follows the strongest new
// leads once. If ctx is cancelled mid-run the partial report is still returned
// with Interrupted set.
func (e *Engine) Run(ctx context.Context, t models.Target) (*models.Report, error) {
	if t.IsEmpty() {
		return nil, ErrNoInput
	}
	if err := Enrich(&t, e.cfg.DeriveFromName, e.cfg.MaxAliases); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}
	mods, skipped, err := e.Plan(t)
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 {
		return nil, ErrNothingToRun
	}

	rep := &models.Report{
		Tool: ToolName, Version: Version, Target: t,
		StartedAt: time.Now().UTC(), Skipped: skipped,
	}
	early := e.newEarlyFollower(ctx, rep.Target)
	enrichEarly := e.newEarlyEnricher(ctx, mods)
	if enrichEarly != nil {
		enrichEarly.target = rep.Target
	}
	var hooks runHooks
	if early != nil {
		hooks.done = early.watch
	}
	if enrichEarly != nil {
		hooks.kept = enrichEarly.seen
	}
	e.runTargetHooked(ctx, t, mods, "", rep, hooks)
	enrichEarly.stop() // the first pass is over: from here the enrich stage decides what is read
	rep.Phases = append(rep.Phases, models.Phase{Name: PhaseFirstPass, Start: rep.StartedAt, End: time.Now().UTC()})

	var leadsSeen map[string]bool // the leads the rounds decided about; nil when nothing was followed
	if e.cfg.Pivot && weakSeed(t) {
		// A short or common username alone says almost nothing about who is meant: following what its accounts declare
		// would chase other people's e-mails, sites and handles. The leads stay in the report; they are just not followed.
		rep.Skipped = append(rep.Skipped, "pivot: not followed, the only input is a short or common username (add a name, e-mail or link to enable following)")
	} else if e.cfg.Pivot {
		seen := seedSeen(rep.Target)
		heldBack := map[string]bool{}
		flushHeld := func() {
			if len(heldBack) > 0 {
				var l []string
				for k := range heldBack {
					l = append(l, k)
				}
				sort.Strings(l)
				if len(l) > 8 {
					l = append(l[:8], fmt.Sprintf("and %d more", len(l)-8))
				}
				rep.Skipped = append(rep.Skipped, "pivot: offered, not followed (several people plausibly match, or the lead belongs to another candidate; choose a person or add details, then run it): "+strings.Join(l, ", "))
			}
		}
		budget := e.cfg.MaxPivots
		maxRounds, mode := e.cfg.PivotDepth, "fixed"
		if e.cfg.Adaptive {
			maxRounds, mode = max(e.cfg.MaxDepth, e.cfg.PivotDepth), "adaptive"
		}
		disc := &models.Discovery{Mode: mode, MaxDepth: maxRounds}
		rep.Discovery = disc
		if early != nil {
			budget -= early.merge(rep, disc, seen) // leads followed while the first pass ran (round 0); before the clock below starts
		}
		pctx := ctx
		if e.cfg.TimeBudget > 0 {
			var cancelB context.CancelFunc
			pctx, cancelB = context.WithTimeout(ctx, e.cfg.TimeBudget)
			defer cancelB()
			disc.Budget = e.cfg.TimeBudget.String()
		}
		known := entityKeys(rep)
		namesUsed, derivedUsed := 0, 0
		weakLogged := map[string]bool{}
		// A step belongs to the round that follows it. A look at the leads that follows nothing is not a round: its steps are filed
		// under the last round that did, so Rounds and the step numbers always agree (0 = right after the first pass).
		var pending []models.DiscoveryStep
		flush := func(followed bool) {
			r := disc.Rounds
			if followed {
				disc.Rounds++
				r = disc.Rounds
			}
			for _, st := range pending {
				st.Round = r
				disc.Steps = append(disc.Steps, st)
			}
			pending = nil
		}
		stop := func(why string) {
			disc.Stopped = why
			pending = append(pending, models.DiscoveryStep{Action: "stopped", Reason: why, At: time.Now().UTC()})
			flush(false)
		}
		heldOnce := map[string]bool{}
		hold := func(typ, val, src, trust, why string) {
			if k := typ + ":" + strings.ToLower(val); heldOnce[k] {
				return // already logged and offered in an earlier look
			} else {
				heldOnce[k] = true
			}
			disc.Held++
			pending = append(pending, models.DiscoveryStep{Action: "held", Type: typ, Value: val, Source: src, Trust: trust, Reason: why, At: time.Now().UTC()})
		}
		for depth := 0; depth < maxRounds; depth++ {
			if budget <= 0 {
				stop("the limit on followed leads was reached")
				break
			}
			if ctx.Err() != nil {
				stop("the run was cancelled")
				break
			}
			if pctx.Err() != nil {
				stop("the time budget for discovery ran out")
				break
			}
			ps, held, skipped, weak := e.pivots(rep, seen, e.pivotFilter(rep))
			// Only a lead that will really be followed takes room: one whose collector was not chosen is offered and costs nothing.
			room := budget
			for _, p := range ps {
				if (len(e.cfg.Modules) == 0 || len(intersect(p.modules, e.cfg.Modules)) > 0) && !(e.cfg.ApproveLeads && p.lead != "") {
					room--
				}
			}
			extra, heldNames := e.extraPivots(rep, seen, room, &namesUsed, &derivedUsed)
			ps = append(ps, extra...)
			for _, hn := range heldNames {
				heldBack[hn.typ+":"+hn.val] = true
				addOffer(rep, models.Offer{Type: hn.typ, Value: hn.val, Collector: strings.Join(plan.NamePivotModules, ", "), Source: hn.source, Why: hn.why})
				hold(hn.typ, hn.val, hn.source, hn.trust, hn.why+"; offered for your approval")
			}
			for _, sk := range skipped {
				disc.Skipped++
				pending = append(pending, models.DiscoveryStep{Action: "skipped", Type: sk.ent.Type, Value: sk.ent.Value, Source: sk.ent.Source, Trust: trustGenerated, Reason: sk.why, At: time.Now().UTC()})
			}
			for _, h := range held {
				heldBack[h.Type+":"+h.Value] = true
				why := "several people plausibly match, or it belongs to another candidate"
				if m := pivotModules[h.Type]; len(m) > 0 {
					addOffer(rep, models.Offer{Type: h.Type, Value: h.Value, Collector: strings.Join(m, ", "), Source: h.Source, Why: why})
				}
				hold(h.Type, h.Value, h.Source, trustLead, why+"; offered for your approval")
			}
			for _, w := range weak {
				k := w.ent.Type + ":" + w.ent.Value
				if weakLogged[k] {
					continue
				}
				weakLogged[k] = true
				if len(weakLogged) > maxWeakOffers {
					continue
				}
				addOffer(rep, models.Offer{Type: w.ent.Type, Value: w.ent.Value, Collector: strings.Join(pivotModules[w.ent.Type], ", "), Source: w.ent.Source, Why: w.why})
				hold(w.ent.Type, w.ent.Value, w.ent.Source, trustWeak, w.why)
			}
			if len(ps) == 0 {
				if len(held) == 0 && len(weak) == 0 && disc.Skipped == 0 || depth == 0 && len(held) == 0 {
					stop("no new confirmed lead to follow")
				} else {
					stop("nothing left that ARGUS may follow without your approval")
				}
				break
			}
			roundNew, roundFound, roundFollowed := 0, 0, 0
			roundStart := time.Now().UTC()
			for _, p := range ps {
				typ, val, _ := strings.Cut(p.via, ":")
				if pctx.Err() != nil {
					why := "found, but the run ended before it was followed"
					addOffer(rep, models.Offer{Type: typ, Value: val, Why: why, Collector: strings.Join(p.modules, ", "), Source: p.source})
					hold(typ, val, p.source, p.trust, why)
					continue
				}
				allowed := p.modules
				if len(e.cfg.Modules) > 0 && p.kind != "name" { // honour an explicit -modules restriction (a name's collectors were already chosen in nameModules)
					allowed = intersect(p.modules, e.cfg.Modules)
				}
				if len(allowed) == 0 {
					// The collector that follows this lead was not chosen: say so, and let the operator follow it with one click.
					why := "the collector that follows it (" + strings.Join(p.modules, ", ") + ") was not chosen for this question"
					if p.lead != "" {
						why = p.lead + "; " + why
					}
					addOffer(rep, models.Offer{Type: typ, Value: val, Why: why, Collector: strings.Join(p.modules, ", "), Source: p.source})
					hold(typ, val, p.source, p.trust, why)
					continue
				}
				if e.cfg.ApproveLeads && p.lead != "" && p.kind != "derived" { // a derived handle is checked and marked, so it needs no approval
					why := p.lead + "; it waits for your approval"
					addOffer(rep, models.Offer{Type: typ, Value: val, Why: why, Collector: strings.Join(allowed, ", "), Source: p.source})
					hold(typ, val, p.source, p.trust, why)
					continue
				}
				if budget <= 0 {
					why := "the limit on followed leads was reached before it"
					addOffer(rep, models.Offer{Type: typ, Value: val, Why: why, Collector: strings.Join(allowed, ", "), Source: p.source})
					hold(typ, val, p.source, p.trust, why)
					continue
				}
				pm, _, perr := e.plan(p.target, allowed)
				if perr != nil || len(pm) == 0 {
					continue
				}
				budget--
				dropOffer(rep, typ, val)
				delete(heldBack, typ+":"+val)
				from := len(rep.Findings)
				followedAt := time.Now().UTC()
				e.runTarget(pctx, p.target, pm, p.via, rep)
				found := 0
				for i := from; i < len(rep.Findings); i++ {
					if rep.Findings[i].Via == p.via && rep.Findings[i].Status == models.StatusFound {
						found++
					}
				}
				if p.lead != "" {
					markLead(rep, from, p.via, p.lead)
				}
				switch p.kind {
				case "name":
					quarantine(rep, from, p.via, "a search for the name “"+val+"”; not merged into the person by the name alone", 0)
				case "derived":
					quarantine(rep, from, p.via, "derived handle ("+p.why+"); lower confidence, not followed further", derivedConfCap)
					for i := from; i < len(rep.Findings); i++ {
						if rep.Findings[i].Via == p.via {
							rep.Findings[i].Details["confidence class"] = "derived"
						}
					}
				}
				fresh := 0
				for k := range entityKeys(rep) {
					if !known[k] {
						known[k] = true
						fresh++
					}
				}
				disc.Followed++
				disc.NewEntity += fresh
				roundNew += fresh
				roundFound += found
				roundFollowed++
				pending = append(pending, models.DiscoveryStep{Action: "followed", Type: typ, Value: val, Source: p.source, Trust: p.trust, Reason: p.why, Findings: found, Entities: fresh, Context: p.target.Context, At: followedAt})
			}
			flush(roundFollowed > 0)
			if roundFollowed > 0 {
				rep.Phases = append(rep.Phases, models.Phase{Name: PhaseRound, Round: disc.Rounds, Start: roundStart, End: time.Now().UTC()})
			}
			if ctx.Err() != nil {
				stop("the run was cancelled")
				break
			}
			if pctx.Err() != nil {
				stop("the time budget for discovery ran out")
				break
			}
			if roundFollowed == 0 {
				stop("every lead found waits for your approval or cannot be followed with the chosen collectors")
				break
			}
			if depth+1 >= e.cfg.PivotDepth && e.cfg.Adaptive && depth+1 < maxRounds && roundFound == 0 && roundNew == 0 {
				stop("the last round found nothing new, so the depth was not extended")
				break
			}
			if depth+1 == maxRounds {
				stop("the maximum depth was reached")
			}
		}
		flush(false)
		flushHeld()
		leadsSeen = seen
	}

	dedupeSiteFamilies(rep)
	enrichStart := time.Now().UTC()
	e.enrichStage(ctx, rep, enrichEarly)
	if leadsSeen != nil {
		e.offerRest(rep, leadsSeen)
	}
	analysisStart := time.Now().UTC()
	rep.Phases = append(rep.Phases, models.Phase{Name: PhaseEnrich, Start: enrichStart, End: analysisStart})
	rep.Entities = collectEntities(rep)
	collectPosts(rep)
	e.evidenceStage(rep)
	e.photoStage(ctx, rep)
	e.identityStage(rep)
	e.lateEnrichStage(ctx, rep)
	e.attributionStage(rep)
	e.locationStage(ctx, rep)
	if e.cfg.Pivot && !e.cfg.NoArchive {
		e.archiveStage(ctx, rep)
	}
	e.emailPatternStage(rep)
	e.cloneStage(rep)
	e.timelineStage(rep)
	e.accountStage(rep)
	e.correlateStage(rep)
	e.inferStage(rep)
	rep.Entities = collectEntities(rep) // the accounts and links found since the first pass
	rep.ManualLeads = leads.Build(rep.Target)
	e.tlsStage(ctx, rep)
	checks := 0
	for _, m := range rep.Modules {
		checks += m.Checked
	}
	if cov := models.CoverageOf(checks, rep.Failures); cov.Failed > 0 {
		rep.Coverage = &cov
	}
	rep.Wrapped = wrappedSummary(rep)
	rep.Interrupted = ctx.Err() != nil
	rep.FinishedAt = time.Now().UTC()
	rep.Settings = e.settings()
	rep.HostThrottle = hostThrottles(e.http)
	// Insights and dossiers read ManualLeads, Coverage and FinishedAt, so they are built after them.
	rep.Insights = insights.Build(rep)
	rep.Analysis = insights.BuildAnalysis(rep)
	rep.Dossiers = dossier.Build(rep)
	rep.Phases = append(rep.Phases, models.Phase{Name: PhaseAnalysis, Start: analysisStart, End: rep.FinishedAt})

	sort.SliceStable(rep.Findings, func(a, b int) bool {
		fa, fb := rep.Findings[a], rep.Findings[b]
		if ra, rb := statusRank(fa.Status), statusRank(fb.Status); ra != rb {
			return ra < rb
		}
		if fa.Module != fb.Module {
			return fa.Module < fb.Module
		}
		return strings.ToLower(fa.Source) < strings.ToLower(fb.Source)
	})
	rep.Integrity = digest(rep)
	return rep, nil
}

func (e *Engine) settings() map[string]string {
	m := map[string]string{
		"pivot":            strconv.FormatBool(e.cfg.Pivot),
		"pivot_depth":      strconv.Itoa(e.cfg.PivotDepth),
		"max_pivots":       strconv.Itoa(e.cfg.MaxPivots),
		"derive_from_name": strconv.FormatBool(e.cfg.DeriveFromName),
		"workers":          strconv.Itoa(e.cfg.Workers),
	}
	if len(e.cfg.Modules) > 0 {
		m["modules"] = strings.Join(e.cfg.Modules, ",")
	}
	for k, v := range e.Meta {
		m[k] = v
	}
	return m
}

// digest fingerprints the evidence (target, entities, findings) so a stored
// report can be checked for tampering or accidental edits.
func digest(rep *models.Report) *models.Integrity {
	b, _ := json.Marshal(struct {
		Target   models.Target     `json:"target"`
		Entities []models.Entity   `json:"entities"`
		Findings []models.Finding  `json:"findings"`
		Posts    []models.Post     `json:"posts,omitempty"`
		Evidence []models.Evidence `json:"evidence,omitempty"`
	}{rep.Target, rep.Entities, rep.Findings, rep.Posts, rep.Evidence})
	sum := sha256.Sum256(b)
	return &models.Integrity{Algorithm: "sha256", Digest: hex.EncodeToString(sum[:]),
		Findings: len(rep.Findings), Entities: len(rep.Entities)}
}

// runTarget runs mods against one target on a fresh pool and appends the
// results to rep. via is empty for the primary run, or "type:value" for a pivot.
func (e *Engine) runTarget(ctx context.Context, t models.Target, mods []scanner.Scanner, via string, rep *models.Report) {
	e.runTargetHooked(ctx, t, mods, via, rep, runHooks{})
}

// Names of the stages in Report.Phases (the run timeline).
const (
	PhaseFirstPass = "first pass"
	PhaseRound     = "round"
	PhaseEnrich    = "enrich"
	PhaseAnalysis  = "analysis"
)

// moduleDone is the category of the marker a collector sends through the findings channel when its Scan returns: the collector goroutine
// has then handled every finding of that collector, so the watcher sees them all.
const moduleDone = "\x00module done"

// runWatcher is told, on the goroutine that owns the findings, each time a collector of the run has finished: which one, which are still
// running, and what the run kept so far (a copy, safe to keep). It must not block for long: findings wait while it runs.
type runWatcher func(done string, running map[string]bool, soFar []models.Finding)

// runHooks are the optional watchers of one runTarget: done is told when a collector finishes (early following), kept is given
// each finding the run keeps, as it is kept (early enrichment). Both are called on the goroutine that owns the findings and
// must return quickly.
type runHooks struct {
	done runWatcher
	kept func(models.Finding)
}

func (e *Engine) runTargetWatched(ctx context.Context, t models.Target, mods []scanner.Scanner, via string, rep *models.Report, watch runWatcher) {
	e.runTargetHooked(ctx, t, mods, via, rep, runHooks{done: watch})
}

func (e *Engine) runTargetHooked(ctx context.Context, t models.Target, mods []scanner.Scanner, via string, rep *models.Report, hooks runHooks) {
	watch := hooks.done
	wp := pool.New(e.cfg.Workers, e.cfg.QueueSize)

	label := func(name string) string {
		if via == "" {
			return name
		}
		return name + " ↳ " + via
	}
	var progress func(string, int, int)
	if e.OnProgress != nil {
		progress = func(module string, done, total int) { e.OnProgress(label(module), done, total) }
	}
	deps := scanner.Deps{HTTP: e.http, Pool: wp, Progress: progress}

	// Single collector goroutine owns the findings and counters, so no
	// locking is needed on the hot path.
	findings := make(chan models.Finding, 512)
	perModule := map[string]*counts{}
	for _, m := range mods {
		perModule[m.Name()] = &counts{}
	}
	var kept []models.Finding
	var failed []models.Failure
	var toolRuns []models.ToolRun
	var postSources []models.PostSource
	var lostEvidence []models.Evidence // pages read for findings that are not kept (errors, not found): the access results still matter
	var collector sync.WaitGroup
	collector.Add(1)
	go func() {
		defer collector.Done()
		running := map[string]bool{}
		for _, m := range mods {
			running[m.Name()] = true
		}
		for f := range findings {
			if f.Category == moduleDone {
				delete(running, f.Module)
				e.Journal.Done(f.Module, via)
				if watch != nil {
					still := make(map[string]bool, len(running))
					for k := range running {
						still[k] = true
					}
					watch(f.Module, still, append([]models.Finding(nil), kept...))
				}
				continue
			}
			if f.Category == "toolrun" { // raw tool output: stored whole, never counted as a finding
				toolRuns = append(toolRuns, toolRunFrom(f))
				continue
			}
			if positive := f.Status == models.StatusFound || f.Status == models.StatusUncertain; !positive && !e.cfg.KeepAll && len(f.Evidence) > 0 {
				lostEvidence = append(lostEvidence, f.Evidence...)
			}
			if f.PostSource != nil { // what was copied (or why not), kept even when nothing was found
				postSources = append(postSources, *f.PostSource)
			}
			c := perModule[f.Module]
			c.checked++
			switch f.Status {
			case models.StatusFound:
				c.found++
			case models.StatusError:
				c.errors++
				if len(failed) < maxFailures {
					failed = append(failed, models.Failure{Module: f.Module, Source: f.Source, Via: f.Via, URL: f.URL,
						Error: f.Details["error"], Cause: models.CauseOf(f.Details["error"])})
					if l := &failed[len(failed)-1]; l.Cause == models.CauseTLS {
						l.Detail = models.TLSDetail(l.Error)
					}
				}
			}
			positive := f.Status == models.StatusFound || f.Status == models.StatusUncertain
			if positive || e.cfg.KeepAll || f.Details["why not"] != "" { // a collector that says why it found nothing is kept: silence would read as "not tried"
				kept = append(kept, f)
				e.Journal.Kept(f)
				if hooks.kept != nil {
					hooks.kept(f)
				}
			}
			if positive && e.OnFinding != nil {
				e.OnFinding(f)
			}
		}
	}()

	runs := make([]models.ModuleRun, len(mods))
	var wg sync.WaitGroup
	for i, m := range mods {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			var lmu sync.Mutex
			live := ModuleLive{Name: label(m.Name()), State: "running", Started: start.UTC()}
			report := func(mut func(*ModuleLive)) {
				if e.OnModule == nil {
					return
				}
				lmu.Lock()
				if mut != nil {
					mut(&live)
				}
				snap := live
				lmu.Unlock()
				e.OnModule(snap)
			}
			report(nil)
			e.Journal.Start(m.Name(), via)
			var sitesMu sync.Mutex
			var sites []models.SiteTime
			emit := func(f models.Finding) {
				report(func(l *ModuleLive) {
					if f.Category == "toolrun" {
						return
					}
					l.Checked++
					switch f.Status {
					case models.StatusFound:
						l.Found++
					case models.StatusError:
						l.Errors++
					}
					if f.Source != "" {
						l.Now, l.NowAt = f.Source, time.Now().UTC()
					}
				})
				f.Module = m.Name()
				f.Via = via
				if f.Timestamp.IsZero() {
					f.Timestamp = time.Now().UTC()
				}
				if f.Status == models.StatusFound || f.Status == models.StatusUncertain {
					addImageEntities(&f)
				}
				for k := range f.Entities {
					f.Entities[k].Source = m.Name() + ": " + f.Source
				}
				findings <- f // never dropped, also after Stop: the collector below reads until the channel is closed
			}
			var scanErr error
			func() {
				defer func() {
					if r := recover(); r != nil {
						scanErr = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
					}
				}()
				md := deps
				md.Phase = func(phase string, n int, until time.Time) {
					report(func(l *ModuleLive) { l.Phase, l.PhaseN, l.PhaseUntil = phase, n, until })
				}
				md.Pool = wp.Lane() // this collector's own queue: a collector with thousands of tasks does not keep the others waiting
				md.Timing = func(st models.SiteTime) {
					sitesMu.Lock()
					sites = append(sites, st)
					sitesMu.Unlock()
				}
				scanErr = m.Scan(ctx, t, md, emit)
			}()
			if watch != nil || e.Journal != nil { // after every finding of this collector, so the watcher sees them all
				findings <- models.Finding{Module: m.Name(), Category: moduleDone}
			}
			runs[i] = models.ModuleRun{Name: m.Name(), Via: via, DurationMS: time.Since(start).Milliseconds(), StartedAt: start.UTC()}
			sitesMu.Lock()
			if len(sites) > 0 {
				sort.SliceStable(sites, func(a, b int) bool { return sites[a].StartMS < sites[b].StartMS })
				runs[i].Sites = sites
			}
			sitesMu.Unlock()
			if scanErr != nil && !errors.Is(scanErr, context.Canceled) {
				runs[i].Error = scanErr.Error()
			}
			report(func(l *ModuleLive) {
				l.Ended, l.Now = time.Now().UTC(), ""
				l.State = "done"
				if runs[i].Error != "" {
					l.State, l.Error = "failed", firstLine(runs[i].Error)
				}
			})
		}()
	}
	wg.Wait()
	wp.Close()
	close(findings)
	collector.Wait()

	for i := range runs {
		c := perModule[runs[i].Name]
		runs[i].Checked, runs[i].Found, runs[i].Errors = c.checked, c.found, c.errors
	}
	rep.Modules = append(rep.Modules, runs...)
	rep.Findings = append(rep.Findings, kept...)
	rep.Failures = append(rep.Failures, failed...)
	rep.ToolRuns = append(rep.ToolRuns, toolRuns...)
	rep.PostSources = append(rep.PostSources, postSources...)
	rep.Evidence = append(rep.Evidence, lostEvidence...) // ids are given later, with the rest, by evidenceStage
}

// collectPosts moves the public posts out of the findings that carried them into the report,
// oldest information last, so the case file holds each item once.
func collectPosts(rep *models.Report) {
	seen := map[string]bool{}
	for _, p := range rep.Posts { // a second call (after the late enrichers) adds only what is new
		seen[p.Platform+"|"+p.Handle+"|"+p.Kind+"|"+p.ID+"|"+p.URL+"|"+p.Time] = true
	}
	for i := range rep.Findings {
		f := &rep.Findings[i]
		for _, p := range f.Posts {
			k := p.Platform + "|" + p.Handle + "|" + p.Kind + "|" + p.ID + "|" + p.URL + "|" + p.Time
			if seen[k] {
				continue
			}
			seen[k] = true
			rep.Posts = append(rep.Posts, p)
		}
		f.Posts = nil
	}
	sort.SliceStable(rep.Posts, func(a, b int) bool { return rep.Posts[a].Time > rep.Posts[b].Time })
}

const maxFailures = 100000 // effectively unlimited: every check that could not complete is listed

type pivot struct {
	target  models.Target
	modules []string
	via     string
	lead    string // why it is followed as a lead rather than as a fact about the chosen person ("" = an ordinary pivot)
	trust   string // confirmed | single source | lead (see leads.go)
	why     string // the specific reason it is followed, for the discovery log
	source  string // the finding and collector that produced it, with the lead it came through
	kind    string // "name" (a person's name followed with its context) | "derived" (a guessed handle) | "" (an ordinary lead)
}

// seedSeen marks the identifiers the operator supplied as already investigated.
func seedSeen(t models.Target) map[string]bool {
	seen := map[string]bool{}
	mark := func(typ, v string) {
		if v != "" {
			seen[typ+":"+strings.ToLower(v)] = true
		}
	}
	mark(models.EntEmail, t.Email)
	mark(models.EntDomain, t.Domain)
	mark(models.EntIP, t.IP)
	if t.FullName != "" {
		seen[nameKey(t.FullName)] = true
	}
	for _, u := range t.Usernames() {
		mark(models.EntUsername, u)
	}
	return seen
}

// weakSeed is true when the only identifying input is a short or common username (or alias).
func weakSeed(t models.Target) bool {
	if len(t.Links) > 0 || t.FullName != "" || t.Email != "" || t.Phone != "" || t.Domain != "" || t.IP != "" || t.ASN != "" || t.Wallet != "" ||
		t.Company != "" || t.Location != "" || t.Coords != "" || len(t.Files) > 0 {
		return false
	}
	if t.Username == "" && t.Alias == "" {
		return false
	}
	for _, n := range []string{t.Username, t.Alias} {
		if n != "" && len(plan.UsernameWarnings(n)) == 0 {
			return false
		}
	}
	return true
}

// handleDomain reports whether the registrable name of a domain is the typed handle ("sudosoc.com" for sudosoc): a domain
// named after the handle is a lead worth a look even while it is not known which candidate owns it.
func handleDomain(domain string, t models.Target) bool {
	labels := strings.Split(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www."), ".")
	n := len(labels)
	if n < 2 {
		return false
	}
	name := labels[n-2]
	if n >= 3 && len(labels[n-1]) == 2 && len(labels[n-2]) <= 3 {
		name = labels[n-3]
	}
	norm := func(x string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(x) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	name = norm(name)
	for _, h := range t.Usernames() {
		h = norm(h)
		if len(h) < 4 || name == "" {
			continue
		}
		if name == h || (len(h) >= 6 && strings.Contains(name, h)) {
			return true
		}
	}
	return false
}

// handleDomainWhy is why a domain named after the typed handle is followed although nobody confirms who owns it.
const handleDomainWhy = "a domain named after the handle you typed; followed as a lead, it may belong to someone else"

// markLead says on every finding of a followed run that it came through a lead, not through a confirmed fact.
func markLead(rep *models.Report, from int, via, lead string) {
	for i := from; i < len(rep.Findings); i++ {
		if rep.Findings[i].Via != via {
			continue
		}
		if rep.Findings[i].Details == nil {
			rep.Findings[i].Details = map[string]string{}
		}
		rep.Findings[i].Details["lead"] = lead
	}
}

// pivots picks the strongest not-yet-followed entities found so far and marks them seen. A strong e-mail on a non-public
// domain also yields that domain, and so does any e-mail (strong or not) whose domain is named after the typed handle; such a
// domain is followed as a lead even when the identity filter holds the candidates back, because a domain check reads the domain,
// not a person. Strong leads the filter refused are returned as held so they can be offered to the operator.
func (e *Engine) pivots(rep *models.Report, seen map[string]bool, allow func(models.Entity) bool) ([]pivot, []models.Entity, []skippedLead, []weakLead) {
	byType := map[string][]models.Entity{}
	var held []models.Entity
	var skipped []skippedLead
	leadOf := map[string]string{}
	idx := leadIndex(rep)
	add := func(ent models.Entity) {
		if len(pivotModules[ent.Type]) == 0 {
			return
		}
		if ent.Type == models.EntDomain {
			ent.Value = bareHost(ent.Value)
			if genericHost(ent.Value) {
				return // a page on a shared platform: the platform's own domain says nothing about the person
			}
		}
		k := ent.Type + ":" + strings.ToLower(ent.Value)
		if seen[k] {
			return
		}
		if lf := idx[k]; lf != nil && lf.first != "" {
			ent.Source = lf.first
		}
		if ent.Type == models.EntUsername {
			// A handle a platform made up (a profile slug, a hash) was not chosen by the person: following it only finds strangers.
			if gen, why := intel.GeneratedHandle(ent.Value); gen {
				seen[k] = true
				skipped = append(skipped, skippedLead{ent: ent, why: "generated handle (" + why + "); not a handle the person chose, so it was not searched"})
				return
			}
		}
		if !allow(ent) {
			if ent.Type == models.EntDomain && handleDomain(ent.Value, rep.Target) {
				leadOf[k] = handleDomainWhy
			} else {
				held = append(held, ent)
				return
			}
		}
		seen[k] = true
		if lf := idx[k]; lf != nil && lf.first != "" {
			ent.Source = lf.first
		}
		byType[ent.Type] = append(byType[ent.Type], ent)
	}
	for _, ent := range collectEntities(rep) {
		if ent.Type == models.EntEmail {
			if _, d, ok := strings.Cut(ent.Value, "@"); ok && !intel.IsFreeMail(d) && !intel.IsDisposable(d) && (ent.Strong || handleDomain(d, rep.Target)) {
				if nd, ok := intel.NormalizeDomain(d); ok {
					dom := models.Entity{Type: models.EntDomain, Value: nd, Strong: true, Source: "e-mail domain of " + ent.Value}
					if dk := models.EntDomain + ":" + strings.ToLower(nd); idx[dk] == nil || !idx[dk].strong {
						if ef := idx[models.EntEmail+":"+strings.ToLower(ent.Value)]; ef != nil {
							cp := *ef
							cp.first = "e-mail domain of " + ent.Value + " ← " + ef.first
							if idx[dk] != nil {
								cp.modules = map[string]bool{}
								for m := range ef.modules {
									cp.modules[m] = true
								}
								for m := range idx[dk].modules {
									cp.modules[m] = true
								}
							}
							idx[dk] = &cp
							dom.Source = cp.first
						}
					}
					if !ent.Strong {
						leadOf[models.EntDomain+":"+strings.ToLower(nd)] = "a domain named after the handle you typed, from an e-mail that is not confirmed; followed as a lead"
					}
					add(dom)
				}
			}
		}
		if !ent.Strong {
			continue
		}
		add(ent)
	}

	var out []pivot
	// Priority: emails and domains are the richest leads.
	for _, typ := range []string{models.EntEmail, models.EntDomain, models.EntIP, models.EntUsername} {
		for _, ent := range byType[typ] {
			var nt models.Target
			switch typ {
			case models.EntEmail:
				nt.Email = ent.Value
			case models.EntDomain:
				nt.Domain = ent.Value
			case models.EntIP:
				nt.IP = ent.Value
			case models.EntUsername:
				nt.Username = ent.Value
			}
			k := typ + ":" + strings.ToLower(ent.Value)
			trust, why := classify(typ, idx[k])
			lead := leadOf[k]
			if lead != "" {
				trust, why = trustLead, lead
			} else if trust != trustConfirmed {
				lead = why
			}
			out = append(out, pivot{target: nt, modules: pivotModules[typ], via: typ + ":" + ent.Value, lead: lead, trust: trust, why: why, source: ent.Source})
		}
	}
	return out, held, skipped, e.weakLeads(rep, seen, idx)
}

// weakLeads lists the domains the run only hinted at (search results, profile website fields, bio links) that nothing else confirms.
// They are returned so the caller can list them for approval with their source; none is followed on its own.
func (e *Engine) weakLeads(rep *models.Report, seen map[string]bool, idx map[string]*leadFacts) []weakLead {
	var keys []string
	for k, lf := range idx {
		if strings.HasPrefix(k, models.EntDomain+":") && !lf.strong && !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []weakLead
	for _, k := range keys {
		lf := idx[k]
		val := strings.TrimPrefix(k, models.EntDomain+":")
		if val == strings.ToLower(rep.Target.Domain) {
			continue
		}
		why := "weak lead: only hinted at by " + strings.Join(lf.sources, "; ") + "; nothing confirms it belongs to the person, so it waits for your approval"
		out = append(out, weakLead{ent: models.Entity{Type: models.EntDomain, Value: val, Source: lf.first}, why: why})
	}
	return out
}

// offerRest lists the leads that appeared after the last look at the case (in the last round, or on the pages the enrichers read), so
// a confirmed lead is never lost: it is offered, not followed.
func (e *Engine) offerRest(rep *models.Report, seen map[string]bool) {
	ps, held, _, _ := e.pivots(rep, seen, e.pivotFilter(rep))
	for _, p := range ps {
		typ, val, _ := strings.Cut(p.via, ":")
		addOffer(rep, models.Offer{Type: typ, Value: val, Collector: strings.Join(p.modules, ", "), Source: p.source, Why: "found after the last round of following"})
	}
	for _, h := range held {
		addOffer(rep, models.Offer{Type: h.Type, Value: h.Value, Collector: strings.Join(pivotModules[h.Type], ", "), Source: h.Source, Why: "several people plausibly match, or it belongs to another candidate"})
	}
}

// skippedLead is a lead that is never followed (not offered either), with the reason for the log.
type skippedLead struct {
	ent models.Entity
	why string
}

// maxWeakOffers caps the weak leads listed for approval in one run.
const maxWeakOffers = 25

// entityKeys is the set of entities the report mentions, as type:value keys.
func entityKeys(rep *models.Report) map[string]bool {
	m := map[string]bool{}
	for _, ent := range collectEntities(rep) {
		m[ent.Type+":"+strings.ToLower(ent.Value)] = true
	}
	return m
}

// collectEntities returns every distinct entity mentioned by the report's
// findings (first source wins), strong ones first.
func collectEntities(rep *models.Report) []models.Entity {
	seen := map[string]int{}
	var out []models.Entity
	for _, f := range rep.Findings {
		for _, ent := range f.Entities {
			k := ent.Type + ":" + strings.ToLower(ent.Value)
			if i, dup := seen[k]; dup {
				out[i].Strong = out[i].Strong || ent.Strong
				if out[i].Basis == "" && ent.Strong {
					out[i].Basis = ent.Basis
				}
				continue
			}
			seen[k] = len(out)
			out = append(out, ent)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Strong != out[j].Strong {
			return out[i].Strong
		}
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Value < out[j].Value
	})
	return out
}

func intersect(a, b []string) []string {
	set := map[string]bool{}
	for _, x := range b {
		set[strings.ToLower(strings.TrimSpace(x))] = true
	}
	var out []string
	for _, x := range a {
		if set[x] {
			out = append(out, x)
		}
	}
	return out
}

// toolRunFrom converts a Category "toolrun" finding (emitted by syswrap and by
// checks that keep a full table) into a ToolRun.
func toolRunFrom(f models.Finding) models.ToolRun {
	d := f.Details
	var ms int64
	fmt.Sscan(d["duration_ms"], &ms)
	var n int
	fmt.Sscan(d["bytes"], &n)
	return models.ToolRun{Tool: f.Source, Command: d["command"], Output: d["output"], Stderr: d["stderr"], Error: d["error"],
		Via: f.Via, Bytes: n, Truncated: d["truncated"] == "yes", Millis: ms}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// wrappedSummary counts the verification outcome of the username hits outside tools reported.
func wrappedSummary(rep *models.Report) *models.WrappedSummary {
	var w models.WrappedSummary
	for _, f := range rep.Findings {
		v := f.Details["verification"]
		if v == "" || f.Category != "social" {
			continue
		}
		w.Hits++
		if strings.HasPrefix(v, "verified by ARGUS") {
			w.Verified++
		} else {
			w.Unverified++
		}
		if f.Details["sensitive category"] != "" {
			w.Sensitive++
		}
	}
	if w.Hits == 0 {
		return nil
	}
	return &w
}
