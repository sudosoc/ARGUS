// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// enrichCase: a fast username scan finds three accounts; a slow collector waits until it sees the account pages being read (or gives
// up after a second) and then states that one of the accounts was already read in depth. The enricher reads each found account
// that no collector read in depth.
type enrichCase struct {
	e       *Engine
	sawRead *atomic.Bool
	mu      sync.Mutex
	reads   map[string]int
}

func newEnrichCase(t *testing.T, early bool) *enrichCase {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ec := &enrichCase{e: New(Config{Pivot: true, PivotDepth: 1, MaxPivots: 5, EarlyEnrich: early}, c), sawRead: &atomic.Bool{}, reads: map[string]int{}}
	readStarted := make(chan struct{}, 8)
	page := func(n string) string { return "https://" + n + ".example/enrichuser" }
	ec.e.Register(&fake{name: "social", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, emit func(models.Finding)) {
		for _, n := range []string{"alpha", "beta", "gamma"} {
			emit(models.Finding{Source: n + " profile", Status: models.StatusFound, URL: page(n)})
		}
	}})
	ec.e.Register(&fake{name: "slow", can: func(t models.Target) bool { return t.Username != "" }, run: func(_ models.Target, emit func(models.Finding)) {
		// wait until all three account pages are being read (or a second has passed), so the test does not depend on how fast
		// the reads are scheduled
		deadline := time.After(time.Second)
	wait:
		for seen := 0; seen < 3; seen++ {
			select {
			case <-readStarted:
				ec.sawRead.Store(true)
			case <-deadline:
				break wait
			}
		}
		// beta turns out to have been read in depth: the finished case no longer calls for the enricher to read it
		emit(models.Finding{Source: "beta in depth", Status: models.StatusFound, URL: page("beta"), Record: &models.Record{Platform: "Beta"}})
	}})
	ec.e.AddEnricher(Enricher{Module: "social",
		Jobs: func(rep *models.Report) []EnrichJob {
			deep := map[string]bool{}
			for _, f := range rep.Findings {
				if f.Record != nil {
					deep[f.URL] = true
				}
			}
			var out []EnrichJob
			for _, f := range rep.Findings {
				if f.Module == "social" && f.Status == models.StatusFound && !deep[f.URL] {
					out = append(out, EnrichJob{Key: f.URL, Data: f.URL})
				}
			}
			return out
		},
		Read: func(_ context.Context, _ *httpx.Client, j EnrichJob) []models.Finding {
			u := j.Data.(string)
			ec.mu.Lock()
			ec.reads[u]++
			ec.mu.Unlock()
			select {
			case readStarted <- struct{}{}:
			default:
			}
			return []models.Finding{{Source: "card of " + u, Category: "profile", Status: models.StatusFound, URL: u, Confidence: 0.55}}
		},
	})
	return ec
}

// enriched lists the enricher's findings in the case, sorted.
func enriched(rep *models.Report) []string {
	var out []string
	for _, f := range rep.Findings {
		if f.Category == "profile" && f.Module == "social" {
			out = append(out, f.Source)
		}
	}
	sort.Strings(out)
	return out
}

func enrichRun(rep *models.Report) models.ModuleRun {
	for _, m := range rep.Modules {
		if m.Name == "social (enrich)" {
			return m
		}
	}
	return models.ModuleRun{}
}

func TestEnrichmentStartsWhileTheFirstPassRuns(t *testing.T) {
	ec := newEnrichCase(t, true)
	rep, err := ec.e.Run(context.Background(), models.Target{Username: "enrichuser"})
	if err != nil {
		t.Fatal(err)
	}
	if !ec.sawRead.Load() {
		t.Fatal("the slow collector waited its full second: no account was read during the first pass")
	}
	want := []string{"card of https://alpha.example/enrichuser", "card of https://gamma.example/enrichuser"}
	if got := enriched(rep); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("the account read in depth must not be enriched, the others once each: %v", got)
	}
	for u, n := range ec.reads {
		if n != 1 {
			t.Fatalf("%s was read %d times", u, n)
		}
	}
	run := enrichRun(rep)
	if run.Early != 2 || run.Found != 2 {
		t.Fatalf("enrich run: %+v", run)
	}
	var step *models.DiscoveryStep
	if rep.Discovery != nil {
		for i := range rep.Discovery.Steps {
			if rep.Discovery.Steps[i].Action == "enriched" {
				step = &rep.Discovery.Steps[i]
			}
		}
	}
	if step == nil || !step.Early || step.Round != 0 || step.Findings != 2 {
		t.Fatalf("the early reads must be logged as a round-0 step: %+v", step)
	}
}

func TestEarlyAndLateEnrichmentGiveTheSameCase(t *testing.T) {
	late := newEnrichCase(t, false)
	lrep, err := late.e.Run(context.Background(), models.Target{Username: "enrichuser"})
	if err != nil {
		t.Fatal(err)
	}
	if late.sawRead.Load() {
		t.Fatal("with early enrichment off, nothing may be read during the first pass")
	}
	if late.reads["https://beta.example/enrichuser"] != 0 {
		t.Fatal("the account read in depth must not be read")
	}
	early := newEnrichCase(t, true)
	erep, err := early.e.Run(context.Background(), models.Target{Username: "enrichuser"})
	if err != nil {
		t.Fatal(err)
	}
	a, b := enriched(lrep), enriched(erep)
	if len(a) != len(b) {
		t.Fatalf("late %v, early %v", a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("late %v, early %v", a, b)
		}
	}
	if len(lrep.Findings) != len(erep.Findings) {
		t.Fatalf("the case differs in size: late %d, early %d", len(lrep.Findings), len(erep.Findings))
	}
	if enrichRun(lrep).Early != 0 {
		t.Fatalf("late run counted early reads: %+v", enrichRun(lrep))
	}
}

func TestNoEarlyEnricherWithoutItsCollectorOrForWholeCaseEnrichers(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{EarlyEnrich: true}, c)
	e.AddEnricher(Enricher{Module: "social", Run: func(context.Context, *httpx.Client, *models.Report, func(models.Finding)) {}})
	e.AddEnricher(Enricher{Module: "other", Jobs: func(*models.Report) []EnrichJob { return nil }, Read: func(context.Context, *httpx.Client, EnrichJob) []models.Finding { return nil }})
	social := &fake{name: "social", can: func(models.Target) bool { return true }}
	if ee := e.newEarlyEnricher(context.Background(), []scanner.Scanner{social}); ee != nil {
		t.Fatal("a whole-case enricher, or one whose collector is not in the first pass, must keep the old path")
	}
}

func TestEnricherWithAnyOfRunsWhenOneOfItsModulesRan(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	e.Register(&fake{name: "postsalpha", can: func(t models.Target) bool { return t.Username != "" }})
	calls := 0
	e.AddEnricher(Enricher{Module: "posts", AnyOf: []string{"postsalpha", "postsbeta"}, Run: func(_ context.Context, _ *httpx.Client, _ *models.Report, emit func(models.Finding)) {
		calls++
		emit(models.Finding{Source: "pair", Category: "cross-posting", Status: models.StatusFound})
	}})
	e.AddEnricher(Enricher{Module: "posts2", AnyOf: []string{"postsbeta"}, Run: func(context.Context, *httpx.Client, *models.Report, func(models.Finding)) { calls += 10 }})
	rep, err := e.Run(context.Background(), models.Target{Username: "someone"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("only the enricher one of whose modules ran may run: %d", calls)
	}
	var got bool
	for _, f := range rep.Findings {
		got = got || (f.Source == "pair" && f.Module == "posts")
	}
	if !got {
		t.Fatal("the enricher's finding is filed under its own name")
	}
}
