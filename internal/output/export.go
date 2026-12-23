// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Export writes the report in each requested format ("json", "csv", "txt")
// into dir and returns the created paths. Files are 0600: reports contain PII.
func Export(r *models.Report, dir, base string, formats []string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range formats {
		f = strings.ToLower(strings.TrimSpace(f))
		var (
			write func(io.Writer, *models.Report) error
		)
		switch f {
		case "json":
			write = writeJSON
		case "csv":
			write = writeCSV
		case "txt":
			write = writeTXT
		case "html":
			write = writeHTML
		case "graphml":
			write = writeGraphML
		case "stix":
			write = writeSTIX
		case "entities":
			write = writeEntitiesCSV
		case "pdf":
			write = writePDF
		case "misp":
			write = writeMISP
		case "spiderfoot":
			write = writeSpiderFoot
		case "maltego":
			write = writeMaltego
		case "md", "markdown":
			f = "md"
			write = writeMarkdown
		case "sql":
			write = writeSQL
		case "evidence":
			write = writeEvidence
		case "accounts":
			write = writeAccountsCSV
		case "timeline":
			write = writeTimelineCSV
		case "brief":
			write = writeBriefPDF
		case "case", "casemd":
			f = "case"
			write = writeCaseMD
		case "casehtml":
			write = writeCaseHTML
		case "casepdf":
			write = writeCasePDF
		case "privacy":
			write = writePrivacyJSON
		case "privacymd":
			write = writePrivacyMD
		case "":
			continue
		default:
			return paths, fmt.Errorf("unknown format %q (%s)", f, Formats)
		}
		_, ext, _ := ContentType(f)
		p := filepath.Join(dir, base+"."+ext)
		fh, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return paths, err
		}
		err = write(fh, r)
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return paths, fmt.Errorf("%s: %w", p, err)
		}
		paths = append(paths, p)
	}
	// The complete output of every external tool, one file each, next to the report.
	if len(r.ToolRuns) > 0 && len(formats) > 0 {
		tp, err := writeToolRuns(r, dir, base)
		if err != nil {
			return paths, err
		}
		paths = append(paths, tp...)
	}
	return paths, nil
}

// writeToolRuns saves each tool run's full output as <base>.tools/NN-tool.txt (0600).
func writeToolRuns(r *models.Report, dir, base string) ([]string, error) {
	td := filepath.Join(dir, base+".tools")
	if err := os.MkdirAll(td, 0o700); err != nil {
		return nil, err
	}
	var out []string
	for i, tr := range r.ToolRuns {
		name := fmt.Sprintf("%02d-%s.txt", i+1, safeName(tr.Tool))
		var b strings.Builder
		if tr.Command != "" {
			fmt.Fprintf(&b, "$ %s\n", tr.Command)
		}
		if tr.Error != "" {
			fmt.Fprintf(&b, "# error: %s\n", tr.Error)
		}
		if tr.Truncated {
			b.WriteString("# NOTE: the tool printed more than the capture limit; this file is the captured part\n")
		}
		b.WriteString("\n" + tr.Output)
		if tr.Stderr != "" {
			b.WriteString("\n\n--- stderr ---\n" + tr.Stderr)
		}
		p := filepath.Join(td, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
			return out, err
		}
		out = append(out, p)
	}
	return out, nil
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func writeJSON(w io.Writer, r *models.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

func writeCSV(w io.Writer, r *models.Report) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"module", "source", "category", "url", "status", "confidence", "details", "timestamp"})
	for _, f := range r.Findings {
		details, _ := json.Marshal(f.Details)
		_ = cw.Write([]string{
			csvSafe(f.Module), csvSafe(f.Source), csvSafe(f.Category), csvSafe(f.URL),
			string(f.Status), fmt.Sprintf("%.2f", f.Confidence),
			csvSafe(string(details)), f.Timestamp.Format(time.RFC3339),
		})
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe neutralises spreadsheet formula injection: scraped content is
// attacker-controlled and these files get opened in Excel.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeTXT(w io.Writer, r *models.Report) error {
	var b strings.Builder
	line := strings.Repeat("=", 64)
	fmt.Fprintf(&b, "%s\n %s v%s — reconnaissance report\n%s\n", line, r.Tool, r.Version, line)
	fmt.Fprintf(&b, "Started : %s\nFinished: %s\n", r.StartedAt.Format(time.RFC1123), r.FinishedAt.Format(time.RFC1123))
	if r.Interrupted {
		b.WriteString("NOTE    : run was interrupted; results are partial\n")
	}

	b.WriteString("\nTARGET\n")
	for _, kv := range [][2]string{
		{"Full name", r.Target.FullName}, {"Username", r.Target.Username}, {"Email", r.Target.Email},
		{"Phone", r.Target.Phone}, {"Domain", r.Target.Domain}, {"IP address", r.Target.IP},
		{"Company", r.Target.Company}, {"Location", r.Target.Location},
		{"Derived aliases", strings.Join(r.Target.Aliases, ", ")},
	} {
		if kv[1] != "" {
			fmt.Fprintf(&b, "  %-16s %s\n", kv[0]+":", kv[1])
		}
	}

	if len(r.Entities) > 0 {
		fmt.Fprintf(&b, "\nDISCOVERED ENTITIES (%d)\n", len(r.Entities))
		for _, e := range r.Entities {
			strong := " "
			if e.Strong {
				strong = "*"
			}
			fmt.Fprintf(&b, "  %s %-9s %-40s <- %s\n", strong, e.Type, e.Value, e.Source)
		}
		b.WriteString("  (* = strong lead, followed automatically)\n")
	}

	if g := r.Geo; g != nil {
		b.WriteString("\nLOCATION ANALYSIS\n")
		if g.Consensus != "" {
			fmt.Fprintf(&b, "  most likely : %s\n", g.Consensus)
		}
		if g.Conflict != "" {
			fmt.Fprintf(&b, "  conflict    : %s\n", g.Conflict)
		}
		if g.TZ != nil {
			fmt.Fprintf(&b, "  timezone    : %s (confidence %.0f%%, %d events)\n", g.TZ.Shown(), g.TZ.Confidence*100, g.TZ.Events)
		}
		for _, p := range g.Points {
			fmt.Fprintf(&b, "  - [%s/%s] %s -> %.4f,%.4f  (trust %.0f%%)  %s\n", p.Kind, p.Precision, p.Label, p.Lat, p.Lon, p.Weight*100, strings.Join(p.Sources, "; "))
		}
		for _, n := range g.Notes {
			fmt.Fprintf(&b, "  note: %s\n", n)
		}
	}
	if len(r.Notes) > 0 {
		b.WriteString("\nANALYST NOTES\n")
		keys := make([]string, 0, len(r.Notes))
		for k := range r.Notes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  [%s]\n    %s\n", noteTitle(k), strings.ReplaceAll(r.Notes[k], "\n", "\n    "))
		}
	}

	b.WriteString("\nMODULES\n")
	for _, m := range r.Modules {
		name := m.Name
		if m.Via != "" {
			name += " <- " + m.Via
		}
		fmt.Fprintf(&b, "  %-10s checked=%d found=%d errors=%d (%.1fs)", name, m.Checked, m.Found, m.Errors, float64(m.DurationMS)/1000)
		if m.Error != "" {
			fmt.Fprintf(&b, " ERROR: %s", m.Error)
		}
		b.WriteByte('\n')
	}

	byCat := map[string][]models.Finding{}
	for _, f := range r.Hits() {
		byCat[f.Module+"/"+orDefault(f.Category, "other")] = append(byCat[f.Module+"/"+orDefault(f.Category, "other")], f)
	}
	keys := make([]string, 0, len(byCat))
	for k := range byCat {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	fmt.Fprintf(&b, "\nFINDINGS (%d)\n", len(r.Hits()))
	for _, k := range keys {
		fmt.Fprintf(&b, "\n  [%s]\n", k)
		for _, f := range byCat[k] {
			mark := "+"
			if f.Status != models.StatusFound {
				mark = "?"
			}
			fmt.Fprintf(&b, "   %s %s  (%.0f%%)\n", mark, f.Source, f.Confidence*100)
			if f.URL != "" {
				fmt.Fprintf(&b, "       %s\n", f.URL)
			}
			if f.Via != "" {
				fmt.Fprintf(&b, "       via %s\n", f.Via)
			}
			for _, l := range detailLines(f.Details, 0) {
				fmt.Fprintf(&b, "       %s\n", l)
			}
		}
	}
	if len(r.Failures) > 0 {
		fmt.Fprintf(&b, "\nCOVERAGE GAPS — %d checks could not be completed (absence of a result is NOT evidence of absence)\n", len(r.Failures))
		for _, f := range r.Failures {
			fmt.Fprintf(&b, "  - %s / %s: %s\n", f.Module, f.Source, f.Error)
		}
	}
	if len(r.ToolRuns) > 0 {
		fmt.Fprintf(&b, "\nRAW TOOL OUTPUT — the complete output of %d tool runs (full text in the JSON report and the .tools folder)\n", len(r.ToolRuns))
		for _, tr := range r.ToolRuns {
			note := ""
			if tr.Truncated {
				note = "  [capture limit reached]"
			}
			fmt.Fprintf(&b, "  - %s: %d bytes%s\n", tr.Tool, len(tr.Output), note)
		}
	}
	if len(r.Settings) > 0 {
		keys := make([]string, 0, len(r.Settings))
		for k := range r.Settings {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("\nRUN SETTINGS\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "  %-18s %s\n", k+":", r.Settings[k])
		}
	}
	if r.Integrity != nil {
		fmt.Fprintf(&b, "\nINTEGRITY  %s  %s\n  (digest of target + entities + findings; recompute from the JSON report to verify)\n", r.Integrity.Algorithm, r.Integrity.Digest)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Render writes the report in one format ("json", "csv" or "txt") to w.
func Render(w io.Writer, r *models.Report, format string) error {
	switch strings.ToLower(format) {
	case "json":
		return writeJSON(w, r)
	case "csv":
		return writeCSV(w, r)
	case "txt":
		return writeTXT(w, r)
	case "html":
		return writeHTML(w, r)
	case "graphml":
		return writeGraphML(w, r)
	case "stix":
		return writeSTIX(w, r)
	case "entities":
		return writeEntitiesCSV(w, r)
	case "pdf":
		return writePDF(w, r)
	case "misp":
		return writeMISP(w, r)
	case "spiderfoot":
		return writeSpiderFoot(w, r)
	case "maltego":
		return writeMaltego(w, r)
	case "md", "markdown":
		return writeMarkdown(w, r)
	case "sql":
		return writeSQL(w, r)
	case "evidence":
		return writeEvidence(w, r)
	case "accounts":
		return writeAccountsCSV(w, r)
	case "timeline":
		return writeTimelineCSV(w, r)
	case "brief":
		return writeBriefPDF(w, r)
	case "case", "casemd":
		return writeCaseMD(w, r)
	case "casehtml":
		return writeCaseHTML(w, r)
	case "casepdf":
		return writeCasePDF(w, r)
	case "privacy":
		return writePrivacyJSON(w, r)
	case "privacymd":
		return writePrivacyMD(w, r)
	}
	return fmt.Errorf("unknown format %q (%s)", format, Formats)
}

// Formats lists the report formats.
const Formats = "json, csv, txt, html, pdf, graphml, stix, entities, misp, spiderfoot, maltego, md, sql, evidence, accounts, timeline, brief, case, casehtml, casepdf, privacy, privacymd"

// ContentType returns the MIME type and file extension for a format.
func ContentType(format string) (mime, ext string, ok bool) {
	switch strings.ToLower(format) {
	case "json":
		return "application/json", "json", true
	case "csv":
		return "text/csv", "csv", true
	case "txt":
		return "text/plain", "txt", true
	case "html":
		return "text/html", "html", true
	case "graphml":
		return "application/graphml+xml", "graphml", true
	case "stix":
		return "application/stix+json", "stix.json", true
	case "entities":
		return "text/csv", "entities.csv", true
	case "pdf":
		return "application/pdf", "pdf", true
	case "misp":
		return "application/json", "misp.json", true
	case "spiderfoot":
		return "text/csv", "spiderfoot.csv", true
	case "maltego":
		return "text/csv", "maltego.csv", true
	case "md", "markdown":
		return "text/markdown", "md", true
	case "sql":
		return "application/sql", "sql", true
	case "evidence":
		return "application/json", "evidence.json", true
	case "accounts":
		return "text/csv", "accounts.csv", true
	case "timeline":
		return "text/csv", "timeline.csv", true
	case "brief":
		return "application/pdf", "brief.pdf", true
	case "case", "casemd":
		return "text/markdown", "case.md", true
	case "casehtml":
		return "text/html", "case.html", true
	case "casepdf":
		return "application/pdf", "case.pdf", true
	case "privacy":
		return "application/json", "privacy.json", true
	case "privacymd":
		return "text/markdown", "privacy.md", true
	}
	return "", "", false
}

// noteTitle turns a note key ("identity", "finding:people|ORCID|url") into
// something readable.
func noteTitle(k string) string {
	switch {
	case k == "identity":
		return "About the best match"
	case strings.HasPrefix(k, "finding:"):
		return "Finding: " + strings.ReplaceAll(strings.TrimPrefix(k, "finding:"), "|", " / ")
	}
	return k
}
