// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/models"
)

// writePDF prints the HTML report with the local Chrome / Chromium / Edge.
func writePDF(w io.Writer, r *models.Report) error {
	bin, err := browser.Find()
	if err != nil {
		return fmt.Errorf("pdf needs a local browser: %w (the html format can be printed to PDF by hand)", err)
	}
	dir, err := os.MkdirTemp("", "argus-pdf-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	htmlPath, pdfPath := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.pdf")
	fh, err := os.OpenFile(htmlPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = writeHTML(fh, r)
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := browser.PrintPDF(context.Background(), bin, htmlPath, pdfPath); err != nil {
		return err
	}
	data, err := os.ReadFile(pdfPath)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// kv is one entity of the flat view that MISP, SpiderFoot and Maltego share. Besides the value it keeps what the report knows about it:
// how sure the finding that produced it was, which evidence ids it rests on, when it was found and which collector found it.
type kv struct {
	typ, val, source string
	module           string
	conf             float64
	evidence         []string
	ts               time.Time
}

// flatEntities lists the target's inputs plus every discovered entity.
func flatEntities(r *models.Report) []kv {
	var out []kv
	seen := map[string]bool{}
	// What produced each entity: the most confident finding, the union of the evidence ids, the earliest time.
	type prov struct {
		module   string
		conf     float64
		evidence map[string]bool
		ts       time.Time
	}
	pv := map[string]*prov{}
	for _, f := range r.Findings {
		for _, e := range f.Entities {
			k := e.Type + "\x00" + strings.ToLower(strings.TrimSpace(e.Value))
			p := pv[k]
			if p == nil {
				p = &prov{evidence: map[string]bool{}}
				pv[k] = p
			}
			if f.Confidence > p.conf || p.module == "" {
				p.conf, p.module = f.Confidence, f.Module
			}
			for _, id := range f.EvidenceIDs {
				p.evidence[id] = true
			}
			if !f.Timestamp.IsZero() && (p.ts.IsZero() || f.Timestamp.Before(p.ts)) {
				p.ts = f.Timestamp
			}
		}
	}
	add := func(t, v, s string) {
		if v = strings.TrimSpace(v); v == "" || seen[t+"\x00"+strings.ToLower(v)] {
			return
		}
		seen[t+"\x00"+strings.ToLower(v)] = true
		e := kv{typ: t, val: v, source: s}
		switch p := pv[t+"\x00"+strings.ToLower(v)]; {
		case s == "input":
			e.module, e.conf, e.ts = "input", 1, r.StartedAt
		case p != nil:
			e.module, e.conf, e.ts = p.module, p.conf, p.ts
			for id := range p.evidence {
				e.evidence = append(e.evidence, id)
			}
			sort.Slice(e.evidence, func(i, j int) bool { return evNum(e.evidence[i]) < evNum(e.evidence[j]) })
		}
		if e.ts.IsZero() {
			e.ts = r.FinishedAt // when it was found is unknown: the end of the run is the earliest it can have been known
		}
		out = append(out, e)
	}
	t := r.Target
	for _, p := range [][2]string{{models.EntName, t.FullName}, {models.EntUsername, t.Username}, {models.EntUsername, t.Alias}, {models.EntEmail, t.Email},
		{models.EntPhone, t.Phone}, {models.EntDomain, t.Domain}, {models.EntIP, t.IP}, {models.EntOrg, t.Company}, {models.EntLocation, t.Location}} {
		add(p[0], p[1], "input")
	}
	for _, e := range r.Entities {
		add(e.Type, e.Value, e.Source)
	}
	for _, id := range r.Identities {
		if id.Weak {
			continue
		}
		add(models.EntName, id.Label, "identity resolution")
		break
	}
	if g := r.Geo; g != nil && len(g.Clusters) > 0 {
		add(models.EntLocation, g.Clusters[0].Label, "location analysis")
	}
	return out
}

func (e kv) note() string {
	s := "argus: " + e.source
	if e.module != "" && e.module != "input" {
		s += fmt.Sprintf("; confidence %d%%", clampPct(e.conf))
	}
	if len(e.evidence) > 0 {
		s += "; evidence " + strings.Join(e.evidence, ",")
	}
	return s
}

type mispTag struct {
	Name string `json:"name"`
}

// writeMISP emits a MISP event (import with "Add event > Import from MISP format").
func writeMISP(w io.Writer, r *models.Report) error {
	type attr struct {
		UUID      string    `json:"uuid"`
		Type      string    `json:"type"`
		Category  string    `json:"category"`
		Value     string    `json:"value"`
		Comment   string    `json:"comment,omitempty"`
		ToIDS     bool      `json:"to_ids"`
		FirstSeen string    `json:"first_seen,omitempty"`
		Tag       []mispTag `json:"Tag,omitempty"`
	}
	var attrs []attr
	for _, e := range flatEntities(r) {
		a := attr{Value: e.val, Comment: e.note(), Category: "Other", Type: "text", UUID: uuidV5(argusNS, "misp-attr|"+e.typ+"|"+strings.ToLower(e.val))}
		if !e.ts.IsZero() {
			a.FirstSeen = e.ts.UTC().Format("2006-01-02T15:04:05.000000-0700")
		}
		if e.module != "input" && e.module != "" {
			a.Tag = []mispTag{{Name: fmt.Sprintf(`argus:confidence="%d"`, clampPct(e.conf))}}
			if e.conf < 0.5 {
				a.Tag = append(a.Tag, mispTag{Name: "argus:unverified"})
			}
		}
		switch e.typ {
		case models.EntEmail:
			a.Type, a.Category = "email", "Social network"
		case models.EntDomain:
			a.Type, a.Category = "domain", "Network activity"
		case models.EntIP:
			a.Type, a.Category = "ip-dst", "Network activity"
		case models.EntURL, models.EntImage:
			a.Type, a.Category = "url", "Network activity"
		case models.EntPhone:
			a.Type, a.Category = "phone-number", "Social network"
		case models.EntUsername:
			a.Type, a.Category = "text", "Social network"
			a.Comment = "username; " + a.Comment
		case models.EntName:
			a.Type, a.Category = "text", "Person"
			a.Comment = "person name; " + a.Comment
		}
		attrs = append(attrs, a)
	}
	ev := map[string]any{"Event": map[string]any{
		"uuid": uuidV5(argusNS, "misp-event|"+r.Target.FullName+"|"+r.Target.Username+"|"+r.Target.Email+"|"+r.Target.Domain+"|"+stixTime(r.StartedAt)),
		"Tag":  []mispTag{{Name: "tlp:amber"}, {Name: "argus:public-sources-only"}},
		"info": "argus: " + strings.TrimSpace(r.Target.FullName+" "+r.Target.Username+" "+r.Target.Email+" "+r.Target.Domain),
		"date": r.StartedAt.Format("2006-01-02"), "threat_level_id": "4", "analysis": "0", "distribution": "0", "Attribute": attrs}}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(ev)
}

// writeSpiderFoot emits SpiderFoot's CSV column layout so results can be
// compared with or loaded next to a SpiderFoot scan.
func writeSpiderFoot(w io.Writer, r *models.Report) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Updated", "Type", "Module", "Source", "F/P", "Data"})
	for _, e := range flatEntities(r) {
		t := map[string]string{models.EntEmail: "EMAILADDR", models.EntDomain: "DOMAIN_NAME", models.EntIP: "IP_ADDRESS", models.EntPhone: "PHONE_NUMBER",
			models.EntUsername: "USERNAME", models.EntName: "HUMAN_NAME", models.EntURL: "LINKED_URL_EXTERNAL", models.EntImage: "LINKED_URL_EXTERNAL",
			models.EntLocation: "GEOINFO", models.EntOrg: "COMPANY_NAME"}[e.typ]
		if t == "" {
			continue
		}
		mod := "argus"
		if e.module != "" {
			mod += "_" + e.module
		}
		_ = cw.Write([]string{e.ts.UTC().Format("2006-01-02 15:04:05"), t, mod, csvSafe(e.source), "0", csvSafe(e.val)})
	}
	cw.Flush()
	return cw.Error()
}

// writeMaltego emits a CSV for Maltego's "Import Graph from Table" wizard,
// with Maltego's entity type names in the first column.
func writeMaltego(w io.Writer, r *models.Report) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Entity Type", "Value", "Notes", "Confidence", "Evidence"})
	for _, e := range flatEntities(r) {
		t := map[string]string{models.EntEmail: "maltego.EmailAddress", models.EntDomain: "maltego.Domain", models.EntIP: "maltego.IPv4Address",
			models.EntPhone: "maltego.PhoneNumber", models.EntUsername: "maltego.Alias", models.EntName: "maltego.Person", models.EntURL: "maltego.URL",
			models.EntImage: "maltego.Image", models.EntLocation: "maltego.Location", models.EntOrg: "maltego.Organization"}[e.typ]
		if t == "" {
			continue
		}
		conf := ""
		if e.module != "input" && e.module != "" {
			conf = fmt.Sprint(clampPct(e.conf))
		}
		_ = cw.Write([]string{t, csvSafe(e.val), csvSafe("found by " + e.source), conf, strings.Join(e.evidence, " ")})
	}
	cw.Flush()
	return cw.Error()
}
