// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import "time"

// Decision is what the analyst decided about one open question of a case (an account, a merge, a lead). It is the human's
// verdict, labelled with its date. ARGUS never scores from it and it never changes a confidence figure; the only effect
// is that a "keep apart" verdict is also an identity split, so the resolver keeps those two records in different people.
type Decision struct {
	Kind    string    `json:"kind"`            // account | merge | lead | person
	Ref     string    `json:"ref"`             // Account.Key, RecordRef.Key, Offer.Value or Identity primary label
	Ref2    string    `json:"ref2,omitempty"`  // the second record key of a merge
	Verdict string    `json:"verdict"`         // confirm | reject | apart | defer
	At      time.Time `json:"at"`              // set by the server
	Note    string    `json:"note,omitempty"`  // the analyst's words
	Label   string    `json:"label,omitempty"` // what it was, for lists and reports
}

// Decision verdicts and kinds the server accepts.
const (
	VerdictConfirm = "confirm"
	VerdictReject  = "reject"
	VerdictApart   = "apart"
	VerdictDefer   = "defer"
)
