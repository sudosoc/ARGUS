// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

// Record is one candidate profile of *a* person, as published by one source
// (a LinkedIn page, an ORCID record, a GitHub profile…). Records are the raw
// material of identity resolution: they are clustered into identities, so
// that facts about different people who merely share a name or a handle are
// never blended into one profile.
type Record struct {
	Platform  string            `json:"platform"` // "LinkedIn", "ORCID", "GitHub", "Website", "CV"…
	URL       string            `json:"url,omitempty"`
	Name      string            `json:"name,omitempty"`
	AltNames  []string          `json:"alt_names,omitempty"` // other names the same source states (a commit author list names a person under several spellings)
	Headline  string            `json:"headline,omitempty"`  // job title / tagline
	Employers []string          `json:"employers,omitempty"`
	Roles     []string          `json:"roles,omitempty"`
	Location  string            `json:"location,omitempty"`
	Emails    []string          `json:"emails,omitempty"`
	Phones    []string          `json:"phones,omitempty"`
	Usernames []string          `json:"usernames,omitempty"` // "platform:handle"
	Websites  []string          `json:"websites,omitempty"`
	Photo     string            `json:"photo,omitempty"`
	Education []string          `json:"education,omitempty"`
	Interests []string          `json:"interests,omitempty"`
	Bio       string            `json:"bio,omitempty"`
	IDs       map[string]string `json:"ids,omitempty"`       // unique identifiers: orcid, wikidata, linkedin, github, openalex…
	Self      bool              `json:"self,omitempty"`      // authored by the person themself (a profile / CV / home page), not a third-party record
	NameKind  string            `json:"name_kind,omitempty"` // where Name was read: profile (a name field the owner filled in) | title (a page or payment title) | commit (a commit author line)
	// Stats are the public numbers the page shows about the account, under the stable keys of StatKeys (followers, following,
	// posts, repos…), as the page writes them ("1.2K", "1234"). Only what the platform shows to anyone is kept.
	Stats    map[string]string `json:"stats,omitempty"`
	Verified bool              `json:"verified,omitempty"` // the platform marks the account as verified
	Private  bool              `json:"private,omitempty"`  // the account is private: only its card is public
}

// SSHKeyKind starts the Record.IDs kind under which a public SSH key is recorded ("ssh key " + the base64 part of its SHA256
// fingerprint; the value is the whole fingerprint). Each key is its own kind, so an account keeps all its keys and two records
// share a kind exactly when they share the key. Only the key's owner can add a public key to an account, so the identity and
// correlation stages treat a shared key as one of the strongest links.
const SSHKeyKind = "ssh key "

// Fact is one attribute value of an identity together with its provenance.
type Fact struct {
	Value     string   `json:"value"`
	Sources   []string `json:"sources"`             // platforms that state it
	Confirmed bool     `json:"confirmed,omitempty"` // stated by two or more independent platforms
	Self      bool     `json:"self,omitempty"`      // at least one source is the person's own profile
	Trust     float64  `json:"trust,omitempty"`     // 0-1: combined reliability of the sources that state it
	Kind      string   `json:"kind,omitempty"`      // for a name: profile | title | commit (best-ranked source type that states it)
	Note      string   `json:"note,omitempty"`      // e.g. a name borrowed from another account that shares the handle and was not merged
}

// RecordRef points from an identity back to a contributing record.
type RecordRef struct {
	Platform string `json:"platform"`
	URL      string `json:"url,omitempty"`
	Source   string `json:"source"` // "module: finding source"
	Self     bool   `json:"self,omitempty"`
	Key      string `json:"key,omitempty"` // stable id of the record, used to undo a merge
}

// Merge is one piece of evidence that joined two records into one person.
type Merge struct {
	A        int     `json:"a"`        // index into the identity's Records
	B        int     `json:"b"`        // index into the identity's Records
	Kind     string  `json:"kind"`     // identifier | picture | name
	Strength float64 `json:"strength"` // 0-1: how much the evidence alone is worth
	Reason   string  `json:"reason"`   // what the two records share, in words
	// Code and Args say Reason as a code and its values (see identity.MergeCodes), so the interface can word it in any language.
	Code string   `json:"code,omitempty"`
	Args []string `json:"args,omitempty"`
}

// Split is a merge the operator undid: the two records are never put in one person again.
type Split struct {
	A string `json:"a"` // RecordRef.Key
	B string `json:"b"`
}

// Identity is one resolved person: a cluster of records judged to describe the
// same individual, scored against the identifiers the operator supplied.
type Identity struct {
	ID        int      `json:"id"`
	Label     string   `json:"label"`
	Score     float64  `json:"score"` // 0–1: how well this person matches what the operator gave
	Primary   bool     `json:"primary,omitempty"`
	Weak      bool     `json:"weak,omitempty"`      // matched only by a shared handle: an unnamed single account, probably someone else
	Matched   []string `json:"matched,omitempty"`   // which supplied identifiers it matches
	Reasons   []string `json:"reasons,omitempty"`   // why its records were linked
	Merges    []Merge  `json:"merges,omitempty"`    // the evidence behind each link, with the records it joins
	Conflicts []string `json:"conflicts,omitempty"` // attributes its sources disagree on

	Names     []Fact `json:"names,omitempty"`
	Headlines []Fact `json:"headlines,omitempty"`
	Employers []Fact `json:"employers,omitempty"`
	Locations []Fact `json:"locations,omitempty"`
	Education []Fact `json:"education,omitempty"`
	Interests []Fact `json:"interests,omitempty"`
	Emails    []Fact `json:"emails,omitempty"`
	Phones    []Fact `json:"phones,omitempty"`
	Usernames []Fact `json:"usernames,omitempty"`
	Websites  []Fact `json:"websites,omitempty"`

	Photos  []string          `json:"photos,omitempty"`
	Bio     string            `json:"bio,omitempty"`
	IDs     map[string]string `json:"ids,omitempty"`
	Docs    []string          `json:"documents,omitempty"` // CV / resume URLs
	Records []RecordRef       `json:"records"`
	Related []Related         `json:"related,omitempty"` // other people who may be the same individual

	// Accounts is one summary per account the person's records were read from: the card and the posts reader of the same
	// Instagram address become one entry. Cases saved before it existed have none; the interface then falls back to the facts.
	Accounts []AccountSummary `json:"accounts,omitempty"`
	// Notes are the reasons in Reasons that are not merges (a duplicate demoted, a name borrowed), as codes the interface words in
	// the reader's language. Merges carry their own codes.
	Notes []Reason `json:"notes,omitempty"`
}

// Reason is a sentence as a code and its values, so the interface can word it in any language. The English text stays beside it.
type Reason struct {
	Code string   `json:"code"`
	Args []string `json:"args,omitempty"`
}

// AccountSummary is what the readers of one account say about it, merged: a profile card and a posts reader of the same address are
// one account. Every value is what the account's own public page or public interface shows; nothing is inferred.
type AccountSummary struct {
	Platform  string            `json:"platform"`
	Handle    string            `json:"handle,omitempty"`
	URL       string            `json:"url,omitempty"`
	Name      string            `json:"name,omitempty"` // the display name, when the account sets one (never the handle)
	Headline  string            `json:"headline,omitempty"`
	Bio       string            `json:"bio,omitempty"`
	Photo     string            `json:"photo,omitempty"`
	Location  string            `json:"location,omitempty"`
	Employers []string          `json:"employers,omitempty"`
	Education []string          `json:"education,omitempty"`
	Websites  []string          `json:"websites,omitempty"` // links the account lists
	Stats     map[string]string `json:"stats,omitempty"`    // StatKeys
	Verified  bool              `json:"verified,omitempty"`
	Private   bool              `json:"private,omitempty"`
	Self      bool              `json:"self,omitempty"`    // read from the account's own page, not a third party's record
	Readers   []string          `json:"readers,omitempty"` // "module: source" of every reading merged into it
}

// Related says that another resolved person may be the same individual (a second account, an alias).
// Identities stay separate: this is a lead to check, never a merge.
type Related struct {
	ID      int      `json:"id"`
	Label   string   `json:"label"`
	Verdict string   `json:"verdict"` // same | likely | possible
	Score   float64  `json:"score"`
	Why     []string `json:"why,omitempty"`
	Missing []string `json:"missing,omitempty"` // the strong evidence that would settle it and is not there
}

// Comparison is the evidence for and against two resolved people being the same individual.
type Comparison struct {
	A        int           `json:"a"`
	B        int           `json:"b"`
	ALabel   string        `json:"a_label"`
	BLabel   string        `json:"b_label"`
	Verdict  string        `json:"verdict"` // same | likely | possible | unlikely
	Score    float64       `json:"score"`   // 0-1, how likely they are one person, from the signals below
	Signals  []Signal      `json:"signals"`
	Photos   []PhotoPair   `json:"photos,omitempty"`
	Missing  []string      `json:"missing,omitempty"`  // the strong evidence that is not there (no link between the profiles, no shared identifier…)
	Advice   []string      `json:"advice,omitempty"`   // what would settle it
	Accounts []Correlation `json:"accounts,omitempty"` // account-to-account correlations between the two people (see Report.Correlations)
}

// Signal is one observation that raises or lowers the likelihood.
type Signal struct {
	Name   string  `json:"name"`
	Effect string  `json:"effect"` // for | against | note
	Weight float64 `json:"weight,omitempty"`
	Detail string  `json:"detail"`
}

// PhotoPair is the closest pair of pictures between two people.
type PhotoPair struct {
	A        string `json:"a"`
	B        string `json:"b"`
	Distance int    `json:"distance"` // differing bits of a 64-bit fingerprint
	Kind     string `json:"kind"`     // identical | near | similar
}
