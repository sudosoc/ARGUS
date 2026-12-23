// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package hostgov

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTest() (*Gov, *clock) {
	c := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	g := New()
	g.Now = c.now
	return g, c
}

func TestNormalHostKeepsBaseSpacing(t *testing.T) {
	g, c := newTest()
	if w := g.Reserve("a.example", 600*time.Millisecond); w != 0 {
		t.Fatalf("first request waits %v", w)
	}
	if w := g.Reserve("a.example", 600*time.Millisecond); w != 600*time.Millisecond {
		t.Fatalf("second request waits %v, want the base interval", w)
	}
	c.t = c.t.Add(10 * time.Second)
	if w := g.Reserve("a.example", 600*time.Millisecond); w != 0 {
		t.Fatalf("after a quiet spell: %v", w)
	}
	if g.Reserve("b.example", 0) != 0 || g.Reserve("b.example", 0) != 0 {
		t.Fatal("no base and no signal means no spacing at all")
	}
}

func TestRateLimitDoublesThenRecovers(t *testing.T) {
	g, c := newTest()
	var seen []time.Duration
	for i := 0; i < 5; i++ {
		g.Report("x.example", RateLimit, 0)
		seen = append(seen, g.Interval("x.example"))
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("interval after %d signals = %v, want %v", i+1, seen[i], want[i])
		}
	}
	g.Report("x.example", RateLimit, 0)
	g.Report("x.example", RateLimit, 0)
	if g.Interval("x.example") != Ceiling {
		t.Fatalf("ceiling not applied: %v", g.Interval("x.example"))
	}
	// spacing is enforced for the slowed host
	g.Reserve("x.example", 0)
	if w := g.Reserve("x.example", 0); w != Ceiling {
		t.Fatalf("slowed host waits %v", w)
	}
	c.t = c.t.Add(time.Hour)
	// recovery: ten good answers per step, 20 % smaller each time, until back to normal
	steps := 0
	for g.Interval("x.example") > 0 && steps < 1000 {
		g.Report("x.example", OK, 0)
		steps++
	}
	if g.Interval("x.example") != 0 {
		t.Fatal("never recovered")
	}
	if steps < RecoverAfter {
		t.Fatalf("recovered too fast: %d answers", steps)
	}
	st := g.Stats()
	if len(st) != 1 || !st[0].Recovered || st[0].PeakMS != Ceiling.Milliseconds() || st[0].Signals != 7 {
		t.Fatalf("stats %+v", st)
	}
}

func TestRetryAfterIsObeyedByLaterRequests(t *testing.T) {
	g, _ := newTest()
	g.Report("r.example", RateLimit, 5*time.Second)
	if w := g.Reserve("r.example", 0); w != 5*time.Second {
		t.Fatalf("wait %v, want the host's Retry-After", w)
	}
	g.Report("r.example", RateLimit, time.Hour) // capped at the ceiling
	if w := g.Reserve("r.example", 0); w > Ceiling+time.Second {
		t.Fatalf("wait %v beyond the ceiling", w)
	}
}

func TestRefusalGrowsSlower(t *testing.T) {
	g, _ := newTest()
	g.Report("f.example", Refusal, 0)
	g.Report("f.example", Refusal, 0)
	if got := g.Interval("f.example"); got != 1200*time.Millisecond {
		t.Fatalf("got %v", got)
	}
}

func TestBudgetStopsDelaysOnceSpent(t *testing.T) {
	g, _ := newTest()
	g.SetBudget(3 * time.Second)
	for i := 0; i < 5; i++ {
		g.Report("b.example", RateLimit, 0)
	}
	g.Reserve("b.example", 0)
	if w := g.Reserve("b.example", 0); w != 0 {
		t.Fatalf("budget of 3 s cannot pay a %v wait, got %v", g.Interval("b.example"), w)
	}
	if g.Spent() > 3*time.Second {
		t.Fatalf("spent %v", g.Spent())
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{
		"": 0, "3": 3 * time.Second, " 7 ": 7 * time.Second, "0": 0, "-2": 0, "soon": 0,
		"Tue, 01 Dec 2026 10:00:20 GMT":   20 * time.Second, // HTTP-date, IMF-fixdate
		"Tue, 01 Dec 2026 09:00:00 GMT":   0,                // in the past
		"Tuesday, 01-Dec-26 10:00:05 GMT": 5 * time.Second,  // obsolete RFC 850 form
	} {
		if got := ParseRetryAfter(in, now); got != want {
			t.Errorf("%q -> %v want %v", in, got, want)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	g := New()
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			for j := 0; j < 200; j++ {
				g.Report("c.example", Signal(j%3), 0)
				g.Reserve("c.example", 0)
				g.Stats()
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}
