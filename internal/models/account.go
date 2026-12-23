// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import "time"

// Evidence records one thing ARGUS fetched and how: enough to find it again and to check that a stored copy was not altered.
type Evidence struct {
	ID        string    `json:"id"`               // e1, e2…: how findings and accounts refer to it
	Kind      string    `json:"kind"`             // page | api | tool
	URL       string    `json:"url"`              // what was asked for
	Final     string    `json:"final,omitempty"`  // where it ended up after redirects
	FetchedAt time.Time `json:"fetched_at"`       // when the page was read
	Status    int       `json:"status,omitempty"` // HTTP status
	Access    string    `json:"access"`           // ok | not_found | sign_in | challenge | rate_limited | blocked | timeout | network | unsafe | too_large
	SHA256    string    `json:"sha256,omitempty"` // of the body that was read
	Bytes     int       `json:"bytes,omitempty"`
	Cached    bool      `json:"cached,omitempty"` // served from ARGUS's short-lived cache, not fetched again
	Module    string    `json:"module,omitempty"` // the collector that asked
	Note      string    `json:"note,omitempty"`
}

// Link is an address a profile lists, classified.
type Link struct {
	URL      string `json:"url"`
	Kind     string `json:"kind"`               // own-site | social | shortener | store | other
	Resolved string `json:"resolved,omitempty"` // where a shortened address leads
	Source   string `json:"source,omitempty"`   // bio | link page | rel=me | site
}

// Claimed is another account that a profile (or the site it links to) says is the same person's.
type Claimed struct {
	Platform  string `json:"platform"`
	Handle    string `json:"handle"`
	URL       string `json:"url,omitempty"`
	Via       string `json:"via"`                 // where the claim was read: bio text, link page, rel=me, a verified site
	Confirmed bool   `json:"confirmed,omitempty"` // the page the claim is on links back to the account (so the owner of both stated it)
}

// Change is something that differs between two readings of the same public profile.
type Change struct {
	Field string `json:"field"` // name | bio | photo | links | visibility
	Old   string `json:"old,omitempty"`
	New   string `json:"new,omitempty"`
	From  string `json:"from"` // date of the earlier reading
	To    string `json:"to"`   // date of the later reading
}

// Activity describes when an account published, from the posts that were copied.
type Activity struct {
	Posts          int     `json:"posts"`
	First          string  `json:"first,omitempty"`
	Last           string  `json:"last,omitempty"`
	PerWeek        float64 `json:"per_week,omitempty"`
	LongestGapDays int     `json:"longest_gap_days,omitempty"`
	PeakHourUTC    int     `json:"peak_hour_utc"`
	Hours          [24]int `json:"hours"`
	EngagementRate float64 `json:"engagement_rate,omitempty"` // (average likes + replies) / followers, where both are known
	AvgLikes       float64 `json:"avg_likes,omitempty"`
	AvgReplies     float64 `json:"avg_replies,omitempty"`
}

// Account is everything ARGUS gathered from public pages about one account on one platform.
type Account struct {
	Key      string            `json:"key"` // platform:handle, lower case
	Platform string            `json:"platform"`
	Handle   string            `json:"handle"`
	URL      string            `json:"url,omitempty"`
	Name     string            `json:"name,omitempty"`
	Bio      string            `json:"bio,omitempty"`
	Photo    string            `json:"photo,omitempty"`
	Numbers  map[string]string `json:"numbers,omitempty"` // followers, following, posts, subscribers…
	IDs      map[string]string `json:"ids,omitempty"`     // public identifiers the page shows: numeric ids, Steam id…
	Created  string            `json:"created,omitempty"`
	Verified bool              `json:"verified,omitempty"`
	Private  bool              `json:"private,omitempty"`
	Emails   []string          `json:"emails,omitempty"`
	Phones   []string          `json:"phones,omitempty"`
	Links    []Link            `json:"links,omitempty"`
	Claimed  []Claimed         `json:"claimed,omitempty"`
	Sources  []string          `json:"sources,omitempty"`  // findings it was read from
	Evidence []string          `json:"evidence,omitempty"` // evidence ids
	Activity *Activity         `json:"activity,omitempty"`
	TopTags  []Labelled        `json:"top_tags,omitempty"`
	TopMen   []Labelled        `json:"top_mentions,omitempty"`
	Changes  []Change          `json:"changes,omitempty"`
	Seen     int               `json:"seen,omitempty"` // how many earlier readings of this profile are on file
	Org      string            `json:"org,omitempty"`  // why the page looks like an organisation (a society, club, company), not a person; such an account is kept but never linked to a person
}

// CorrSignal is one reason two accounts may belong to the same person.
type CorrSignal struct {
	Kind   string  `json:"kind"`            // username | related-username | image | link | cross-reference | writing | identifier | name | cross-post | against
	Weight float64 `json:"weight"`          // how convincing it would be alone (0-1); for "against", how much it lowers the result
	Class  string  `json:"class,omitempty"` // owner | copyable | behaviour (SignalClass): how it combines with the others
	Source string  `json:"source"`          // where each side was read: finding sources and evidence ids
	Reason string  `json:"reason"`          // in words
}

// Correlation says how likely two accounts are one person's, and why. Similarity alone is not proof of identity.
type Correlation struct {
	A       string       `json:"a"` // account keys
	B       string       `json:"b"`
	Score   float64      `json:"score"`
	Verdict string       `json:"verdict"` // same | likely | possible | weak
	Signals []CorrSignal `json:"signals"`
	Caveat  string       `json:"caveat"`
	Caps    []ScoreCap   `json:"caps,omitempty"` // ceilings applied to groups of signals a copier could also produce
}

// Relation is a public connection between accounts or channels: one mentions, replies to, forwards, tags or links to the other.
type Relation struct {
	From  string `json:"from"` // account key
	To    string `json:"to"`   // account key (the other end need not have been collected)
	Kind  string `json:"kind"` // mention | reply | forward | tag | link
	Count int    `json:"count"`
	Last  string `json:"last,omitempty"`
	Via   string `json:"via,omitempty"` // an example post address
}
