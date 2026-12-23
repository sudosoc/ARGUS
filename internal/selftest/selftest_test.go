// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package selftest

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestRunClassifiesEachCollector(t *testing.T) {
	run := func(_ context.Context, module string, _ models.Target) (*models.Report, error) {
		switch module {
		case "profiles":
			return &models.Report{Findings: []models.Finding{{Module: "profiles", Source: "GitHub profile", Status: models.StatusFound}}}, nil
		case "profilecard":
			return &models.Report{Failures: []models.Failure{{Module: "profilecard", Cause: "bot_check"}, {Module: "profilecard", Cause: "bot_check"}}}, nil
		case "domain":
			return nil, errors.New("boom")
		}
		return &models.Report{}, nil
	}
	cases := []Case{
		{Module: "profiles", Expect: hit("profiles", "GitHub profile")},
		{Module: "profilecard", Expect: atLeast("profilecard", 1)},
		{Module: "domain", Expect: atLeast("domain", 1)},
		{Module: "ip", Expect: atLeast("ip", 1)},
	}
	var got []Result
	Run(context.Background(), run, cases, func(r Result) { got = append(got, r) })
	sort.Slice(got, func(i, j int) bool { return got[i].Module < got[j].Module })
	want := map[string]string{"profiles": "pass", "profilecard": "blocked", "domain": "error", "ip": "empty"}
	for _, r := range got {
		if r.Status != want[r.Module] {
			t.Errorf("%s: %s, want %s", r.Module, r.Status, want[r.Module])
		}
	}
	for _, r := range got {
		if r.Module == "profilecard" && r.Causes != "bot_check ×2" {
			t.Errorf("causes: %q", r.Causes)
		}
	}
}

func TestEveryCaseNamesARegisteredModuleAndInput(t *testing.T) {
	for _, c := range Cases() {
		if c.Module == "" || c.Target.IsEmpty() || c.Expect == nil {
			t.Errorf("incomplete case %+v", c)
		}
	}
}

func TestWhyNamesTheLikelyCause(t *testing.T) {
	cases := []struct {
		r      Result
		causes map[string]int
		want   string
	}{
		{Result{Status: "pass"}, nil, ""},
		{Result{Status: "blocked"}, map[string]int{"dns": 2}, "not reachable"},
		{Result{Status: "blocked"}, map[string]int{"bot_check": 1}, "on purpose"},
		{Result{Status: "blocked"}, map[string]int{"tls": 1}, "certificate"},
		{Result{Status: "empty"}, nil, "parser drift"},
		{Result{Status: "error", Error: "boom"}, nil, "boom"},
	}
	for _, c := range cases {
		if got := why(c.r, c.causes); !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("%+v: %q", c.r, got)
		}
	}
}
