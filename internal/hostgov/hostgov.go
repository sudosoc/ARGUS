// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package hostgov is one memory of how each host has been answering, shared by every way ARGUS makes a request
// (internal/fetch for pages, internal/httpx for everything else).
//
// It only ever backs off. When a host says "slow down" (HTTP 429, 503, a 403 or a bot-check page) the time between
// requests to that host grows (AIMD: doubling for a rate limit, ×1.5 for a refusal, up to a ceiling) and a Retry-After
// the host sent is obeyed for the requests that follow. After a run of good answers the interval shrinks again, 20 % at
// a time, back to the normal rate. Nothing here works around a limit, hides who is asking or retries a refusal faster.
package hostgov

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Signal is what a host's answer told us.
type Signal int

const (
	// OK is a normal answer.
	OK Signal = iota
	// RateLimit is HTTP 429 or a 503: the host asked for fewer requests.
	RateLimit
	// Refusal is a 403 or a bot-check page: the host does not like the pace (or the visitor).
	Refusal
)

const (
	// Ceiling is the longest spacing the governor will ever ask for between two requests to one host.
	Ceiling = 30 * time.Second
	// RecoverAfter is how many good answers in a row shrink the interval one step.
	RecoverAfter = 10
	// DefaultBudget is the most waiting (summed over every host) the governor may add to a run; past it requests go at
	// the normal rate again, so a hostile or broken site cannot stall a whole scan.
	DefaultBudget = 10 * time.Minute
	minPenalty    = 400 * time.Millisecond
)

type state struct {
	interval  time.Duration // extra spacing asked for (0 = normal)
	notBefore time.Time     // a Retry-After the host sent
	next      time.Time     // the next free slot while the host is slowed down
	okRun     int
	signals   int
	peak      time.Duration
	slowed    bool // has ever been slowed
}

// Gov is safe for concurrent use. The zero value is not usable; use New.
type Gov struct {
	Now func() time.Time // tests replace it

	mu     sync.Mutex
	hosts  map[string]*state
	budget time.Duration
	spent  time.Duration
}

// New returns a governor with the default delay budget.
func New() *Gov {
	return &Gov{Now: time.Now, hosts: map[string]*state{}, budget: DefaultBudget}
}

// SetBudget changes the total delay the governor may add (0 or less turns the budget off, meaning unlimited).
func (g *Gov) SetBudget(d time.Duration) {
	g.mu.Lock()
	g.budget = d
	g.mu.Unlock()
}

func (g *Gov) state(host string) *state {
	host = strings.ToLower(host)
	s := g.hosts[host]
	if s == nil {
		s = &state{}
		g.hosts[host] = s
	}
	return s
}

// Report records what one answer from host said. retryAfter is the host's own Retry-After (0 when it sent none).
func (g *Gov) Report(host string, sig Signal, retryAfter time.Duration) {
	if host == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.state(host)
	switch sig {
	case OK:
		s.okRun++
		if s.interval > 0 && s.okRun >= RecoverAfter {
			s.okRun = 0
			s.interval = s.interval * 8 / 10
			if s.interval < minPenalty {
				s.interval = 0
			}
		}
		return
	case RateLimit:
		s.interval = grow(s.interval, 2, time.Second)
	case Refusal:
		s.interval = grow(s.interval, 1.5, 800*time.Millisecond)
	}
	s.okRun = 0
	s.signals++
	s.slowed = true
	if s.interval > s.peak {
		s.peak = s.interval
	}
	if retryAfter > 0 {
		if retryAfter > Ceiling {
			retryAfter = Ceiling
		}
		if nb := g.Now().Add(retryAfter); nb.After(s.notBefore) {
			s.notBefore = nb
		}
	}
}

func grow(cur time.Duration, factor float64, first time.Duration) time.Duration {
	if cur < minPenalty {
		return first
	}
	n := time.Duration(float64(cur) * factor)
	if n > Ceiling {
		n = Ceiling
	}
	return n
}

// Reserve returns how long the caller must wait before it sends its next request to host, and books that slot. base is
// the normal spacing for the host (0 = none). A host that has not been slowed down and has no Retry-After pending gets
// exactly the old behaviour: a slot every base. A slowed host gets a slot every max(base, interval).
func (g *Gov) Reserve(host string, base time.Duration) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.state(host)
	now := g.Now()
	gap := base
	penal := s.interval > 0 || s.notBefore.After(now)
	if s.interval > gap {
		gap = s.interval
	}
	if gap <= 0 && !penal {
		return 0
	}
	at := now
	if s.next.After(at) {
		at = s.next
	}
	if s.notBefore.After(at) {
		at = s.notBefore
	}
	wait := at.Sub(now)
	if penal && g.budget > 0 {
		// waiting beyond the normal spacing counts against the run's budget
		extra := wait - base
		if extra < 0 {
			extra = 0
		}
		if g.spent+extra > g.budget {
			// budget used up: normal pace only
			s.next = now.Add(base)
			return 0
		}
		g.spent += extra
	}
	s.next = at.Add(gap)
	return wait
}

// Interval is the spacing now asked for host (0 = normal), for reports and tests.
func (g *Gov) Interval(host string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.hosts[strings.ToLower(host)]; s != nil {
		return s.interval
	}
	return 0
}

// Stat is one line of the summary of what the governor did to a host.
type Stat struct {
	Host      string `json:"host"`
	Signals   int    `json:"signals"`
	PeakMS    int64  `json:"peak_ms"`
	NowMS     int64  `json:"now_ms"`
	Recovered bool   `json:"recovered"`
}

// Stats lists the hosts that were ever slowed down, worst first.
func (g *Gov) Stats() []Stat {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Stat
	for h, s := range g.hosts {
		if !s.slowed {
			continue
		}
		out = append(out, Stat{Host: h, Signals: s.signals, PeakMS: s.peak.Milliseconds(), NowMS: s.interval.Milliseconds(), Recovered: s.interval == 0})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PeakMS != out[j].PeakMS {
			return out[i].PeakMS > out[j].PeakMS
		}
		return out[i].Host < out[j].Host
	})
	return out
}

// Spent is the total extra waiting the governor has asked for so far.
func (g *Gov) Spent() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.spent
}

// ParseRetryAfter reads a Retry-After value in either form RFC 9110 §10.2.3 allows: delay-seconds or an HTTP-date.
// A date in the past, junk or a negative number gives 0.
func ParseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n <= 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}
