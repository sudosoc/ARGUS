// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"slices"
	"testing"

	"github.com/sudosoc/argus/internal/plan"
)

func TestNameModulesAddsOnlyTickedNameCollectors(t *testing.T) {
	e := &Engine{cfg: Config{Modules: []string{"social"}, NameModules: []string{"mentions", "records", "social", "postsgithub"}}}
	got := e.nameModules()
	if !slices.Equal(got, []string{"mentions", "records"}) {
		t.Fatalf("got %v", got)
	}
	if len((&Engine{cfg: Config{Modules: []string{"social"}}}).nameModules()) != 0 {
		t.Fatal("nothing ticked, nothing added")
	}
}

func TestNamePivotChoicesFollowTheGoal(t *testing.T) {
	var sel []string
	for _, c := range plan.NamePivotChoices(plan.GoalByID("everything")) {
		if c.Selected {
			sel = append(sel, c.Name)
		}
	}
	if slices.Contains(sel, "sanctions") || !slices.Contains(sel, "mentions") {
		t.Fatalf("selected %v", sel)
	}
	for _, c := range plan.NamePivotChoices(plan.GoalByID("verify")) {
		if c.Name == "people" && !c.Selected {
			t.Error("verify includes people")
		}
	}
}
