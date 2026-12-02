// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/correlate"
	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/models"
)

// evidenceStage moves the evidence the collectors attached to their findings into the report, gives each item an id (e1, e2…)
// and leaves only the ids on the findings. Reads of the same page with the same result (a cached repeat) share one item.
func (e *Engine) evidenceStage(rep *models.Report) {
	ids := map[string]string{}
	key := func(ev models.Evidence) string {
		return fmt.Sprintf("%s|%s|%s|%s|%d", ev.Kind, ev.URL, ev.Access, ev.SHA256, ev.FetchedAt.Unix())
	}
	pre := rep.Evidence // evidence of findings that were not kept
	rep.Evidence = nil
	for _, ev := range pre {
		k := key(ev)
		if _, ok := ids[k]; ok {
			continue
		}
		ev.ID = fmt.Sprintf("e%d", len(rep.Evidence)+1)
		ids[k] = ev.ID
		rep.Evidence = append(rep.Evidence, ev)
	}
	for i := range rep.Findings {
		f := &rep.Findings[i]
		for _, ev := range f.Evidence {
			k := key(ev)
			id, ok := ids[k]
			if !ok {
				id = fmt.Sprintf("e%d", len(rep.Evidence)+1)
				ids[k] = id
				ev.ID = id
				rep.Evidence = append(rep.Evidence, ev)
			}
			f.EvidenceIDs = append(f.EvidenceIDs, id)
		}
		f.Evidence = nil
	}
}

// accountStage builds one record per public account, compares it with the last time it was read (when a history file is
// configured) and puts what it learned on the timeline: profile changes and the first and last public post.
func (e *Engine) accountStage(rep *models.Report) {
	var hist *history.Store
	if e.cfg.HistoryPath != "" {
		hist = history.Open(e.cfg.HistoryPath)
	}
	rep.Accounts = account.Build(rep, hist, time.Now().UTC())
	if hist != nil {
		_ = hist.Save()
	}
	for _, a := range rep.Accounts {
		for _, c := range a.Changes {
			ev := fmt.Sprintf("%s profile changed: %s", a.Platform, c.Field)
			rep.Timeline = append(rep.Timeline, models.TimelineEvent{Date: c.To, Event: ev, Source: "@" + a.Handle + " (read " + c.From + " and " + c.To + ")", URL: a.URL})
		}
		if a.Activity != nil && a.Activity.First != "" {
			rep.Timeline = append(rep.Timeline, models.TimelineEvent{Date: a.Activity.First, Event: "earliest public post copied", Source: a.Platform + " @" + a.Handle, URL: a.URL})
			if a.Activity.Last != a.Activity.First {
				rep.Timeline = append(rep.Timeline, models.TimelineEvent{Date: a.Activity.Last, Event: "latest public post copied", Source: a.Platform + " @" + a.Handle, URL: a.URL})
			}
		}
	}
	sort.SliceStable(rep.Timeline, func(i, j int) bool { return strings.Compare(rep.Timeline[i].Date, rep.Timeline[j].Date) < 0 })
}

// correlateStage weighs which accounts may be one person's and who connects to whom, and records the stronger results as findings so
// they appear in the graph, the findings list and the exports with their reasons.
func (e *Engine) correlateStage(rep *models.Report) {
	rep.Correlations, rep.Relations = correlate.Run(rep)
	known := map[string]bool{}
	for _, a := range rep.Accounts {
		known[a.Key] = true
	}
	acctEnt := func(k string, strong bool) models.Entity {
		return models.Entity{Type: models.EntAccount, Value: k, Strong: strong, Source: "correlate: account"}
	}
	var out []models.Finding
	// one finding per account that names other accounts, so the graph shows the links
	for _, a := range rep.Accounts {
		if len(a.Claimed) == 0 {
			continue
		}
		f := models.Finding{Module: "correlate", Source: a.Platform + " account @" + a.Handle, Category: "account", URL: a.URL, Status: models.StatusFound, Confidence: 0.6,
			Details: map[string]string{"names": a.Name, "claims": fmt.Sprintf("%d other account(s) named on its profile or personal site", len(a.Claimed))}, Timestamp: time.Now().UTC(), EvidenceIDs: a.Evidence}
		f.Entities = append(f.Entities, acctEnt(a.Key, false))
		for _, c := range a.Claimed {
			f.Entities = append(f.Entities, acctEnt(account.Key(c.Platform, c.Handle), c.Confirmed))
			f.Details["claims "+c.Platform+":"+c.Handle] = c.Via
		}
		out = append(out, f)
	}
	n := 0
	for _, c := range rep.Correlations {
		if c.Score < 0.5 || n >= 100 {
			continue
		}
		n++
		f := models.Finding{Module: "correlate", Source: "Account correlation: " + c.A + " ~ " + c.B, Category: "correlation", Status: models.StatusUncertain, Confidence: c.Score,
			Details: map[string]string{"score": fmt.Sprintf("%.0f%%", c.Score*100), "verdict": c.Verdict, "note": c.Caveat}, Timestamp: time.Now().UTC()}
		if c.Verdict == "same" || c.Verdict == "likely" {
			f.Status = models.StatusFound
		}
		for i, s := range c.Signals {
			f.Details[fmt.Sprintf("signal %d (%s, weight %.2f)", i+1, s.Kind, s.Weight)] = s.Reason + " — " + s.Source
		}
		f.Entities = []models.Entity{acctEnt(c.A, false), acctEnt(c.B, false)}
		out = append(out, f)
	}
	m := 0
	for _, r := range rep.Relations {
		if m >= 100 || r.Kind == "link" || (!known[r.To] && r.Count < 2) {
			continue
		}
		m++
		f := models.Finding{Module: "correlate", Source: "Account relationship: " + r.From + " " + r.Kind + " " + r.To, Category: "relationship", Status: models.StatusFound, Confidence: 0.6, URL: r.Via,
			Details: map[string]string{"kind": r.Kind, "times": fmt.Sprint(r.Count), "last": r.Last}, Timestamp: time.Now().UTC()}
		f.Entities = []models.Entity{acctEnt(r.From, false), acctEnt(r.To, false)}
		out = append(out, f)
	}
	for _, f := range out {
		rep.Findings = append(rep.Findings, f)
		if e.OnFinding != nil {
			e.OnFinding(f)
		}
	}
}
