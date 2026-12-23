// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"fmt"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Hosts of the research indexes; tests point them at a local server.
var (
	dblpBase     = "https://dblp.org"
	semscholBase = "https://api.semanticscholar.org"
	zenodoBase   = "https://zenodo.org"
)

// dblp lists computer-science authors whose name matches exactly, with the affiliation DBLP states. It is a name search: two
// people can share a name, so the record carries the DBLP person page and stays a candidate until an ORCID or site agrees.
func dblp(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	if !two(t.FullName) {
		return // a name search with no or one word asks every service for everybody
	}
	var r struct {
		Result struct {
			Hits struct {
				Hit []struct {
					Info struct {
						Author string `json:"author"`
						URL    string `json:"url"`
						Notes  struct {
							Note any `json:"note"`
						} `json:"notes"`
					} `json:"info"`
				} `json:"hit"`
			} `json:"hits"`
		} `json:"result"`
	}
	if !getJSON(ctx, c, dblpBase+"/search/author/api?format=json&h=8&q="+esc(t.FullName), nil, &r) {
		return
	}
	n := 0
	for _, h := range r.Result.Hits.Hit {
		a := h.Info
		if !nameMatches(a.Author, t.FullName) || n >= 3 {
			continue
		}
		n++
		rec := models.Record{Platform: "DBLP", URL: a.URL, Name: a.Author}
		for _, note := range noteList(a.Notes.Note) {
			if note["@type"] == "affiliation" {
				rec.Employers = appendUniq(rec.Employers, note["text"])
			}
		}
		emit(finding("DBLP author", "identity", 0.4, rec, t))
	}
}

// noteList reads DBLP's note field, which is one object or a list of them.
func noteList(v any) []map[string]string {
	var out []map[string]string
	conv := func(m map[string]any) {
		o := map[string]string{}
		for k, x := range m {
			if s, ok := x.(string); ok {
				o[k] = s
			}
		}
		out = append(out, o)
	}
	switch x := v.(type) {
	case map[string]any:
		conv(x)
	case []any:
		for _, e := range x {
			if m, ok := e.(map[string]any); ok {
				conv(m)
			}
		}
	}
	return out
}

func semanticScholar(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	if !two(t.FullName) {
		return // a name search with no or one word asks every service for everybody
	}
	var r struct {
		Data []struct {
			AuthorID      string         `json:"authorId"`
			Name          string         `json:"name"`
			URL           string         `json:"url"`
			Affiliations  []string       `json:"affiliations"`
			Homepage      string         `json:"homepage"`
			PaperCount    int            `json:"paperCount"`
			CitationCount int            `json:"citationCount"`
			ExternalIDs   map[string]any `json:"externalIds"`
		} `json:"data"`
	}
	if !getJSON(ctx, c, semscholBase+"/graph/v1/author/search?limit=8&fields=name,url,affiliations,homepage,paperCount,citationCount,externalIds&query="+esc(t.FullName), nil, &r) {
		return
	}
	n := 0
	for _, a := range r.Data {
		if !nameMatches(a.Name, t.FullName) || n >= 3 {
			continue
		}
		n++
		rec := models.Record{Platform: "Semantic Scholar", URL: a.URL, Name: a.Name, IDs: map[string]string{"semanticscholar": a.AuthorID},
			Bio: fmt.Sprintf("%d papers, %d citations", a.PaperCount, a.CitationCount)}
		for _, af := range a.Affiliations {
			rec.Employers = appendUniq(rec.Employers, af)
		}
		if a.Homepage != "" {
			rec.Websites = append(rec.Websites, a.Homepage)
		}
		for _, k := range []string{"ORCID", "DBLP"} {
			if list, ok := a.ExternalIDs[k].([]any); ok && len(list) > 0 {
				if s, ok := list[0].(string); ok && k == "ORCID" {
					rec.IDs["orcid"] = strings.TrimPrefix(s, "https://orcid.org/")
				}
			}
		}
		emit(finding("Semantic Scholar author", "identity", 0.4, rec, t))
	}
}

// zenodo lists deposits (datasets, software, papers) that credit the exact name, with the affiliation and ORCID the depositor typed.
func zenodo(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	if !two(t.FullName) {
		return // a name search with no or one word asks every service for everybody
	}
	var r struct {
		Hits struct {
			Total int `json:"total"`
			Hits  []struct {
				Links struct {
					HTML string `json:"html"`
				} `json:"links"`
				Metadata struct {
					Title    string `json:"title"`
					Date     string `json:"publication_date"`
					Creators []struct {
						Name        string `json:"name"`
						Affiliation string `json:"affiliation"`
						ORCID       string `json:"orcid"`
					} `json:"creators"`
				} `json:"metadata"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if !getJSON(ctx, c, zenodoBase+"/api/records?size=8&q=creators.name:%22"+esc(t.FullName)+"%22", nil, &r) || len(r.Hits.Hits) == 0 {
		return
	}
	// One record per creator identity (ORCID, else affiliation): two people of one name must not be merged into one record.
	type group struct {
		rec    models.Record
		titles []string
	}
	var order []string
	groups := map[string]*group{}
	for _, h := range r.Hits.Hits {
		for _, cr := range h.Metadata.Creators {
			if !nameMatches(cr.Name, t.FullName) {
				continue
			}
			key := "aff:" + strings.ToLower(strings.TrimSpace(cr.Affiliation))
			if o := strings.TrimSpace(cr.ORCID); o != "" {
				key = "orcid:" + strings.ToLower(o)
			}
			g := groups[key]
			if g == nil {
				if len(groups) >= 4 {
					continue
				}
				g = &group{rec: models.Record{Platform: "Zenodo", URL: h.Links.HTML, Name: strings.TrimSpace(cr.Name), IDs: map[string]string{}}}
				groups[key] = g
				order = append(order, key)
			}
			g.rec.Employers = appendUniq(g.rec.Employers, cr.Affiliation)
			if cr.ORCID != "" {
				g.rec.IDs["orcid"] = cr.ORCID
			}
			g.titles = append(g.titles, h.Metadata.Date+" "+h.Metadata.Title)
		}
	}
	for _, k := range order {
		g := groups[k]
		titles := g.titles
		if len(titles) > 5 {
			titles = titles[:5]
		}
		g.rec.Bio = fmt.Sprintf("%d deposits found for this name (%d credit this person); latest: %s", r.Hits.Total, len(g.titles), strings.Join(titles, " | "))
		emit(finding("Zenodo deposits", "identity", 0.4, g.rec, t))
	}
}
