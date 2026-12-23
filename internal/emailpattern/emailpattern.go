// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package emailpattern works out how a company writes its staff e-mail addresses from addresses that were already found in public
// sources, by checking which pattern turns each known person's name into that address's local part. It only reads what the report
// already holds; it sends nothing anywhere and never claims a derived address exists.
package emailpattern

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Pattern is one way of writing a local part.
type Pattern struct {
	Name  string // "first.last"
	Build func(first, last string) string
}

// Patterns are the common ones, most common first.
var Patterns = []Pattern{
	{"first.last", func(f, l string) string { return f + "." + l }},
	{"firstlast", func(f, l string) string { return f + l }},
	{"flast", func(f, l string) string { return f[:1] + l }},
	{"first", func(f, l string) string { return f }},
	{"first_last", func(f, l string) string { return f + "_" + l }},
	{"f.last", func(f, l string) string { return f[:1] + "." + l }},
	{"firstl", func(f, l string) string { return f + l[:1] }},
	{"last.first", func(f, l string) string { return l + "." + f }},
	{"last", func(f, l string) string { return l }},
	{"first-last", func(f, l string) string { return f + "-" + l }},
}

func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, strings.ToLower(s))
	if err != nil {
		out = strings.ToLower(s)
	}
	var b strings.Builder
	for _, r := range out {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ascii is true for a non-empty a-z word. Other scripts have no single spelling in an address, and the patterns cut the first
// letter by bytes, so a name in Arabic or Chinese is not turned into one.
func ascii(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// Split returns the first and last name of a full name ("Layla Amr Hassan" → layla, hassan); both are lower-case letters only.
func Split(full string) (first, last string, ok bool) {
	w := strings.Fields(full)
	if len(w) < 2 {
		return "", "", false
	}
	first, last = fold(w[0]), fold(w[len(w)-1])
	return first, last, ascii(first) && ascii(last)
}

// Result is the pattern that explained the most addresses.
type Result struct {
	Pattern  string
	Matched  int      // addresses it explained
	Examples []string // "Name → address"
	Tried    int      // addresses that had a known name to test
}

// Infer tests every pattern against each (address, name) pair on the domain and returns the best one, which must explain at least
// one address. emails are full addresses; names are people already known to the report.
func Infer(domain string, emails, names []string) (Result, bool) {
	domain = strings.ToLower(domain)
	locals := map[string]string{}
	for _, e := range emails {
		e = strings.ToLower(strings.TrimSpace(e))
		if i := strings.LastIndex(e, "@"); i > 0 && e[i+1:] == domain {
			locals[e[:i]] = e
		}
	}
	type nm struct{ full, f, l string }
	var people []nm
	for _, n := range names {
		if f, l, ok := Split(n); ok {
			people = append(people, nm{n, f, l})
		}
	}
	best := Result{}
	score := map[string]*Result{}
	sorted := make([]string, 0, len(locals))
	for local := range locals {
		sorted = append(sorted, local)
	}
	sort.Strings(sorted) // map order must not change which examples are shown
	for _, local := range sorted {
		addr := locals[local]
		for _, pat := range Patterns {
			for _, p := range people {
				if pat.Build(p.f, p.l) != local {
					continue
				}
				r := score[pat.Name]
				if r == nil {
					r = &Result{Pattern: pat.Name}
					score[pat.Name] = r
				}
				r.Matched++ // an address counts once for a pattern, however many people share the name
				if len(r.Examples) < 4 {
					r.Examples = append(r.Examples, p.full+" → "+addr)
				}
				break
			}
		}
	}
	order := make([]string, 0, len(score))
	for k := range score {
		order = append(order, k)
	}
	sort.Strings(order)
	rank := map[string]int{}
	for i, p := range Patterns {
		rank[p.Name] = i
	}
	for _, k := range order {
		r := score[k]
		if r.Matched > best.Matched || (r.Matched == best.Matched && best.Matched > 0 && rank[k] < rank[best.Pattern]) {
			best = *r
		}
	}
	if best.Matched == 0 {
		return Result{}, false
	}
	best.Tried = len(locals)
	return best, true
}

// Apply writes the address a person would have under pattern, for a lead the operator can check; it is never verified by ARGUS.
func Apply(pattern, domain, fullName string) (string, bool) {
	f, l, ok := Split(fullName)
	if !ok {
		return "", false
	}
	for _, p := range Patterns {
		if p.Name == pattern {
			return p.Build(f, l) + "@" + strings.ToLower(domain), true
		}
	}
	return "", false
}
