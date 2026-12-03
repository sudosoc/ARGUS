// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sanctions

import (
	"encoding/csv"
	"encoding/xml"
	"io"
	"strings"
)

// parseEU reads the European Union consolidated financial sanctions list (the "FSF" XML export): one sanctionEntity per listed
// person or organisation, each with one or more nameAlias entries and the regulation (programme) it was listed under.
func parseEU(r io.Reader) []Entry {
	var doc struct {
		Entities []struct {
			ID      string `xml:"logicalId,attr"`
			Subject struct {
				Code string `xml:"code,attr"`
			} `xml:"subjectType"`
			Regs []struct {
				Programme string `xml:"programme,attr"`
			} `xml:"regulation"`
			Remark string `xml:"remark"`
			Names  []struct {
				Whole string `xml:"wholeName,attr"`
				First string `xml:"firstName,attr"`
				Last  string `xml:"lastName,attr"`
			} `xml:"nameAlias"`
		} `xml:"sanctionEntity"`
	}
	dec := xml.NewDecoder(r)
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil && len(doc.Entities) == 0 {
		return nil
	}
	var out []Entry
	for _, e := range doc.Entities {
		kind := "entity"
		if strings.EqualFold(e.Subject.Code, "person") {
			kind = "individual"
		}
		var progs []string
		for _, g := range e.Regs {
			if g.Programme != "" {
				progs = append(progs, g.Programme)
			}
		}
		seen := map[string]bool{}
		for i, n := range e.Names {
			name := strings.Join(strings.Fields(n.Whole), " ")
			if name == "" {
				name = strings.Join(strings.Fields(n.First+" "+n.Last), " ")
			}
			if name == "" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			out = append(out, Entry{List: "EU consolidated list", ID: e.ID, Name: name, Alias: i > 0, Kind: kind, Programs: strings.Join(progs, ", "), Remarks: strings.TrimSpace(e.Remark)})
		}
	}
	return out
}

// parseUK reads the UK consolidated list of financial sanctions targets (OFSI "ConList" CSV). The columns are found by their header
// names ("Name 1".."Name 6", "Group ID", "Group Type", "Alias Type", "Regime") rather than by position, because the file starts with
// a report-date line and the column set has changed between releases; if those headers are absent nothing is read.
func parseUK(r io.Reader) []Entry {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	col := map[string]int{}
	var out []Entry
	for {
		rec, err := cr.Read()
		if err != nil {
			break
		}
		if len(col) == 0 {
			for i, h := range rec {
				col[strings.ToLower(strings.TrimSpace(h))] = i
			}
			if _, ok := col["name 6"]; !ok {
				col = map[string]int{} // not the header row yet (the report-date line comes first)
			} else if _, ok := col["group id"]; !ok {
				col = map[string]int{}
			}
			continue
		}
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		var parts []string
		for _, k := range []string{"name 1", "name 2", "name 3", "name 4", "name 5", "name 6"} {
			if v := get(k); v != "" {
				parts = append(parts, v)
			}
		}
		name := strings.Join(parts, " ")
		if name == "" {
			continue
		}
		kind := "entity"
		if strings.EqualFold(get("group type"), "individual") {
			kind = "individual"
		}
		alias := get("alias type") != "" && !strings.Contains(strings.ToLower(get("alias type")), "primary")
		out = append(out, Entry{List: "UK consolidated list", ID: get("group id"), Name: name, Alias: alias, Kind: kind, Programs: get("regime"), Remarks: get("other information")})
	}
	return out
}
