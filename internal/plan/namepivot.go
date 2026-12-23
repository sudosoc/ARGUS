// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

// NamePivotModules are the collectors that may run on a person's name the run found, not typed: when a profile that ties to what you
// entered states a name that two platforms agree on (or the owner wrote on their own page), the name is searched with these, carrying
// the place, employer and handles already known so people of the same name can be told apart. Opt-in collectors never follow.
var NamePivotModules = []string{"people", "records", "mentions", "dorks", "sanctions"}

// namePivotNeedsChoice are collectors that run on a found name only when the operator chose them by name: a sanctions check on a name
// that nobody typed is an accusation-shaped search, so it is never added silently.
var namePivotNeedsChoice = map[string]bool{"sanctions": true}

// NamePivotFor returns the collectors that may run if a name is found, given the collectors the question chose (empty = no restriction,
// the command-line default). Nothing here runs unless a name is found and is corroborated; the plan lists it so it is not a surprise.
func NamePivotFor(chosen []string) []string {
	has := map[string]bool{}
	for _, c := range chosen {
		has[c] = true
	}
	var out []string
	for _, m := range NamePivotModules {
		if len(chosen) > 0 && !has[m] || len(chosen) == 0 && namePivotNeedsChoice[m] {
			continue
		}
		out = append(out, m)
	}
	return out
}

// NamePivotNote says in one sentence what the name pivot does, for the plan step.
const NamePivotNote = "If a profile that ties to what you entered states a person's name (written by the owner, or the same on two platforms), these collectors may also search that name, with the place, employer and handles already known to tell people of that name apart. Common or single-source names are only offered, never followed, and nothing found by name is merged into the person by the name alone."

// NamePivotChoice is one collector offered in the plan step under "If a name is found".
type NamePivotChoice struct {
	Name     string `json:"name"`
	Selected bool   `json:"selected"` // ticked by default: the question includes it (a sanctions check is never ticked for the operator)
}

// NamePivotChoices lists the collectors that may search a name found during the run, for the plan step's tick boxes. The operator's ticks
// travel back as the run's NameModules; nothing outside this list can run on a found name, and nothing runs unless a name is found.
func NamePivotChoices(g Goal) []NamePivotChoice {
	var out []NamePivotChoice
	for _, m := range NamePivotModules {
		out = append(out, NamePivotChoice{Name: m, Selected: g.Includes(m) && !namePivotNeedsChoice[m]})
	}
	return out
}
