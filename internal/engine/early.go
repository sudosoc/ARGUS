// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Early following.
//
// The first pass can take minutes (a username checked on thousands of sites, the retry phase after it), and every lead used to wait for
// all of it. The early follower watches the first pass: each time a collector finishes while others still run, it looks at what has been
// kept so far and starts the leads that need no judgement about who they belong to, so their results are ready when the first pass ends.
//
// It is deliberately narrow, because it decides on part of the data:
//   - only e-mail addresses, domains and IP addresses (a username lead runs the slow username collectors, so it waits for the rounds);
//   - only leads the person chose or stated on their own pages or registrations (an Entity.Basis, or a collector in statedByOwner);
//     a lead that rests on one collector's word, a lead named after the handle, a weak lead, a name or a derived handle all wait;
//   - only through collectors that have already finished in the first pass (or are not part of it), one early run at a time, so no
//     collector works on two targets at once;
//   - never when the only input is a short or common username, and only when following is switched on.
//
// When the first pass ends, every early run is checked again against all of it. A lead the full results tie to another candidate is
// marked as such (its findings say so, lose their strong identifiers and are not merged into the person) and offered, as it would have
// been without early following. Every early decision is in the discovery log (round 0, Early).

// earlyRun is one lead followed during the first pass, with its own report: it is merged into the case after the first pass.
type earlyRun struct {
	p       pivot
	rep     *models.Report
	started time.Time
}

type earlyFollower struct {
	e   *Engine
	ctx context.Context
	t   models.Target

	mu     sync.Mutex
	seen   map[string]bool // leads already taken (by an early run) or supplied by the operator
	budget int             // leads still allowed (shared with the rounds)
	queue  []*earlyRun     // waiting for the worker
	runs   []*earlyRun     // every early run, in the order they were taken
	busy   bool            // the worker is running
	done   chan struct{}   // closed when the worker has nothing left (nil while idle)
}

func (e *Engine) newEarlyFollower(ctx context.Context, t models.Target) *earlyFollower {
	if !e.cfg.Pivot || !e.cfg.EarlyPivots || weakSeed(t) {
		return nil
	}
	budget := e.cfg.MaxPivots
	if budget <= 0 {
		return nil
	}
	return &earlyFollower{e: e, ctx: ctx, t: t, seen: seedSeen(t), budget: budget}
}

// earlyTypes are the lead types followed during the first pass.
var earlyTypes = map[string]bool{models.EntEmail: true, models.EntDomain: true, models.EntIP: true}

// watch is the first pass's runWatcher.
func (f *earlyFollower) watch(_ string, running map[string]bool, soFar []models.Finding) {
	if len(running) == 0 || f.ctx.Err() != nil {
		return // the first pass is over: the rounds take it from here
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.budget <= 0 {
		return
	}
	snap := &models.Report{Target: f.t, Findings: soFar}
	trial := make(map[string]bool, len(f.seen))
	for k := range f.seen {
		trial[k] = true
	}
	ps, _, _, _ := f.e.pivots(snap, trial, f.e.pivotFilter(snap))
	idx := leadIndex(snap)
	for _, p := range ps {
		if f.budget <= 0 {
			break
		}
		typ, val, _ := strings.Cut(p.via, ":")
		k := typ + ":" + strings.ToLower(val)
		if !earlyTypes[typ] || p.kind != "" || p.lead != "" || p.trust != trustConfirmed || f.seen[k] {
			continue
		}
		if lf := idx[k]; lf == nil || lf.basis == "" && lf.owner == "" {
			continue // confirmed only by two collectors agreeing: that can change with the rest of the first pass
		}
		allowed := p.modules
		if len(f.e.cfg.Modules) > 0 {
			allowed = intersect(p.modules, f.e.cfg.Modules)
		}
		if len(allowed) == 0 {
			continue // its collector was not chosen: an empty list would mean "all of them", and the rounds offer the lead instead
		}
		pm, _, err := f.e.plan(p.target, allowed)
		if err != nil || len(pm) == 0 {
			continue
		}
		free := true
		for _, m := range pm {
			free = free && !running[m.Name()]
		}
		if !free {
			continue // its collector is still busy with the first pass: a later look (or the rounds) takes it
		}
		p.modules = nil
		for _, m := range pm {
			p.modules = append(p.modules, m.Name())
		}
		f.seen[k] = true
		f.budget--
		r := &earlyRun{p: p, rep: &models.Report{}}
		f.queue = append(f.queue, r)
		f.runs = append(f.runs, r)
	}
	if len(f.queue) > 0 && !f.busy {
		f.busy = true
		f.done = make(chan struct{})
		go f.work()
	}
}

// work runs the queued leads one after the other.
func (f *earlyFollower) work() {
	for {
		f.mu.Lock()
		if len(f.queue) == 0 || f.ctx.Err() != nil {
			f.queue = nil
			f.busy = false
			close(f.done)
			f.mu.Unlock()
			return
		}
		r := f.queue[0]
		f.queue = f.queue[1:]
		f.mu.Unlock()
		pm, _, err := f.e.plan(r.p.target, r.p.modules)
		if err != nil || len(pm) == 0 {
			continue
		}
		r.started = time.Now()
		f.e.runTarget(f.ctx, r.p.target, pm, r.p.via, r.rep)
	}
}

// wait blocks until the early runs have finished.
func (f *earlyFollower) wait() {
	f.mu.Lock()
	ch := f.done
	f.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

// merge adds the early runs to the case after the first pass, checks each lead again against all of it, logs the decisions (round 0) and
// marks the leads as taken for the rounds. It returns how many leads it used.
func (f *earlyFollower) merge(rep *models.Report, disc *models.Discovery, seen map[string]bool) int {
	f.wait()
	if len(f.runs) == 0 {
		return 0
	}
	known := entityKeys(rep)
	allow := f.e.pivotFilter(rep) // what the rounds would have decided with the whole first pass in hand
	type span struct {
		r    *earlyRun
		from int
	}
	var spans []span
	for _, r := range f.runs {
		if r.started.IsZero() {
			continue // cancelled before it began: nothing was sent, so it is not logged as followed
		}
		from := len(rep.Findings)
		mergeRun(rep, r.rep)
		spans = append(spans, span{r, from})
	}
	for _, sp := range spans {
		p := sp.r.p
		typ, val, _ := strings.Cut(p.via, ":")
		seen[typ+":"+strings.ToLower(val)] = true
		disc.Early++
		refused := !allow(models.Entity{Type: typ, Value: val})
		if refused && !(typ == models.EntDomain && handleDomain(val, f.t)) { // the rounds follow a domain named after the handle as a lead, whoever owns it
			why := "followed during the first pass; the full results tie it to another candidate (several people plausibly match), so what it found is kept apart and not merged into the person"
			quarantine(rep, sp.from, p.via, why, 0)
			keepApart(rep, sp.from, p.via)
			addOffer(rep, models.Offer{Type: typ, Value: val, Collector: strings.Join(p.modules, ", "), Source: p.source, Why: "several people plausibly match, or it belongs to another candidate"})
			disc.Retracted++
			disc.Held++
			disc.Steps = append(disc.Steps, models.DiscoveryStep{Round: 0, Early: true, Action: "retracted", Type: typ, Value: val, Source: p.source, Trust: p.trust, Reason: why, At: sp.r.started.UTC()})
			continue
		}
		found := 0
		for i := sp.from; i < len(rep.Findings); i++ {
			if rep.Findings[i].Via == p.via && rep.Findings[i].Status == models.StatusFound {
				found++
			}
		}
		fresh := 0
		for i := sp.from; i < len(rep.Findings); i++ {
			if rep.Findings[i].Via != p.via {
				continue
			}
			for _, ent := range rep.Findings[i].Entities {
				if k := ent.Type + ":" + strings.ToLower(ent.Value); !known[k] {
					known[k] = true
					fresh++
				}
			}
		}
		trust, reason := p.trust, p.why
		if refused {
			trust, reason = trustLead, handleDomainWhy
			markLead(rep, sp.from, p.via, reason)
		}
		disc.Followed++
		disc.NewEntity += fresh
		disc.Steps = append(disc.Steps, models.DiscoveryStep{Round: 0, Early: true, Action: "followed", Type: typ, Value: val, Source: p.source, Trust: trust,
			Reason: "followed during the first pass: " + reason, Findings: found, Entities: fresh, At: sp.r.started.UTC()})
	}
	return len(spans)
}

// mergeRun appends what one runTarget collected into the case, in the same fields runTarget fills.
func mergeRun(dst, src *models.Report) {
	dst.Modules = append(dst.Modules, src.Modules...)
	dst.Findings = append(dst.Findings, src.Findings...)
	dst.Failures = append(dst.Failures, src.Failures...)
	dst.ToolRuns = append(dst.ToolRuns, src.ToolRuns...)
	dst.PostSources = append(dst.PostSources, src.PostSources...)
	dst.Evidence = append(dst.Evidence, src.Evidence...)
}

// keepApart marks what a retracted lead found so the resolver does not build or extend a person from it.
func keepApart(rep *models.Report, from int, via string) {
	for i := from; i < len(rep.Findings); i++ {
		f := &rep.Findings[i]
		if f.Via != via {
			continue
		}
		if f.Details == nil {
			f.Details = map[string]string{}
		}
		f.Details[models.DetailKeptApart] = "yes"
	}
}
