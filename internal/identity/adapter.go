// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"crypto/md5" //nolint:gosec // Gravatar identifies accounts by the MD5 of the address
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
)

// ResolveFindings turns every person-like finding into a Record, attaches the
// downloaded pictures' perceptual hashes, and resolves identities.
func ResolveFindings(findings []models.Finding, t models.Target, photos []models.Photo) Result {
	return ResolveFindingsWith(findings, t, photos, Options{})
}

// ResolveFindingsWith is ResolveFindings with the operator's undone merges applied.
func ResolveFindingsWith(findings []models.Finding, t models.Target, photos []models.Photo, opt Options) Result {
	hashes := map[string]uint64{}
	for _, p := range photos {
		if len(p.DHash) == 16 && p.Brand == "" {
			if v, err := strconv.ParseUint(p.DHash, 16, 64); err == nil {
				hashes[p.URL] = v
			}
		}
	}
	a := FromTarget(t)
	var inputs []Input
	for _, f := range findings {
		if f.Status != models.StatusFound && f.Status != models.StatusUncertain {
			continue
		}
		rec, ok := RecordFromFinding(f, a)
		if !ok || f.Details[models.DetailKeptApart] != "" {
			continue
		}
		// a society's, club's or company's page is an account that exists, not a person
		if org, _ := pagecheck.Organisation(rec.Name, rec.Bio, countsOf(f.Details)); org {
			continue
		}
		// backstop: whatever a collector read, a generic page's title is not a name and a site logo is not a face
		judge := pagecheck.StructuredName
		if f.Module == "profilecard" {
			judge = pagecheck.NameFor // read from a page title: the strict gate
		}
		if rec.Name != "" {
			rec.Name = judge(rec.Name, rec.Platform, handlesOf(rec)...)
		}
		for i, n := range rec.AltNames {
			rec.AltNames[i] = judge(n, rec.Platform, handlesOf(rec)...)
		}
		if rec.Photo != "" && pagecheck.Brand(rec.Photo, rec.URL) {
			rec.Photo = ""
		}
		in := Input{Rec: rec, Source: f.Module + ": " + f.Source}
		if h, ok := hashes[rec.Photo]; ok {
			in.PhotoHash, in.HasHash = h, true
		}
		inputs = append(inputs, in)
	}
	res := ResolveWith(inputs, a, opt)
	Link(res.Identities, photos) // other candidates that may be the same person (never merged)
	return res
}

var platformNames = []struct{ prefix, name string }{
	{"GitHub", "GitHub"}, {"GitLab", "GitLab"}, {"Keybase", "Keybase"}, {"npm", "npm"}, {"Hacker News", "Hacker News"},
	{"DEV", "DEV"}, {"Docker Hub", "Docker Hub"}, {"Mastodon", "Mastodon"}, {"Stack Overflow", "Stack Overflow"},
	{"Lichess", "Lichess"}, {"Chess.com", "Chess.com"}, {"Codeforces", "Codeforces"}, {"Codeberg", "Codeberg"},
	{"Hugging Face", "Hugging Face"}, {"Steam", "Steam"}, {"Telegram", "Telegram"}, {"Bluesky", "Bluesky"},
	{"Gravatar", "Gravatar"}, {"Reddit", "Reddit"}, {"crates.io", "crates.io"}, {"Wikipedia", "Wikipedia"},
}

func platformOf(source string) string {
	for _, p := range platformNames {
		if strings.HasPrefix(source, p.prefix) {
			return p.name
		}
	}
	return ""
}

func first(d map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(d[k]); v != "" {
			return v
		}
	}
	return ""
}

// splitList splits "a, b | c" style detail values.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '|' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// notPerson are author names that tools and bots write instead of a person's name.
var notPerson = map[string]bool{"github": true, "root": true, "unknown": true, "admin": true, "user": true, "ubuntu": true, "none": true,
	"your name": true, "name": true, "noreply": true, "bot": true, "dependabot": true, "unknown user": true}

// setNames reads a list of names ("A B, A, ab") into the record: the fullest (most words, then longest) becomes Name when the
// record has none, the rest AltNames. Handles, e-mail addresses and bot names are not people's names and are left out; the
// order is the same on every run.
func setNames(r *models.Record, list string) {
	handles := map[string]bool{}
	for _, u := range r.Usernames {
		if _, h, ok := strings.Cut(u, ":"); ok {
			handles[strings.ToLower(h)] = true
		}
	}
	seen := map[string]bool{}
	var names []string
	for _, n := range splitList(list) {
		k := strings.ToLower(n)
		words := len(strings.Fields(n))
		if seen[k] || notPerson[k] || strings.ContainsAny(n, "@<>") || (words == 1 && handles[k]) {
			continue
		}
		seen[k] = true
		names = append(names, n)
	}
	sort.SliceStable(names, func(i, j int) bool {
		wi, wj := len(strings.Fields(names[i])), len(strings.Fields(names[j]))
		if wi != wj {
			return wi > wj
		}
		if len(names[i]) != len(names[j]) {
			return len(names[i]) > len(names[j])
		}
		return names[i] < names[j]
	})
	if r.Name == "" && len(names) > 0 {
		r.Name, names = names[0], names[1:]
	}
	for _, n := range names {
		if !strings.EqualFold(n, r.Name) {
			r.AltNames = append(r.AltNames, n)
		}
	}
}

func emailFromVia(via string) string {
	if strings.HasPrefix(via, "email:") {
		return strings.ToLower(strings.TrimPrefix(via, "email:"))
	}
	return ""
}

// RecordFromFinding converts a finding into a person Record when it describes
// a profile. Findings that already carry a Record are used as is; the account's
// public numbers and its verified/private marks are taken from the finding's
// details when the record does not carry them (collectors that only write details).
func RecordFromFinding(f models.Finding, a Anchors) (models.Record, bool) {
	r, ok := recordFromFinding(f, a)
	if !ok {
		return r, false
	}
	if f.Category == "profile" || f.Category == "identity" || f.Category == "posts" || f.Record != nil {
		r.Stats = models.MergeStats(models.MergeStats(nil, r.Stats), models.StatsFromDetails(f.Details))
		r.Verified = r.Verified || f.Details["verified"] == "yes"
		r.Private = r.Private || strings.HasPrefix(f.Details["private"], "yes")
	}
	return r, true
}

func recordFromFinding(f models.Finding, a Anchors) (models.Record, bool) {
	if f.Record != nil {
		r := *f.Record
		if r.Platform == "" {
			r.Platform = f.Source
		}
		if r.URL == "" {
			r.URL = f.URL
		}
		if r.Name != "" && r.NameKind == "" && f.Module == "profilecard" {
			r.NameKind = "title" // read from the page's own title or card, not from a name field
		}
		return r, true
	}
	d := f.Details
	switch {
	case f.Module == "profiles" && f.Category == "profile":
		return profileRecord(f), true

	case f.Module == "footprint" && f.Source == "Gravatar profile":
		r := models.Record{Platform: "Gravatar", URL: f.URL, Self: true, Photo: d["avatar"],
			Name: first(d, "full name", "display name"), Location: d["location"], Bio: d["about"]}
		if u := d["username"]; u != "" {
			r.Usernames = append(r.Usernames, "gravatar:"+u)
		}
		for _, acct := range splitList(d["linked accounts"]) {
			if dom, user, ok := strings.Cut(acct, ": "); ok {
				r.Usernames = append(r.Usernames, strings.ToLower(strings.TrimSuffix(dom, ".com"))+":"+user)
			}
		}
		r.Websites = splitList(d["websites"])
		r.Emails = emailOf(f, a, d["md5"])
		return r, true

	case f.Module == "footprint" && strings.HasPrefix(f.Source, "GitHub account publishing"):
		r := models.Record{Platform: "GitHub", URL: f.URL, Self: true, Emails: emailOf(f, a, "")}
		for _, l := range splitList(d["logins"]) {
			r.Usernames = append(r.Usernames, "github:"+l)
		}
		return r, true

	case f.Module == "footprint" && strings.HasPrefix(f.Source, "Git commits authored"):
		r := models.Record{Platform: "GitHub", URL: f.URL, Self: true, Emails: emailOf(f, a, "")}
		for _, l := range splitList(d["GitHub logins"]) {
			r.Usernames = append(r.Usernames, "github:"+l)
		}
		setNames(&r, d["author names used"])
		if r.Name != "" {
			r.NameKind = "commit"
		}
		return r, true

	case f.Module == "domain" && strings.HasPrefix(f.Source, "WHOIS / RDAP"):
		r := models.Record{Platform: "WHOIS", URL: f.URL}
		for _, k := range []string{"registrant", "administrative", "technical"} {
			if v := d[k]; v != "" {
				parts := strings.Split(v, " · ")
				if len(parts) > 0 && r.Name == "" {
					r.Name = parts[0]
				}
				for _, p := range parts[1:] {
					if strings.Contains(p, "@") {
						r.Emails = append(r.Emails, strings.ToLower(p))
					}
				}
			}
		}
		if r.Name == "" && len(r.Emails) == 0 {
			return r, false
		}
		return r, true
	}
	return models.Record{}, false
}

// emailOf finds the e-mail a footprint finding is about: the pivot lead it
// was found through, or the supplied e-mail (checked against the Gravatar hash
// when one is given).
func emailOf(f models.Finding, a Anchors, md5hex string) []string {
	if e := emailFromVia(f.Via); e != "" {
		return []string{e}
	}
	if a.Email == "" {
		return nil
	}
	if md5hex != "" {
		sum := md5.Sum([]byte(strings.ToLower(strings.TrimSpace(a.Email)))) //nolint:gosec
		if hex.EncodeToString(sum[:]) != md5hex {
			return nil
		}
	}
	return []string{strings.ToLower(a.Email)}
}

func profileRecord(f models.Finding) models.Record {
	d := f.Details
	plat := platformOf(f.Source)
	if plat == "" {
		plat = strings.TrimSuffix(strings.Fields(f.Source + " ")[0], ":")
	}
	r := models.Record{Platform: plat, URL: f.URL, Self: true,
		Name:     first(d, "name", "full name", "real name", "display name"),
		Location: first(d, "location"), Photo: d["avatar"],
		Bio: first(d, "bio", "summary", "about", "description")}
	if c := strings.TrimPrefix(strings.TrimSpace(d["company"]), "@"); c != "" {
		r.Employers = append(r.Employers, c)
	}
	if w := first(d, "website", "websites"); w != "" {
		r.Websites = append(r.Websites, splitList(w)...)
	}
	if e := first(d, "public email"); e != "" {
		r.Emails = append(r.Emails, strings.ToLower(e))
	}
	for _, e := range splitList(d["maintainer e-mail"]) {
		r.Emails = append(r.Emails, strings.ToLower(e))
	}
	for _, e := range splitList(d["commit e-mails"]) {
		if at := strings.IndexByte(e, ' '); at > 0 {
			e = e[:at]
		}
		r.Emails = append(r.Emails, strings.ToLower(e))
	}
	if h := d["handle"]; h != "" {
		r.Usernames = append(r.Usernames, strings.ToLower(plat)+":"+h)
	}
	if t := d["twitter"]; t != "" {
		r.Usernames = append(r.Usernames, "twitter:"+strings.TrimPrefix(t, "@"))
	}
	if g := d["github"]; g != "" {
		r.Usernames = append(r.Usernames, "github:"+g)
	}
	// Keybase: "twitter: foo, github: bar, dns: example.org"
	for _, p := range splitList(d["cryptographically verified accounts"]) {
		kind, val, ok := strings.Cut(p, ": ")
		if !ok {
			continue
		}
		switch kind {
		case "dns", "generic_web_site":
			r.Websites = append(r.Websites, val)
		default:
			r.Usernames = append(r.Usernames, kind+":"+val)
		}
	}
	if r.Name != "" {
		r.NameKind = nameKindOf(d["name source"])
	}
	// a list of commit author names: every name counts (the fullest becomes the record's name), none is dropped or glued together
	named := r.Name != ""
	setNames(&r, d["commit author names"])
	if !named && r.Name != "" {
		r.NameKind = "commit"
	}
	if u, err := url.Parse(r.URL); err == nil && u.Host == "" {
		r.URL = ""
	}
	return r
}

// handlesOf lists the handles a record carries, so a handle is never read as a person's name.
func handlesOf(r models.Record) []string {
	var out []string
	for _, u := range r.Usernames {
		if _, h, ok := strings.Cut(u, ":"); ok {
			out = append(out, h)
		}
	}
	return out
}

// nameKindOf maps a collector's "name source" note to the kind of source: a README or profile field is the owner's own words,
// a page title is a title, a commit author line is a commit.
func nameKindOf(src string) string {
	s := strings.ToLower(src)
	switch {
	case strings.Contains(s, "commit"):
		return "commit"
	case strings.Contains(s, "title") || strings.Contains(s, "page"):
		return "title"
	}
	return "profile"
}

// countsOf picks the audience counts out of a finding's details.
func countsOf(d map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"followers", "subscribers", "members", "likes"} {
		if v := d[k]; v != "" {
			out[k] = v
		}
	}
	return out
}
