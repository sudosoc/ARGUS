// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func archivedIG(title, desc string) string {
	return `<html><head><meta property="og:title" content="` + title + `"><meta property="og:description" content="` + desc + `"></head><body>sudosoc</body></html>`
}

func TestHistoryReadsDatedCopiesOfTheOwnProfile(t *testing.T) {
	page := "https://www.instagram.com/sudosoc/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/cdx/"):
			if r.URL.Query().Get("url") != page {
				w.Write([]byte(`[]`))
				return
			}
			w.Write([]byte(`[["timestamp"],["20190301000000"],["20210601000000"],["20220101000000"],["20240901000000"]]`))
		case strings.HasPrefix(r.URL.Path, "/web/20190301000000id_/"):
			w.Write([]byte(archivedIG("Old Name (@sudosoc) • Instagram photos and videos", `120 Followers, 80 Following, 5 Posts - See Instagram photos and videos from Old Name (@sudosoc)`)))
		case strings.HasPrefix(r.URL.Path, "/web/20240901000000id_/"):
			w.Write([]byte(archivedIG("Seif (@sudosoc) • Instagram photos and videos", `12 Followers, 46 Following, 0 Posts - See Instagram photos and videos from Seif (@sudosoc)`)))
		case strings.HasPrefix(r.URL.Path, "/web/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := WaybackBase
	WaybackBase = srv.URL
	defer func() { WaybackBase = old }()

	rep := &models.Report{
		Findings: []models.Finding{{Record: &models.Record{Platform: "Instagram", URL: page, Name: "Seif"}}},
		Identities: []models.Identity{
			{ID: 2, Score: 0.9, Records: []models.RecordRef{{Platform: "Other", URL: "https://example.org/other", Self: true}}},
			{ID: 1, Primary: true, Score: 0.5, Records: []models.RecordRef{{Platform: "Instagram", URL: page, Self: true}, {Platform: "Instagram", URL: page, Self: true}, {Platform: "Paste", URL: "https://paste.example/x"}}},
		},
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	history(context.Background(), c, rep, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 {
		t.Fatalf("one history finding for the primary person's one own page, got %d: %+v", len(got), got)
	}
	f := got[0]
	if f.Record != nil {
		t.Error("history must not carry a Record: old values are not current details")
	}
	h := f.Details["history"]
	if !strings.Contains(h, "as of 2019-03-01: name: Old Name") || !strings.Contains(h, "120 followers") || !strings.Contains(h, "as of 2024-09-01") {
		t.Errorf("dated values from each readable copy: %s", h)
	}
	if f.Details["snapshots read"] != "2019-03-01, 2024-09-01" {
		t.Errorf("only the copies that could be read are listed: %q", f.Details["snapshots read"])
	}
	if !strings.Contains(f.Details["differs from today"], "earlier name: Old Name") {
		t.Errorf("an earlier name is called out: %q (%v)", f.Details["differs from today"], f.Details)
	}
}

func TestPickSnapshots(t *testing.T) {
	got := pickSnapshots([]string{"20200101", "20180101", "20220101", "20190101", "20210101"})
	if strings.Join(got, ",") != "20180101,20200101,20220101" {
		t.Errorf("oldest, middle, newest: %v", got)
	}
	if len(pickSnapshots([]string{"1", "2"})) != 2 {
		t.Error("few snapshots are all kept")
	}
}

func TestNoHistoryForAWeakBestMatch(t *testing.T) {
	rep := &models.Report{Identities: []models.Identity{{Weak: true, Records: []models.RecordRef{{URL: "https://x.example/a", Self: true}}}}}
	if len(historyPages(rep)) != 0 {
		t.Error("a weak match (probably someone else) gets no history reads")
	}
}
