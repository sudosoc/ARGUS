// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

// Signal classes: how a piece of account evidence can be produced. The class decides how signals combine (see package correlate).
const (
	ClassOwner     = "owner"     // something only the account's owner can set up: each account naming the other, a shared key, a shared e-mail
	ClassCopyable  = "copyable"  // something anyone can copy in a minute: name, picture, handle, bio, a link to a public page
	ClassBehaviour = "behaviour" // a habit visible in the posts: writing style, the same text on both, the hours of activity
)

// SignalClass says which class a CorrSignal kind belongs to ("" for "against").
func SignalClass(kind string) string {
	switch kind {
	case "cross-reference", "identifier":
		return ClassOwner
	case "username", "related-username", "image", "link", "name":
		return ClassCopyable
	case "writing", "cross-post", "time-profile":
		return ClassBehaviour
	}
	return ""
}

// ScoreCap says that a group of signals was held at a ceiling when a pair was scored, in a code the interface can word.
type ScoreCap struct {
	Code    string   `json:"code"`           // copy-cap | behaviour-cap
	Args    []string `json:"args,omitempty"` // for copy-cap: the signal kinds, the uncapped and the capped percentage
	Group   string   `json:"group"`          // the signal class that was capped
	Raw     float64  `json:"raw"`            // the group's combined weight before the ceiling
	Capped  float64  `json:"capped"`         // after it
	English string   `json:"text,omitempty"` // the sentence in English
}

// Need is one piece of evidence that would raise a pair that is not listed (or listed only weakly), worked out by scoring the
// pair again with that evidence added: Gain and Reaches come from the real scoring rules, not from a table.
type Need struct {
	Kind    string   `json:"kind"`    // cross-reference | image | identifier | link
	Gain    float64  `json:"gain"`    // how much the score would rise
	Score   float64  `json:"score"`   // the score it would have
	Reaches string   `json:"reaches"` // the verdict it would have: weak | possible | likely | same
	Module  string   `json:"module"`  // the collector that can look for it ("" = by hand)
	Cost    string   `json:"cost"`    // light | medium | heavy (plan weight of that collector), "manual" when no collector can
	Code    string   `json:"code"`    // stable code of the advice: need-cross-reference, need-image, need-identifier, need-link
	Args    []string `json:"args,omitempty"`
	How     string   `json:"how"` // in English
}

// NearMiss is a pair of accounts that is NOT listed as a correlation, with the reason and the cheapest evidence that would change that.
type NearMiss struct {
	A       string       `json:"a"`
	B       string       `json:"b"`
	Score   float64      `json:"score"`           // what the evidence found so far is worth
	Signals []CorrSignal `json:"signals"`         // what was found
	Dropped string       `json:"dropped"`         // handle-only | below-listing
	Why     string       `json:"why"`             // in English
	Needs   []Need       `json:"needs,omitempty"` // cheapest first
}

// Contradiction is a disagreement between two pieces of evidence about one person, found by a fixed rule. It is not a verdict:
// every one carries the most likely innocent explanation and a way to check.
type Contradiction struct {
	Kind     string   `json:"kind"`     // creation-date | time-zone | language | co-presence | name-handle-email
	Severity string   `json:"severity"` // low | medium | high
	A        string   `json:"a"`        // account key, photo url or identity label the first claim is about
	B        string   `json:"b,omitempty"`
	Code     string   `json:"code"`           // stable code, e.g. contra-creation-after-claim
	Args     []string `json:"args,omitempty"` // values for the code
	Why      string   `json:"why"`            // in English
	Innocent string   `json:"innocent"`       // the likely harmless explanation, in English
	Check    string   `json:"check"`          // what to look at, in English
	Evidence []string `json:"evidence,omitempty"`
}

// HealthSlot is one thing a case can know about its best-matching person.
type HealthSlot struct {
	ID      string `json:"id"`
	Label   string `json:"label"`  // English
	State   string `json:"state"`  // known | weak | unknown
	Weight  int    `json:"weight"` // out of 100 across all slots
	Sources int    `json:"sources"`
	Note    string `json:"note,omitempty"`
}

// HealthStep is the cheapest way to fill a slot that is not known yet.
type HealthStep struct {
	Slot    string  `json:"slot"`
	Text    string  `json:"text"`              // English
	Module  string  `json:"module,omitempty"`  // the collector to run, when one can
	Cost    string  `json:"cost,omitempty"`    // light | medium | heavy
	OptIn   bool    `json:"opt_in,omitempty"`  // the collector copies content and runs only when the operator ticks it
	Offered bool    `json:"offered,omitempty"` // already waiting among the report's offers
	Blocked string  `json:"blocked,omitempty"` // why it cannot be had (a sign-in wall…)
	Value   float64 `json:"value"`             // slot weight divided by cost: the order of the list
}

// Health says how much a case knows and what is the cheapest next step.
type Health struct {
	Score int          `json:"score"` // 0-100: weighted share of known slots (a weak slot counts half)
	Trust int          `json:"trust"` // 0-100: share of the known weight backed by two or more independent sources
	Slots []HealthSlot `json:"slots"`
	Next  []HealthStep `json:"next,omitempty"`
}

// Analysis is what the analysis stage derives on top of the resolved people and accounts. Nothing here is collected.
type Analysis struct {
	NearMisses     []NearMiss      `json:"near_misses,omitempty"`
	Contradictions []Contradiction `json:"contradictions,omitempty"`
	Health         *Health         `json:"health,omitempty"`
}
