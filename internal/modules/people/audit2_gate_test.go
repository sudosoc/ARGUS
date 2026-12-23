// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func recFinding(name, url string, strong bool) models.Finding {
	rec := models.Record{Platform: "X", URL: url, Name: name}
	return models.Finding{Source: "X author", Status: models.StatusFound, Confidence: 0.6, URL: url, Record: &rec, Details: map[string]string{},
		Entities: []models.Entity{{Type: models.EntDomain, Value: "a.example", Strong: strong}}}
}

func TestVariantResultIsGradedAgainstTypedName(t *testing.T) {
	var got []models.Finding
	g := &gate{emit: func(f models.Finding) { got = append(got, f) }, typed: "John Bell", seen: map[string]bool{}}
	g.send(recFinding("John Bell", "https://x/1", true), "")
	g.send(recFinding("John Ball", "https://x/2", true), "John Ball")
	if len(got) != 2 {
		t.Fatalf("findings: %d", len(got))
	}
	if got[0].Confidence != 0.6 || !got[0].Entities[0].Strong {
		t.Errorf("the typed spelling must keep its grade: %+v", got[0])
	}
	b := got[1]
	if b.Confidence > 0.3 || b.Entities[0].Strong || b.Details["found by"] == "" || b.Details["name match"] == "" {
		t.Errorf("another spelling must be capped, marked, and not followed: %+v", b)
	}
}

func TestSameAddressFromThreeQueriesIsOneFinding(t *testing.T) {
	n := 0
	g := &gate{emit: func(models.Finding) { n++ }, typed: "Seif Elsayed", seen: map[string]bool{}}
	for _, via := range []string{"", "Seif Alsayed", "Seif Sayed"} {
		g.send(recFinding("Seif Elsayed", "https://openalex.org/A1", false), via)
	}
	if n != 1 {
		t.Errorf("want 1 finding, got %d", n)
	}
}

func TestRefusedServiceIsAGapNotSilence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	gaps := &gapSet{m: map[string]string{}}
	ctx := context.WithValue(context.Background(), jobKey{}, &jobInfo{name: "openalex", gaps: gaps})
	var out any
	if getJSON(ctx, c, srv.URL, nil, &out) {
		t.Fatal("429 must fail")
	}
	if len(gaps.names()) != 1 || gaps.names()[0] != "openalex" {
		t.Errorf("gaps: %v", gaps.m)
	}
	// outside a scan nothing panics
	getJSON(context.Background(), c, srv.URL, nil, &out)
}

func TestZenodoKeepsTwoPeopleApart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"hits":{"total":2,"hits":[
		{"links":{"html":"https://zenodo.org/records/1"},"metadata":{"title":"A","publication_date":"2024-01-02","creators":[{"name":"Roe, Jane","affiliation":"Uni A","orcid":"0000-0001"}]}},
		{"links":{"html":"https://zenodo.org/records/2"},"metadata":{"title":"B","publication_date":"2024-02-02","creators":[{"name":"Roe, Jane","affiliation":"Uni B","orcid":"0000-0002"}]}}]}}`))
	}))
	defer srv.Close()
	old := zenodoBase
	defer func() { zenodoBase = old }()
	zenodoBase = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var out []models.Finding
	zenodo(context.Background(), c, models.Target{FullName: "Jane Roe"}, func(f models.Finding) { out = append(out, f) })
	if len(out) != 2 {
		t.Fatalf("want 2 records, got %d", len(out))
	}
	if out[0].Record.IDs["orcid"] == out[1].Record.IDs["orcid"] || len(out[0].Record.Employers) != 1 || len(out[1].Record.Employers) != 1 {
		t.Errorf("people merged: %+v %+v", out[0].Record, out[1].Record)
	}
	if out[0].Record.Name != "Roe, Jane" {
		t.Errorf("deposited spelling lost: %q", out[0].Record.Name)
	}
}

func TestNoNameNoRequest(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n.Add(1); _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	a, b, z := dblpBase, semscholBase, zenodoBase
	defer func() { dblpBase, semscholBase, zenodoBase = a, b, z }()
	dblpBase, semscholBase, zenodoBase = srv.URL, srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	for _, name := range []string{"", "Seif"} {
		for _, f := range []func(context.Context, *httpx.Client, models.Target, func(models.Finding)){dblp, semanticScholar, zenodo, openAlex, githubPeople, wikidata} {
			f(context.Background(), c, models.Target{FullName: name}, func(models.Finding) {})
		}
	}
	if n.Load() != 0 {
		t.Errorf("%d requests for an empty or one-word name", n.Load())
	}
}
