// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// Redaction makes a copy of a report that is safer to share. It replaces e-mail addresses, phone numbers, handles, names and IP
// addresses with consistent pseudonyms ("[email 1]": the same value always gets the same one, so the copy still reads), strips
// protected topics, removes pictures and their hashes, rounds coordinates to about 11 km, drops raw tool output, analyst notes and
// pasted notes. Everything is done on a copy; the original is never touched.
//
// What it does not do: domains and web hosts are kept (a report without them says nothing), a person can still be recognised from
// context, writing or a picture found elsewhere, and a name part shorter than 4 letters is only replaced where it stands alone as a
// field. Redaction lowers exposure; it is not anonymisation, and the export says so.

// RedactPolicy chooses how values are hidden.
type RedactPolicy struct {
	// Mask keeps a hint of each value ("j***@example.org", "+** **** 5678") instead of a numbered pseudonym.
	Mask bool
}

// RedactStats says what was hidden, for the export dialog and the CLI.
type RedactStats struct {
	Counts    map[string]int    `json:"counts"`
	Withheld  int               `json:"protected_topic_texts_withheld"`
	Key       map[string]string `json:"-"` // original -> pseudonym; kept local, never part of an export
	Warning   string            `json:"warning"`
	OriginalD string            `json:"-"`
}

// RedactWarning is shown wherever a redacted copy is offered.
const RedactWarning = "Redaction hides identifiers; it does not make a person anonymous. They may still be recognised from context, writing style, or pictures found elsewhere."

type token struct {
	val  string // lower-case original
	kind string // email | phone | handle | name | ip
	repl string
	// exactOnly tokens are replaced only when they are the whole string (short values would otherwise hit ordinary words).
	exactOnly bool
}

type redactor struct {
	pol    RedactPolicy
	toks   map[string]*token // lower-case original -> token
	n      map[string]int
	stats  *RedactStats
	sorted []*token
}

func (rd *redactor) add(kind, val string) {
	v := strings.ToLower(strings.TrimSpace(val))
	if v == "" || len([]rune(v)) < 2 {
		return
	}
	if _, ok := rd.toks[v]; ok {
		return
	}
	rd.n[kind]++
	t := &token{val: v, kind: kind}
	if rd.pol.Mask {
		t.repl = maskValue(kind, strings.TrimSpace(val))
	} else {
		t.repl = fmt.Sprintf("[%s %d]", map[string]string{"email": "email", "phone": "phone", "handle": "handle", "name": "person", "ip": "ip"}[kind], rd.n[kind])
	}
	switch kind {
	case "handle", "name":
		t.exactOnly = len([]rune(v)) < 4
	}
	rd.toks[v] = t
	rd.stats.Key[strings.TrimSpace(val)] = t.repl
	rd.stats.Counts[kind]++
}

func maskValue(kind, v string) string {
	r := []rune(v)
	switch kind {
	case "email":
		if at := strings.LastIndex(v, "@"); at > 0 {
			return string([]rune(v)[:1]) + "***" + v[at:]
		}
	case "phone":
		d := make([]rune, 0, len(r))
		for _, c := range r {
			if unicode.IsDigit(c) {
				d = append(d, c)
			}
		}
		if len(d) > 4 {
			return "+** **** " + string(d[len(d)-4:])
		}
	case "ip":
		if i := strings.IndexAny(v, ".:"); i > 0 {
			return v[:i] + string(v[i]) + "x"
		}
	case "name":
		var out []string
		for _, w := range strings.Fields(v) {
			out = append(out, string([]rune(w)[:1])+".")
		}
		return strings.Join(out, " ")
	}
	if len(r) <= 2 {
		return "***"
	}
	return string(r[:1]) + "***" + string(r[len(r)-1:])
}

func (rd *redactor) addName(n string) {
	n = strings.TrimSpace(n)
	if n == "" {
		return
	}
	rd.add("name", n)
	if f := strings.Fields(n); len(f) > 1 {
		for _, p := range f {
			if len([]rune(p)) >= 4 {
				if t := rd.toks[strings.ToLower(n)]; t != nil {
					if _, ok := rd.toks[strings.ToLower(p)]; !ok {
						rd.toks[strings.ToLower(p)] = &token{val: strings.ToLower(p), kind: "name", repl: t.repl}
					}
				}
			}
		}
	}
}

func (rd *redactor) addEmail(e string) {
	rd.add("email", e)
	if at := strings.IndexByte(e, '@'); at >= 4 { // the local part usually is a handle
		rd.add("handle", e[:at])
	}
}

func (rd *redactor) collect(r *models.Report) {
	t := r.Target
	rd.addName(t.FullName)
	rd.add("handle", t.Username)
	rd.add("handle", t.Alias)
	for _, a := range t.Aliases {
		rd.add("handle", a)
	}
	if t.Email != "" {
		rd.addEmail(t.Email)
	}
	rd.add("phone", t.Phone)
	rd.add("ip", t.IP)
	for _, e := range r.Entities {
		rd.entity(e.Type, e.Value)
	}
	for _, f := range r.Findings {
		for _, e := range f.Entities {
			rd.entity(e.Type, e.Value)
		}
	}
	for _, id := range r.Identities {
		if !id.Weak {
			rd.addName(id.Label)
		}
		for _, f := range id.Names {
			rd.addName(f.Value)
		}
		for _, f := range id.Emails {
			rd.addEmail(f.Value)
		}
		for _, f := range id.Phones {
			rd.add("phone", f.Value)
		}
		for _, f := range id.Usernames {
			rd.add("handle", f.Value)
		}
		for _, a := range id.Accounts {
			rd.add("handle", a.Handle)
			rd.addName(a.Name)
		}
	}
	for _, a := range r.Accounts {
		rd.add("handle", a.Handle)
		rd.addName(a.Name)
		for _, e := range a.Emails {
			rd.addEmail(e)
		}
		for _, p := range a.Phones {
			rd.add("phone", p)
		}
	}
}

func (rd *redactor) entity(typ, val string) {
	switch typ {
	case models.EntEmail:
		rd.addEmail(val)
	case models.EntPhone:
		rd.add("phone", val)
	case models.EntUsername:
		rd.add("handle", val)
	case models.EntName:
		rd.addName(val)
	case models.EntIP:
		rd.add("ip", val)
	}
}

func isWordRune(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// replaceIn replaces every token in s. Matching is case-insensitive and on word boundaries.
func (rd *redactor) replaceIn(s string) string {
	if s == "" {
		return s
	}
	low := strings.ToLower(s)
	if t, ok := rd.toks[strings.TrimSpace(low)]; ok {
		return t.repl
	}
	for _, t := range rd.sorted {
		if t.exactOnly || !strings.Contains(low, t.val) {
			continue
		}
		var b strings.Builder
		rs, lw := []rune(s), []rune(low)
		tv := []rune(t.val)
		changed := false
		for i := 0; i < len(rs); {
			if i+len(tv) <= len(lw) && string(lw[i:i+len(tv)]) == t.val &&
				(i == 0 || !isWordRune(lw[i-1]) || !isWordRune(tv[0])) &&
				(i+len(tv) == len(lw) || !isWordRune(lw[i+len(tv)]) || !isWordRune(tv[len(tv)-1])) {
				b.WriteString(t.repl)
				i += len(tv)
				changed = true
				continue
			}
			b.WriteRune(rs[i])
			i++
		}
		if changed {
			s = b.String()
			low = strings.ToLower(s)
		}
	}
	return s
}

// dropped fields (pictures and their addresses).
var redactDrop = map[string]bool{"Photo": true, "Photos": true, "Media": true, "Avatars": true, "Image": true}

func (rd *redactor) walk(v reflect.Value) {
	switch v.Kind() {
	case reflect.Ptr:
		if !v.IsNil() {
			rd.walk(v.Elem())
		}
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		c := reflect.New(v.Elem().Type()).Elem()
		c.Set(v.Elem())
		rd.walk(c)
		if v.CanSet() {
			v.Set(c)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			fv := v.Field(i)
			if redactDrop[f.Name] && fv.CanSet() {
				fv.Set(reflect.Zero(fv.Type()))
				continue
			}
			if (f.Name == "Lat" || f.Name == "Lon") && fv.Kind() == reflect.Float64 && fv.CanSet() {
				fv.SetFloat(math.Round(fv.Float()*10) / 10)
				continue
			}
			rd.walk(fv)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			rd.walk(v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		nm := reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, k := range v.MapKeys() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(v.MapIndex(k))
			rd.walk(e)
			nk := k
			if k.Kind() == reflect.String {
				nk = reflect.ValueOf(rd.replaceIn(k.String())).Convert(k.Type())
			}
			nm.SetMapIndex(nk, e)
		}
		v.Set(nm)
	case reflect.String:
		if v.CanSet() {
			v.SetString(rd.replaceIn(v.String()))
		}
	}
}

// Redact returns a redacted copy of r and what was hidden.
func Redact(r *models.Report, p RedactPolicy) (*models.Report, *RedactStats) {
	st := &RedactStats{Counts: map[string]int{}, Key: map[string]string{}, Warning: RedactWarning}
	raw, err := json.Marshal(r)
	cp := &models.Report{}
	if err != nil || json.Unmarshal(raw, cp) != nil {
		return &models.Report{Tool: r.Tool, Version: r.Version}, st // never fall back to the original
	}
	t := cp.Target
	st.Withheld = sensitive.Scrub(cp, t.FullName, t.Username, t.Alias, t.Email, t.Company, t.Location)
	if r.Integrity != nil {
		st.OriginalD = r.Integrity.Digest
	}
	rd := &redactor{pol: p, toks: map[string]*token{}, n: map[string]int{}, stats: st}
	rd.collect(cp)
	for _, t := range rd.toks {
		rd.sorted = append(rd.sorted, t)
	}
	sort.Slice(rd.sorted, func(i, j int) bool {
		if len(rd.sorted[i].val) != len(rd.sorted[j].val) {
			return len(rd.sorted[i].val) > len(rd.sorted[j].val)
		}
		return rd.sorted[i].val < rd.sorted[j].val
	})
	// Things that are removed outright before the pseudonyms are applied.
	cp.Notes, cp.ToolRuns, cp.Photos = nil, nil, nil
	cp.Target.Notes, cp.Target.Files, cp.Target.Links, cp.Target.Coords = "", nil, nil, ""
	var ents []models.Entity
	for _, e := range cp.Entities {
		if e.Type != models.EntImage {
			ents = append(ents, e)
		}
	}
	cp.Entities = ents
	for i := range cp.Findings {
		var fe []models.Entity
		for _, e := range cp.Findings[i].Entities {
			if e.Type != models.EntImage {
				fe = append(fe, e)
			}
		}
		cp.Findings[i].Entities = fe
	}
	for i := range cp.Posts {
		cp.Posts[i].Media = nil
	}
	rd.walk(reflect.ValueOf(cp))
	if cp.Settings == nil {
		cp.Settings = map[string]string{}
	}
	cp.Settings["redacted"] = "true"
	if st.OriginalD != "" {
		cp.Settings["redacted_from"] = st.OriginalD
	}
	cp.Integrity = nil // the copy is not the original: it carries no digest of it
	return cp, st
}

// RenderRedacted renders the report in one format after redacting it.
func RenderRedacted(w io.Writer, r *models.Report, format string, p RedactPolicy) (*RedactStats, error) {
	cp, st := Redact(r, p)
	return st, Render(w, cp, format)
}

// RedactionKeyJSON is the local mapping from pseudonyms back to values. It must stay on the operator's machine.
func (s *RedactStats) RedactionKeyJSON() []byte {
	b, _ := json.MarshalIndent(map[string]any{"note": "Keep this file private: it undoes the redaction.", "pseudonyms": s.Key}, "", "  ")
	return b
}

// Summary is one line for dialogs and the console.
func (s *RedactStats) Summary() string {
	var parts []string
	for _, k := range []string{"email", "phone", "handle", "name", "ip"} {
		if n := s.Counts[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, map[string]string{"email": "e-mails", "phone": "phones", "handle": "handles", "name": "names", "ip": "IP addresses"}[k]))
		}
	}
	out := "masked: " + strings.Join(parts, ", ")
	if len(parts) == 0 {
		out = "nothing to mask"
	}
	if s.Withheld > 0 {
		out += fmt.Sprintf("; %d protected-topic texts removed", s.Withheld)
	}
	return out + ". " + s.Warning
}
