// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"context"
	"encoding/csv"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/models"
)

// writeTimelineCSV writes the dated facts in the layout Timesketch imports (message, datetime, timestamp_desc) plus the source and
// link. Dates are day-precision, so every row is stamped at 00:00:00Z of that day and says so in timestamp_desc.
func writeTimelineCSV(w io.Writer, r *models.Report) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"message", "datetime", "timestamp_desc", "source", "url"})
	ev := append([]models.TimelineEvent(nil), r.Timeline...)
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].Date < ev[j].Date })
	for _, e := range ev {
		if len(e.Date) < 10 {
			continue // a year or month alone is not a point in time
		}
		_ = cw.Write([]string{csvSafe(e.Event), e.Date[:10] + "T00:00:00Z", "Date reported by the source (day precision)", csvSafe(e.Source), csvSafe(e.URL)})
	}
	cw.Flush()
	return cw.Error()
}

type briefData struct {
	Title, Level, Headline string
	Target                 [][2]string
	Paras, Strengths       []string
	Concerns               []string
	Actions                []models.Action
	Evidence               []briefEvidence
	When                   string
	Counts                 string
}

type briefEvidence struct{ Label, URL string }

var briefTmpl = template.Must(template.New("brief").Parse(`<!doctype html><html><head><meta charset="utf-8"><title>{{.Title}}</title><style>
@page{size:A4;margin:14mm}
body{font:10.5pt/1.4 -apple-system,Segoe UI,Helvetica,Arial,sans-serif;color:#111;margin:0}
h1{font-size:17pt;margin:0 0 2pt}h2{font-size:11pt;margin:10pt 0 3pt;border-bottom:1px solid #999;padding-bottom:1pt;text-transform:uppercase;letter-spacing:.04em}
.sub{color:#555;font-size:9pt}.lvl{display:inline-block;padding:0 6pt;border:1px solid #111;border-radius:3pt;font-size:9pt;margin-left:6pt}
ul{margin:2pt 0 0 14pt;padding:0}li{margin:1pt 0}.k{color:#555}.two{display:flex;gap:14pt}.two>div{flex:1}
.foot{margin-top:10pt;font-size:8pt;color:#666;border-top:1px solid #ccc;padding-top:3pt}a{color:#111;word-break:break-all}
</style></head><body>
<h1>{{.Title}}<span class="lvl">{{.Level}}</span></h1>
<div class="sub">{{.When}} · {{.Counts}}</div>
{{if .Target}}<h2>Subject</h2><div>{{range .Target}}<span class="k">{{index . 0}}:</span> {{index . 1}} &nbsp; {{end}}</div>{{end}}
<h2>Summary</h2><p><b>{{.Headline}}</b></p>{{range .Paras}}<p>{{.}}</p>{{end}}
<div class="two">
{{if .Strengths}}<div><h2>Supports</h2><ul>{{range .Strengths}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if .Concerns}}<div><h2>Caution</h2><ul>{{range .Concerns}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
</div>
{{if .Actions}}<h2>Top next actions</h2><ul>{{range .Actions}}<li><b>{{.Title}}</b> — {{.Why}}</li>{{end}}</ul>{{end}}
{{if .Evidence}}<h2>Key evidence</h2><ul>{{range .Evidence}}<li>{{.Label}}{{if .URL}} — <a href="{{.URL}}">{{.URL}}</a>{{end}}</li>{{end}}</ul>{{end}}
<div class="foot">SUDOSOC ARGUS · public sources only · similarity is not proof of identity · every statement is traceable to the full report.</div>
</body></html>`))

func briefHTML(w io.Writer, r *models.Report) error {
	d := briefData{Title: "Executive brief", Level: "no assessment", Headline: "No conclusion could be drawn from the evidence collected.",
		When: r.StartedAt.Format("2006-01-02 15:04 MST"), Counts: fmt.Sprintf("%d findings · %d accounts · %d pages read", len(r.Hits()), len(r.Accounts), len(r.Evidence))}
	t := r.Target
	for _, kv := range [][2]string{{"Name", t.FullName}, {"Username", t.Username}, {"E-mail", t.Email}, {"Phone", t.Phone}, {"Domain", t.Domain}, {"IP", t.IP}, {"Company", t.Company}, {"Location", t.Location}} {
		if kv[1] != "" {
			d.Target = append(d.Target, kv)
		}
	}
	if in := r.Insights; in != nil {
		b := in.Brief
		d.Level, d.Headline = b.Level, b.Headline
		d.Paras, d.Strengths, d.Concerns = clipList(b.Paragraphs, 2), clipList(b.Strengths, 4), clipList(b.Concerns, 4)
		acts := append([]models.Action(nil), in.Actions...)
		sort.SliceStable(acts, func(i, j int) bool { return acts[i].Priority > acts[j].Priority })
		if len(acts) > 5 {
			acts = acts[:5]
		}
		d.Actions = acts
	}
	// Key evidence: the best-scoring identity's accounts first, then the highest-confidence findings with a link.
	seen := map[string]bool{}
	fs := r.Hits() // a result that says "not found" is not evidence
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].Confidence > fs[j].Confidence })
	for _, f := range fs {
		if len(d.Evidence) >= 6 {
			break
		}
		if f.URL == "" || seen[f.URL] || f.Confidence < 0.8 || !strings.HasPrefix(f.URL, "http") {
			continue
		}
		seen[f.URL] = true
		d.Evidence = append(d.Evidence, briefEvidence{Label: strings.TrimSpace(f.Source + " · " + f.Category), URL: f.URL})
	}
	return briefTmpl.Execute(w, d)
}

func clipList(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// writeBriefPDF prints the one-page brief with the local browser (the same one the full PDF uses).
func writeBriefPDF(w io.Writer, r *models.Report) error {
	bin, err := browser.Find()
	if err != nil {
		return fmt.Errorf("the brief PDF needs a local browser: %w", err)
	}
	dir, err := os.MkdirTemp("", "argus-brief-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	htmlPath, pdfPath := filepath.Join(dir, "brief.html"), filepath.Join(dir, "brief.pdf")
	fh, err := os.OpenFile(htmlPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = briefHTML(fh, r)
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
