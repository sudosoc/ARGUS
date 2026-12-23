// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

// PlanDocVersion names the shape of PlanDoc.
const PlanDocVersion = "argus.plan/1"

// PlanDoc is the machine-readable form of "what would be collected" (argus -plan -json). The text plan reads the same
// struct, so the two cannot disagree. It carries which inputs were given, never their values, so it is safe to keep in a CI log.
type PlanDoc struct {
	Version       string          `json:"version"`
	Inputs        []string        `json:"inputs"`                    // which details were typed (names only)
	Collectors    []PlanCollector `json:"collectors"`                // what would run
	NamePivots    []string        `json:"name_pivots,omitempty"`     // collectors that may also run if a name is found
	NamePivotNote string          `json:"name_pivot_note,omitempty"` // what that means
	Skipped       []string        `json:"skipped,omitempty"`         // collectors that cannot run, with the reason
	Notes         []string        `json:"notes,omitempty"`           // what else the run does besides the collectors
	SearchNotes   []string        `json:"search_notes,omitempty"`    // how names and numbers are searched
	Warnings      []string        `json:"warnings,omitempty"`        // e.g. a short or common username
	NeverAnalysed []string        `json:"never_analysed"`            // topics that are never analysed
	Nothing       string          `json:"nothing_sent"`              // always says that planning sends nothing
}

// PlanCollector is one collector in a PlanDoc.
type PlanCollector struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Question    string   `json:"question"`
	Reads       []string `json:"reads"`            // which typed details it uses
	SendsTo     string   `json:"sends_to"`         // who receives them; empty when nothing leaves this machine
	Weight      string   `json:"weight"`           // light | medium | heavy
	OptIn       bool     `json:"opt_in,omitempty"` // copies content: runs only when named
}
