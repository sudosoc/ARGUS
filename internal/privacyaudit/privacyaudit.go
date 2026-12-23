// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package privacyaudit answers, after a run: "what left this machine?". It joins the pages the run recorded as evidence (host,
// module, and whether the typed details appear in the address) with what the plan declared each collector sends, the commands of
// external tools, and the stage notes. It stores no query string and no body: only host names, counts and labels such as "username".
//
// What is measured and what is declared are kept apart: evidence rows are measured (the run made that request); a collector that
// ran but left no evidence row, a wrapped tool and the engine's own stages are listed from the plan's declaration and marked so.
package privacyaudit

import (
	"crypto/md5" //nolint:gosec // Gravatar/Libravatar address hashes, not security
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
)

// Outbound is one destination.
type Outbound struct {
	Host     string   `json:"host"`
	Requests int      `json:"requests"`
	Modules  []string `json:"modules,omitempty"`
	Carries  []string `json:"carries,omitempty"` // which of the typed details appear in the requested addresses
	Measured bool     `json:"measured"`          // true: recorded as evidence; false: declared by the plan or seen in a tool command
	Note     string   `json:"note,omitempty"`
}

// Declared is a collector that ran and left no evidence row, with what the plan says it sends.
type Declared struct {
	Module  string `json:"module"`
	SendsTo string `json:"sends_to"`
	Uses    string `json:"uses,omitempty"`
}

// Audit is the whole answer.
type Audit struct {
	Schema   string     `json:"schema"`
	Target   []string   `json:"typed_details"` // the kinds of detail the operator typed (never the values)
	Hosts    []Outbound `json:"hosts"`
	Declared []Declared `json:"declared_not_measured,omitempty"`
	Tools    []Outbound `json:"tool_commands,omitempty"`
	Stages   []string   `json:"stages,omitempty"`
	Caveats  []string   `json:"caveats"`
}

// Schema names the layout.
const Schema = "argus.privacy/1"

type probe struct {
	label string
	needs []string // lower-case strings, any of which found in the decoded address counts
}

// probes builds what to look for. Short values (< 3 characters) are never searched: they would match everything.
func probes(t models.Target) []probe {
	var out []probe
	add := func(label string, vals ...string) {
		var keep []string
		for _, v := range vals {
			if v = strings.ToLower(strings.TrimSpace(v)); len(v) >= 3 {
				keep = append(keep, v)
			}
		}
		if len(keep) > 0 {
			out = append(out, probe{label, keep})
		}
	}
	add("username", t.Username)
	add("alias", t.Alias)
	if t.Email != "" {
		e := strings.ToLower(strings.TrimSpace(t.Email))
		m5, s2 := md5.Sum([]byte(e)), sha256.Sum256([]byte(e))
		add("e-mail", e)
		add("e-mail (hashed, as Gravatar/Libravatar do)", hex.EncodeToString(m5[:]), hex.EncodeToString(s2[:]))
	}
	if t.FullName != "" {
		f := strings.Fields(strings.ToLower(t.FullName))
		if len(f) >= 2 {
			add("full name", strings.Join(f, " "), strings.Join(f, "-"), strings.Join(f, "_"), strings.Join(f, "."), strings.Join(f, ""))
		} else {
			add("name", f...)
		}
	}
	if t.Phone != "" {
		d := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, t.Phone)
		add("phone number", d)
	}
	add("domain", t.Domain)
	add("IP address", t.IP)
	add("company", t.Company, strings.ReplaceAll(strings.ToLower(t.Company), " ", "-"))
	add("wallet", t.Wallet)
	return out
}

func decoded(raw string) string {
	s := raw
	for i := 0; i < 2; i++ { // twice: %2540 style double encoding
		d, err := url.PathUnescape(strings.ReplaceAll(s, "+", " "))
		if err != nil || d == s {
			break
		}
		s = d
	}
	return strings.ToLower(s)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

var urlRe = regexp.MustCompile(`https?://[^\s"'<>]+`)

// Build audits a finished report.
func Build(r *models.Report) *Audit {
	a := &Audit{Schema: Schema, Caveats: []string{
		"Measured rows are requests ARGUS recorded as evidence. API reads and external tools may contact hosts that are not recorded there; those are listed from the plan's declaration and are marked as not measured.",
		"“carries” says a typed detail appears in the requested address (path or query). A detail can also travel in a request body or header, which is not inspected or stored.",
		"This lists what ARGUS did. It cannot show what other programs on this computer, your proxy, or the sites themselves did with the requests.",
	}}
	t := r.Target
	for _, kv := range [][2]string{{"name", t.FullName}, {"username", t.Username}, {"alias", t.Alias}, {"e-mail", t.Email}, {"phone number", t.Phone}, {"domain", t.Domain},
		{"IP address", t.IP}, {"company", t.Company}, {"location", t.Location}, {"wallet", t.Wallet}, {"place (coordinates)", t.Coords}} {
		if strings.TrimSpace(kv[1]) != "" {
			a.Target = append(a.Target, kv[0])
		}
	}
	pr := probes(t)

	type acc struct {
		n       int
		mods    map[string]bool
		carries map[string]bool
	}
	hosts := map[string]*acc{}
	measuredMods := map[string]bool{}
	for _, ev := range r.Evidence {
		for _, raw := range []string{ev.URL, ev.Final} {
			h := hostOf(raw)
			if h == "" {
				continue
			}
			if raw == ev.Final && ev.Final == ev.URL {
				continue
			}
			x := hosts[h]
			if x == nil {
				x = &acc{mods: map[string]bool{}, carries: map[string]bool{}}
				hosts[h] = x
			}
			if raw == ev.URL {
				x.n++
			}
			if ev.Module != "" {
				x.mods[ev.Module] = true
			}
			low := decoded(raw)
			for _, p := range pr {
				for _, need := range p.needs {
					if strings.Contains(low, need) {
						x.carries[p.label] = true
						break
					}
				}
			}
		}
		if ev.Module != "" {
			measuredMods[ev.Module] = true
		}
	}
	for h, x := range hosts {
		a.Hosts = append(a.Hosts, Outbound{Host: h, Requests: x.n, Modules: keys(x.mods), Carries: keys(x.carries), Measured: true})
	}
	sort.Slice(a.Hosts, func(i, j int) bool {
		if a.Hosts[i].Requests != a.Hosts[j].Requests {
			return a.Hosts[i].Requests > a.Hosts[j].Requests
		}
		return a.Hosts[i].Host < a.Hosts[j].Host
	})

	// Collectors that ran but left no evidence: from the plan's declaration.
	for _, m := range r.Modules {
		if measuredMods[m.Name] || m.Checked+m.Found+m.Errors == 0 && m.Error == "" {
			continue
		}
		meta := plan.Of(m.Name)
		if strings.TrimSpace(meta.SendsTo) == "" {
			continue // the plan says nothing leaves the machine
		}
		a.Declared = append(a.Declared, Declared{Module: m.Name, SendsTo: meta.SendsTo, Uses: strings.Join(meta.Uses, ", ")})
	}
	sort.Slice(a.Declared, func(i, j int) bool { return a.Declared[i].Module < a.Declared[j].Module })

	// External tools: hosts in the command line (what the operator or wrapper passed), nothing from the output.
	seenTool := map[string]*Outbound{}
	for _, tr := range r.ToolRuns {
		for _, u := range urlRe.FindAllString(tr.Command, -1) {
			h := hostOf(u)
			if h == "" {
				continue
			}
			o := seenTool[h]
			if o == nil {
				o = &Outbound{Host: h, Note: "named in the command line of an external tool"}
				seenTool[h] = o
			}
			o.Requests++
			if !contains(o.Modules, tr.Tool) {
				o.Modules = append(o.Modules, tr.Tool)
			}
			low := decoded(u)
			for _, p := range pr {
				for _, need := range p.needs {
					if strings.Contains(low, need) && !contains(o.Carries, p.label) {
						o.Carries = append(o.Carries, p.label)
					}
				}
			}
		}
		if tr.Command != "" && len(urlRe.FindString(tr.Command)) == 0 {
			// A tool that is given only the typed value contacts hosts of its own choosing.
			if !contains(a.Stages, "External tool "+tr.Tool+" ran with your typed details; the sites it contacted are its own choice and are not recorded here.") {
				a.Stages = append(a.Stages, "External tool "+tr.Tool+" ran with your typed details; the sites it contacted are its own choice and are not recorded here.")
			}
		}
	}
	for _, o := range seenTool {
		sort.Strings(o.Carries)
		a.Tools = append(a.Tools, *o)
	}
	sort.Slice(a.Tools, func(i, j int) bool { return a.Tools[i].Host < a.Tools[j].Host })

	s := r.Settings
	a.Stages = append(a.Stages, plan.StageNotes(t, plan.StageOptions{Pivot: s["pivot"] == "true", NoArchive: s["wayback"] == "false", FollowPosts: s["follow_posts"] != "false"})...)
	if s["proxies"] != "" && s["proxies"] != "0" {
		a.Stages = append(a.Stages, fmt.Sprintf("Requests went through %s proxy server(s) you configured; the proxy operator sees every address.", s["proxies"]))
	}
	return a
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Markdown renders the audit for a person.
func (a *Audit) Markdown() string {
	var b strings.Builder
	b.WriteString("# What left this machine\n\n")
	if len(a.Target) > 0 {
		b.WriteString("Details you typed: " + strings.Join(a.Target, ", ") + ".\n\n")
	}
	b.WriteString("## Measured: pages and API addresses ARGUS recorded\n\n")
	if len(a.Hosts) == 0 {
		b.WriteString("No request was recorded as evidence.\n\n")
	} else {
		b.WriteString("| Host | Requests | Collectors | Your details in the address |\n|---|---|---|---|\n")
		for _, h := range a.Hosts {
			c := strings.Join(h.Carries, ", ")
			if c == "" {
				c = "none seen"
			}
			fmt.Fprintf(&b, "| %s | %d | %s | %s |\n", cell(h.Host), h.Requests, cell(strings.Join(h.Modules, ", ")), cell(c))
		}
		b.WriteString("\n")
	}
	if len(a.Declared) > 0 {
		b.WriteString("## Declared by the plan, not measured\n\nThese collectors ran but recorded no page, so the list is what the plan says they send to.\n\n")
		for _, d := range a.Declared {
			fmt.Fprintf(&b, "- **%s** — %s (uses: %s)\n", d.Module, d.SendsTo, orNone(d.Uses))
		}
		b.WriteString("\n")
	}
	if len(a.Tools) > 0 {
		b.WriteString("## Hosts named in external tool commands\n\n")
		for _, o := range a.Tools {
			fmt.Fprintf(&b, "- %s — %s; carries: %s\n", o.Host, strings.Join(o.Modules, ", "), orNone(strings.Join(o.Carries, ", ")))
		}
		b.WriteString("\n")
	}
	if len(a.Stages) > 0 {
		b.WriteString("## Other stages\n\n")
		for _, s := range a.Stages {
			b.WriteString("- " + s + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## Limits of this list\n\n")
	for _, c := range a.Caveats {
		b.WriteString("- " + c + "\n")
	}
	return b.String()
}

func cell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ").Replace(s)
}
func orNone(s string) string {
	if s == "" {
		return "nothing"
	}
	return s
}
