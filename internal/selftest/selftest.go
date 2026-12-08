// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package selftest runs the collectors against well-known public accounts and domains and says, per collector, whether each
// answered, answered with nothing, or was blocked or failed (with the cause). It reads only public pages, signs in nowhere
// and runs no collector that copies content. It is how an operator tells "the tool is broken here" from "this network is
// blocked" before trusting a real run.
package selftest

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Case is one collector run against a known subject.
type Case struct {
	Module  string
	Subject string // what is typed, for the operator ("username octocat")
	Target  models.Target
	Expect  func(rep *models.Report) bool // true when the report shows the collector worked
	Want    string                        // what a pass looks like, in words
}

// Result is the outcome of one case.
type Result struct {
	Module  string `json:"module"`
	Subject string `json:"subject"`
	Want    string `json:"want"`
	Status  string `json:"status"` // pass | empty | blocked | error
	Found   int    `json:"found"`
	Errors  int    `json:"errors"`
	Causes  string `json:"causes,omitempty"` // why checks failed, e.g. "bot_check ×2, timeout ×1"
	Error   string `json:"error,omitempty"`
	MS      int64  `json:"ms"`
}

// Runner runs one collector on a target and returns its report.
type Runner func(ctx context.Context, module string, t models.Target) (*models.Report, error)

func hit(module, sourcePart string) func(*models.Report) bool {
	return func(rep *models.Report) bool {
		for _, f := range rep.Findings {
			if f.Module == module && f.Status == models.StatusFound && strings.Contains(f.Source, sourcePart) {
				return true
			}
		}
		return false
	}
}

func atLeast(module string, n int) func(*models.Report) bool {
	return func(rep *models.Report) bool {
		c := 0
		for _, f := range rep.Findings {
			if f.Module == module && f.Status == models.StatusFound {
				c++
			}
		}
		return c >= n
	}
}

// Cases lists the known subjects: brand and sample accounts that exist to be looked up.
func Cases() []Case {
	return []Case{
		{"social", "username octocat", models.Target{Username: "octocat"}, atLeast("social", 3), "at least 3 sites report the account"},
		{"profiles", "username octocat", models.Target{Username: "octocat"}, hit("profiles", "GitHub profile"), "the GitHub profile is read"},
		{"profilecard", "username telegram", models.Target{Username: "telegram"}, atLeast("profilecard", 1), "a public profile page is read"},
		{"activity", "username octocat", models.Target{Username: "octocat"}, atLeast("activity", 1), "public activity hours are read"},
		{"devtrace", "username octocat", models.Target{Username: "octocat"}, atLeast("devtrace", 1), "developer traces are read"},
		{"bskygraph", "username bsky.app", models.Target{Username: "bsky.app"}, atLeast("bskygraph", 1), "the follow graph is read"},
		{"domain", "domain example.org", models.Target{Domain: "example.org"}, atLeast("domain", 1), "DNS and registration data are read"},
		{"sitefiles", "domain example.org", models.Target{Domain: "example.org"}, atLeast("sitefiles", 1), "robots.txt or sitemap is read"},
		{"webhistory", "domain example.org", models.Target{Domain: "example.org"}, atLeast("webhistory", 1), "web archive snapshots are listed"},
		{"ip", "IP 1.1.1.1", models.Target{IP: "1.1.1.1"}, atLeast("ip", 1), "reverse DNS and ports are read"},
		{"asn", "ASN AS13335", models.Target{ASN: "AS13335"}, atLeast("asn", 1), "the network registration is read"},
		{"breach", "e-mail test@example.org", models.Target{Email: "test@example.org"}, func(*models.Report) bool { return true }, "the breach index answers (a clean answer is a pass)"},
	}
}

// Run executes every case (three at a time, 90 s each) and calls emit with each result as it is known.
func Run(ctx context.Context, run Runner, cases []Case, emit func(Result)) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 3)
	for _, c := range cases {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := runOne(ctx, run, c)
			mu.Lock()
			emit(r)
			mu.Unlock()
		}()
	}
	wg.Wait()
}

func runOne(ctx context.Context, run Runner, c Case) Result {
	r := Result{Module: c.Module, Subject: c.Subject, Want: c.Want}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	start := time.Now()
	rep, err := run(cctx, c.Module, c.Target)
	r.MS = time.Since(start).Milliseconds()
	if err != nil || rep == nil {
		r.Status = "error"
		if err != nil {
			r.Error = err.Error()
		}
		return r
	}
	causes := map[string]int{}
	for _, f := range rep.Failures {
		if f.Module == c.Module || f.Module == "" {
			causes[f.Cause]++
			r.Errors++
		}
	}
	for _, f := range rep.Findings {
		if f.Module == c.Module && f.Status == models.StatusFound {
			r.Found++
		}
	}
	var parts []string
	for k, n := range causes {
		parts = append(parts, k+" ×"+itoa(n))
	}
	r.Causes = strings.Join(sorted(parts), ", ")
	switch {
	case c.Expect(rep):
		r.Status = "pass"
	case r.Errors > 0:
		r.Status = "blocked"
	default:
		r.Status = "empty"
	}
	return r
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func sorted(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}
