// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package models holds the data structures shared by every layer of argus.
package models

import "strings"

// Target is the set of (all optional) identifiers the operator supplies.
type Target struct {
	FullName string `json:"full_name,omitempty"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Alias    string `json:"alias,omitempty"`    // nickname / known-as / handle variant
	Domain   string `json:"domain,omitempty"`   // domain, website URL or social-profile URL (normalised)
	ASN      string `json:"asn,omitempty"`      // autonomous system number, e.g. AS13335
	Wallet   string `json:"wallet,omitempty"`   // Bitcoin or Ethereum/EVM address
	IP       string `json:"ip,omitempty"`       // IPv4 / IPv6 address
	Company  string `json:"company,omitempty"`  // organisation name
	Location string `json:"location,omitempty"` // city / country; used to focus searches

	// Coords is a "lat,lon" point (decimal degrees) the operator supplied; DateFrom and DateTo bound a
	// period of interest (YYYY-MM-DD). Files are ids of uploaded pictures, documents and videos.
	Coords   string   `json:"coords,omitempty"`
	DateFrom string   `json:"date_from,omitempty"`
	DateTo   string   `json:"date_to,omitempty"`
	Files    []string `json:"files,omitempty"`

	// Aliases are candidate usernames derived by the engine's planner
	// (e-mail local part, name permutations). Never set by the user directly.
	Aliases []string `json:"aliases,omitempty"`

	// Notes is free text the operator pasted (a CV, a LinkedIn page copied from their own
	// browser, a bio). It is parsed into a profile record, never sent anywhere.
	Notes string `json:"notes,omitempty"`

	// Links are profile URLs the operator pasted (LinkedIn, X, GitHub…); set by the planner.
	Links []string `json:"links,omitempty"`

	// Context is what the engine already knows about the person when it follows a lead that is only a name ("handle:sudosoc",
	// "email-domain:acme.example", "employer:Acme", "location:Cairo"). A collector may use it to tell people of the same name apart;
	// it is never typed by the operator and never a reason to run a collector.
	Context []string `json:"context,omitempty"`
}

// IsEmpty reports whether the operator supplied no identifier at all.
// Location alone is only a refinement, so it does not count.
func (t Target) IsEmpty() bool {
	return t.FullName == "" && t.Username == "" && t.Email == "" && t.Phone == "" &&
		t.Domain == "" && t.IP == "" && t.Company == "" && t.Alias == "" && t.ASN == "" && t.Wallet == "" && strings.TrimSpace(t.Notes) == "" && len(t.Files) == 0 && t.Coords == ""
}

// Usernames returns the explicit username followed by derived aliases,
// de-duplicated and in stable order.
func (t Target) Usernames() []string {
	seen := make(map[string]struct{}, len(t.Aliases)+1)
	out := make([]string, 0, len(t.Aliases)+1)
	for _, u := range append([]string{t.Username}, t.Aliases...) {
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}
