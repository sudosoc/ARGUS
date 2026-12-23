// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// The case report is the reader-friendly export: a cover, a summary, then every claim followed by its evidence ids, its confidence and
// its caveat, what was not checked, the cited pages, and a glossary that keeps three questions apart: does it exist, does it belong
// to the subject, is it the same person. The report body is English like the other Go-generated output.

type caseSection struct {
	Title   string
	Intro   []string
	Header  []string
	Rows    [][]string
	Bullets []string
}

type caseDoc struct {
	Title    string
	Cover    [][2]string
	Sections []caseSection
}

var evIDRe = regexp.MustCompile(`\be\d+\b`)

func pct(f float64) string { return fmt.Sprintf("%d%%", clampPct(f)) }

func idsOf(s ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		for _, id := range evIDRe.FindAllString(x, -1) {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return evNum(out[i]) < evNum(out[j]) })
	return out
}

func evNum(id string) int {
	n := 0
	fmt.Sscanf(strings.TrimPrefix(id, "e"), "%d", &n)
	return n
}

func evCell(ids []string) string {
	if len(ids) == 0 {
		return "no page record"
	}
	return strings.Join(ids, ", ")
}

func caseLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func buildCase(r0 *models.Report) *caseDoc {
	r, withheld := cloneScrubbedN(r0)
	t := r.Target
	d := &caseDoc{Title: "Case report"}
	for _, kv := range [][2]string{{"Name", t.FullName}, {"Username", t.Username}, {"Alias", t.Alias}, {"E-mail", t.Email}, {"Phone", t.Phone}, {"Domain", t.Domain},
		{"IP address", t.IP}, {"Company", t.Company}, {"Location", t.Location}, {"Wallet", t.Wallet}} {
		if strings.TrimSpace(kv[1]) != "" {
			d.Cover = append(d.Cover, [2]string{"Subject as typed: " + kv[0], kv[1]})
		}
	}
	goal := r.Settings["goal"]
	if goal == "" {
		goal = "everything that applies"
	}
	d.Cover = append(d.Cover, [2]string{"Question (goal)", goal},
		[2]string{"Run", r.StartedAt.UTC().Format("2006-01-02 15:04 UTC") + " to " + r.FinishedAt.UTC().Format("15:04 UTC")},
		[2]string{"Tool", strings.TrimSpace("SUDOSOC ARGUS " + r.Version)})
	if r.Integrity != nil {
		d.Cover = append(d.Cover, [2]string{"Run digest (sha256)", r.Integrity.Digest},
			[2]string{"Tamper-evidence", "Sign the case file with `argus -sign FILE` for a keyed manifest that `argus -verify-case` can check."})
	}
	d.Cover = append(d.Cover, [2]string{"Method", "Public data only. No sign-in, no cookies, no CAPTCHA or limit evasion. Similarity is never proof of identity."})

	// Executive summary.
	sum := caseSection{Title: "Executive summary"}
	if in := r.Insights; in != nil && in.Brief.Headline != "" {
		b := in.Brief
		sum.Intro = append(sum.Intro, b.Headline+" (assessment: "+b.Level+")")
		sum.Intro = append(sum.Intro, b.Paragraphs...)
		for _, s := range b.Strengths {
			sum.Bullets = append(sum.Bullets, "Supports: "+s)
		}
		for _, s := range b.Concerns {
			sum.Bullets = append(sum.Bullets, "Caution: "+s)
		}
	} else {
		sum.Intro = append(sum.Intro, "No summary was produced for this case.")
	}
	sum.Intro = append(sum.Intro, fmt.Sprintf("%d positive findings, %d accounts read, %d pages recorded as evidence, %d candidate people.", len(r.Hits()), len(r.Accounts), len(r.Evidence), len(r.Identities)))
	d.Sections = append(d.Sections, sum)

	// Claims.
	cited := map[string]bool{}
	cl := caseSection{Title: "Claims, each with its evidence", Header: []string{"Claim", "Kind", "Exists", "Belongs / likelihood", "Evidence", "Caveat"},
		Intro: []string{"“Exists” is how sure ARGUS is that the page or record is real. “Belongs” is how well it matches the subject you typed. They are different questions; see the glossary."}}
	cite := func(ids []string) string {
		for _, id := range ids {
			cited[id] = true
		}
		return evCell(ids)
	}
	maxRows := 600
	for _, dos := range r.Dossiers {
		who := dos.Label
		if who == "" {
			who = "unnamed profile"
		}
		for _, f := range dos.Facts {
			if len(cl.Rows) >= maxRows {
				break
			}
			cav := f.Note
			if dos.Weak {
				cav = strings.TrimSpace("Matched only by a shared handle: probably someone else. " + cav)
			}
			if cav == "" {
				cav = "Stated by the source; not independently checked."
			}
			stmt := fmt.Sprintf("%s: %s (%s; candidate: %s)", f.Kind, caseLine(f.Value, 160), f.Source, who)
			cl.Rows = append(cl.Rows, []string{stmt, "page says", pct(f.Existence), pct(f.Attribution), cite(idsOf(f.Evidence...)), cav})
		}
	}
	for _, c := range r.Correlations {
		if c.Verdict == "weak" || len(cl.Rows) >= maxRows+200 {
			continue
		}
		var src, why []string
		for _, s := range c.Signals {
			src = append(src, s.Source)
			why = append(why, s.Kind)
		}
		verb := map[string]string{"same": "are very likely", "likely": "are likely", "possible": "may"}[c.Verdict]
		stmt := fmt.Sprintf("Accounts %s and %s %s to be one person's (signals: %s)", c.A, c.B, verb, strings.Join(why, ", "))
		if c.Verdict == "possible" {
			stmt = fmt.Sprintf("Accounts %s and %s may be one person's (signals: %s)", c.A, c.B, strings.Join(why, ", "))
		}
		cav := c.Caveat
		if cav == "" {
			cav = "Similarity is not proof of identity."
		}
		cl.Rows = append(cl.Rows, []string{stmt, "same person?", "—", pct(c.Score), cite(idsOf(src...)), cav})
	}
	for _, in := range r.Inferences {
		cl.Rows = append(cl.Rows, []string{caseLine(in.Statement, 240), "inference", "—", pct(in.Confidence), cite(idsOf(strings.Join(in.Evidence, " "))), in.Caveat})
	}
	if len(cl.Rows) == 0 {
		cl.Intro = append(cl.Intro, "No claims were assembled for this case.")
	} else if len(cl.Rows) >= maxRows {
		cl.Intro = append(cl.Intro, fmt.Sprintf("The first %d claims are listed; the JSON report has all of them.", maxRows))
	}
	d.Sections = append(d.Sections, cl)

	// Not checked.
	nc := caseSection{Title: "What was not checked"}
	if c := r.Coverage; c != nil && c.Checks > 0 {
		nc.Bullets = append(nc.Bullets, fmt.Sprintf("%d of %d checks gave no answer: %d because the site refuses automated readers (bot check, sign-in wall, 403; ARGUS does not get past these), %d because the site no longer exists, %d for other reasons (timeouts, DNS, 429/5xx) that may be worth another try.", c.Failed, c.Checks, c.ByDesign, c.Dead, c.Real))
	}
	nc.Bullets = append(nc.Bullets, "A missing result is not proof that nothing exists.")
	if n := len(r.Offers); n > 0 {
		nc.Bullets = append(nc.Bullets, fmt.Sprintf("%d leads were found and not followed (collector not chosen, or several people matched); they are offered in the case.", n))
	}
	nc.Bullets = append(nc.Bullets, r.Skipped...)
	if withheld > 0 {
		nc.Bullets = append(nc.Bullets, fmt.Sprintf("%d texts that touch protected topics were withheld from this report.", withheld))
	}
	nc.Bullets = append(nc.Bullets, "Never analysed, even if it appears in the evidence: "+strings.Join(sensitive.Categories, "; ")+".")
	d.Sections = append(d.Sections, nc)

	// Evidence cited.
	ev := caseSection{Title: "Evidence cited", Header: []string{"Id", "Address", "Read at (UTC)", "Status", "Access", "SHA-256 (first 16)"}}
	for _, e := range r.Evidence {
		if !cited[e.ID] {
			continue
		}
		h := e.SHA256
		if len(h) > 16 {
			h = h[:16]
		}
		u := e.URL
		if e.Final != "" && e.Final != e.URL {
			u += " → " + e.Final
		}
		ev.Rows = append(ev.Rows, []string{e.ID, caseLine(u, 200), e.FetchedAt.UTC().Format(time.RFC3339), fmt.Sprint(e.Status), e.Access, h})
	}
	if len(ev.Rows) == 0 {
		ev.Intro = []string{"No claim in this report cites a recorded page. Reads through public APIs are not always recorded as pages."}
	} else {
		ev.Intro = []string{fmt.Sprintf("%d of %d recorded pages are cited above. The full list is in the evidence export.", len(ev.Rows), len(r.Evidence))}
	}
	d.Sections = append(d.Sections, ev)

	d.Sections = append(d.Sections, caseSection{Title: "Glossary", Bullets: []string{
		"Exists — the page or record was seen. A percentage says how sure ARGUS is that it is real (not a soft 404, parked page or sign-up wall).",
		"Belongs — how well the page or record matches the subject you typed. A real page can belong to a different person with the same name or handle.",
		"Same person — the resolver's or the correlation's verdict that two records or accounts are one individual. It needs a strong signal (a shared identifier, a statement by the owner, a two-way link); similarity alone is only a lead.",
		"Lead — something found that points to another place to look. It is not a finding until it is followed and checked.",
		"Unverified hit — a username hit reported by an outside tool that ARGUS could not confirm with its own check; capped at 45%.",
		"Confirmed — stated by two or more independent platforms, or backed by a verified link.",
		"Candidate — a person assembled from public records. Candidates are never claims that someone “is” anyone.",
	}})
	return d
}

func mdCell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ").Replace(strings.TrimSpace(s))
}

func writeCaseMD(w io.Writer, r *models.Report) error {
	d := buildCase(r)
	var b strings.Builder
	b.WriteString("# " + d.Title + "\n\n")
	for _, kv := range d.Cover {
		fmt.Fprintf(&b, "- **%s:** %s\n", kv[0], strings.ReplaceAll(kv[1], "\n", " "))
	}
	b.WriteString("\n")
	for _, s := range d.Sections {
		b.WriteString("## " + s.Title + "\n\n")
		for _, p := range s.Intro {
			b.WriteString(strings.TrimSpace(p) + "\n\n")
		}
		if len(s.Rows) > 0 {
			b.WriteString("| " + strings.Join(s.Header, " | ") + " |\n|" + strings.Repeat("---|", len(s.Header)) + "\n")
			for _, row := range s.Rows {
				cells := make([]string, len(row))
				for i, c := range row {
					cells[i] = mdCell(c)
				}
				b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
			}
			b.WriteString("\n")
		}
		for _, x := range s.Bullets {
			b.WriteString("- " + strings.ReplaceAll(x, "\n", " ") + "\n")
		}
		if len(s.Bullets) > 0 {
			b.WriteString("\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

var caseTmpl = template.Must(template.New("case").Parse(`<!doctype html><html><head><meta charset="utf-8"><title>{{.Title}}</title><style>
@page{size:A4;margin:14mm}
body{font:10pt/1.45 -apple-system,Segoe UI,Helvetica,Arial,sans-serif;color:#111;margin:0}
h1{font-size:20pt;margin:0 0 6pt}h2{font-size:12.5pt;margin:16pt 0 4pt;border-bottom:1px solid #888;padding-bottom:2pt}
.cover{border:1px solid #444;padding:8pt 10pt;margin-bottom:10pt}.cover div{margin:2pt 0;word-break:break-all}.k{color:#555}
table{border-collapse:collapse;width:100%;font-size:8.5pt;margin:4pt 0}th,td{border:1px solid #999;padding:2pt 4pt;text-align:left;vertical-align:top;word-break:break-word}th{background:#eee}
tr{page-break-inside:avoid}ul{margin:2pt 0 4pt 16pt;padding:0}li{margin:2pt 0}
</style></head><body><h1>{{.Title}}</h1>
<div class="cover">{{range .Cover}}<div><span class="k">{{index . 0}}:</span> {{index . 1}}</div>{{end}}</div>
{{range .Sections}}<h2>{{.Title}}</h2>{{range .Intro}}<p>{{.}}</p>{{end}}
{{if .Rows}}<table><tr>{{range .Header}}<th>{{.}}</th>{{end}}</tr>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</table>{{end}}
{{if .Bullets}}<ul>{{range .Bullets}}<li>{{.}}</li>{{end}}</ul>{{end}}{{end}}
</body></html>`))

func writeCaseHTML(w io.Writer, r *models.Report) error { return caseTmpl.Execute(w, buildCase(r)) }

// writeCasePDF prints the case report with the local Chrome / Chromium / Edge, the same way the full report PDF does.
func writeCasePDF(w io.Writer, r *models.Report) error {
	bin, err := browser.Find()
	if err != nil {
		return fmt.Errorf("the case report PDF needs a local browser: %w (the casehtml format can be printed to PDF by hand)", err)
	}
	dir, err := os.MkdirTemp("", "argus-case-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	htmlPath, pdfPath := filepath.Join(dir, "case.html"), filepath.Join(dir, "case.pdf")
	fh, err := os.OpenFile(htmlPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = writeCaseHTML(fh, r)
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
