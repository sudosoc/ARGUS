// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"strconv"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

var openLibraryBase = "https://openlibrary.org"

// openLibrary lists book authors on Open Library whose name matches exactly (up to 3): the author page, how many works and the
// best-known one. A name search: two people can share a name, so the record stays a low-confidence candidate (0.35) until an ORCID,
// site or other identifier agrees. Birth and death dates the catalogue holds are not shown (a living private author is not a public
// figure).
func openLibrary(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	if !two(t.FullName) {
		return
	}
	var r struct {
		Docs []struct {
			Key       string `json:"key"`
			Name      string `json:"name"`
			TopWork   string `json:"top_work"`
			WorkCount int    `json:"work_count"`
		} `json:"docs"`
	}
	if !getJSON(ctx, c, openLibraryBase+"/search/authors.json?limit=8&q="+esc(t.FullName), nil, &r) {
		return
	}
	n := 0
	for _, a := range r.Docs {
		if a.Key == "" || !nameMatches(a.Name, t.FullName) || n >= 3 {
			continue
		}
		n++
		rec := models.Record{Platform: "Open Library", URL: openLibraryBase + "/authors/" + a.Key, Name: a.Name}
		if a.TopWork != "" {
			rec.Headline = "author of " + a.TopWork
			if a.WorkCount > 1 {
				rec.Headline += " and " + strconv.Itoa(a.WorkCount-1) + " other works"
			}
		}
		emit(finding("Open Library author", "identity", 0.35, rec, t))
	}
}
