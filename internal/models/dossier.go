// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

// DossierFact is one line of a person dossier. Every line says where it was read, when, and carries two separate confidences:
// Existence (the thing itself was read: this account, this name, this link) and Attribution (it belongs to the person the dossier
// describes). A strong existence with a weak attribution is normal: an account page can be real and still be someone else's.
type DossierFact struct {
	Kind        string   `json:"kind"` // name | handle | email | website | bio | location | language | created | last_seen | followers | topic | linked | change | package | publication | event | style
	Value       string   `json:"value"`
	Source      string   `json:"source"` // platform or collector
	URL         string   `json:"url,omitempty"`
	Observed    string   `json:"observed,omitempty"` // when ARGUS read it (RFC 3339 date), or the date of the event for events
	Evidence    []string `json:"evidence,omitempty"`
	Existence   float64  `json:"existence"`
	Attribution float64  `json:"attribution"`
	Note        string   `json:"note,omitempty"`
}

// Dossier merges what is known about one resolved person. It is a view over the report: nothing in it is new information.
type Dossier struct {
	Identity int           `json:"identity"`
	Label    string        `json:"label"`
	Score    float64       `json:"score"`
	Weak     bool          `json:"weak,omitempty"`
	Facts    []DossierFact `json:"facts"`
	Avatars  [][]string    `json:"avatar_clusters,omitempty"` // groups of picture addresses with the same or near-same perceptual hash
	Caveats  []string      `json:"caveats,omitempty"`
}
