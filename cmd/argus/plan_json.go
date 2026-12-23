// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/sensitive"
)

// buildPlanDoc turns the planner's answer into the document both -plan and -plan -json print.
func buildPlanDoc(t models.Target, run []scanner.Scanner, skipped []string, so plan.StageOptions) models.PlanDoc {
	d := models.PlanDoc{Version: models.PlanDocVersion, Inputs: inputsGiven(t), Skipped: skipped,
		NeverAnalysed: append([]string(nil), sensitive.Categories...), Nothing: "planning sends nothing"}
	var chosen []string
	for _, sc := range run {
		m := plan.Of(sc.Name())
		d.Collectors = append(d.Collectors, models.PlanCollector{Name: sc.Name(), Description: sc.Description(), Question: m.Question,
			Reads: append([]string{}, m.Uses...), SendsTo: m.SendsTo, Weight: m.Weight, OptIn: plan.IsOptional(sc.Name())})
		chosen = append(chosen, sc.Name())
	}
	if nm := plan.NamePivotFor(chosen); len(nm) > 0 {
		d.NamePivots, d.NamePivotNote = nm, plan.NamePivotNote
	}
	d.Notes = plan.StageNotes(t, so)
	d.SearchNotes = plan.SearchNotes(t)
	d.Warnings = plan.UsernameWarnings(t.Username, t.Alias)
	return d
}

// inputsGiven names the details that were typed, never their values.
func inputsGiven(t models.Target) []string {
	var in []string
	for _, f := range []struct {
		name string
		v    string
	}{
		{"name", t.FullName}, {"username", t.Username}, {"alias", t.Alias}, {"email", t.Email}, {"phone", t.Phone},
		{"domain", t.Domain}, {"ip", t.IP}, {"asn", t.ASN}, {"company", t.Company}, {"location", t.Location},
		{"wallet", t.Wallet}, {"coords", t.Coords}, {"date_from", t.DateFrom}, {"date_to", t.DateTo}, {"notes", t.Notes},
	} {
		if strings.TrimSpace(f.v) != "" {
			in = append(in, f.name)
		}
	}
	if len(t.Files) > 0 {
		in = append(in, "files")
	}
	return in
}

// printPlanJSON writes the plan as indented JSON.
func printPlanJSON(w io.Writer, d models.PlanDoc) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(d)
}

// printPlanText writes what a run would do: each collector, the question it answers, where it sends what you entered, and what is
// left out. Nothing is contacted.
func printPlanText(w io.Writer, d models.PlanDoc) {
	fmt.Fprintln(w, "What would be collected (nothing has been sent):")
	for _, c := range d.Collectors {
		to := c.SendsTo
		if to == "" {
			to = "stays on this machine"
		}
		fmt.Fprintf(w, "  %-10s %s\n             reads: %s · sends to: %s · %s\n", c.Name, c.Question, strings.Join(c.Reads, ", "), to, c.Weight)
	}
	if len(d.NamePivots) > 0 {
		fmt.Fprintf(w, "May also run if a name is found: %s\n  %s\n", strings.Join(d.NamePivots, ", "), d.NamePivotNote)
	}
	if len(d.Skipped) > 0 {
		fmt.Fprintf(w, "Not run (%d): %s\n", len(d.Skipped), strings.Join(d.Skipped, "; "))
	}
	fmt.Fprintln(w, "Never analysed, even if it appears in the evidence: "+strings.Join(d.NeverAnalysed, "; ")+".")
	for _, n := range d.Notes {
		fmt.Fprintln(w, "Also: "+n)
	}
	for _, n := range d.SearchNotes {
		fmt.Fprintln(w, "Note: "+n)
	}
	for _, n := range d.Warnings {
		fmt.Fprintln(w, "Warning: "+n)
	}
}
