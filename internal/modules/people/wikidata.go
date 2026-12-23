// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"net/url"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// wikidata reads structured facts about notable people: occupation,
// employer, education, residence/birthplace, official website, and the
// IDs they hold on other platforms (ORCID, GitHub, X, Instagram…). Those IDs
// are *verified cross-links*, which lets identity resolution join records
// across platforms without guessing.
func wikidata(ctx context.Context, c *httpx.Client, t models.Target, emit func(models.Finding)) {
	if !two(t.FullName) {
		return // a name search with no or one word asks every service for everybody
	}
	var sr struct {
		Search []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"search"`
	}
	if !getJSON(ctx, c, "https://www.wikidata.org/w/api.php?action=wbsearchentities&language=en&format=json&limit=50&type=item&search="+esc(t.FullName), nil, &sr) {
		return
	}
	var ids []string
	desc := map[string]string{}
	for _, s := range sr.Search {
		if nameMatches(s.Label, t.FullName) {
			ids = append(ids, s.ID)
			desc[s.ID] = s.Description
		}
		if len(ids) >= 4 {
			break
		}
	}
	if len(ids) == 0 {
		return
	}
	var ent struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Mainsnak struct {
					Datavalue struct {
						Value any `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
			Labels map[string]struct {
				Value string `json:"value"`
			} `json:"labels"`
		} `json:"entities"`
	}
	if !getJSON(ctx, c, "https://www.wikidata.org/w/api.php?action=wbgetentities&format=json&props=claims%7Clabels&languages=en&ids="+strings.Join(ids, "%7C"), nil, &ent) {
		return
	}

	claimItems := func(q string, p string) []string {
		var out []string
		for _, cl := range ent.Entities[q].Claims[p] {
			if m, ok := cl.Mainsnak.Datavalue.Value.(map[string]any); ok {
				if id := jstr(m["id"]); id != "" {
					out = append(out, id)
				}
			}
		}
		return out
	}
	claimStrings := func(q, p string) []string {
		var out []string
		for _, cl := range ent.Entities[q].Claims[p] {
			if s, ok := cl.Mainsnak.Datavalue.Value.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}

	// resolve every referenced item to its English label in one call
	need := map[string]bool{}
	for _, q := range ids {
		for _, p := range []string{"P106", "P108", "P69", "P19", "P551", "P937", "P27"} {
			for _, v := range claimItems(q, p) {
				need[v] = true
			}
		}
	}
	labels := map[string]string{}
	if len(need) > 0 {
		var list []string
		for k := range need {
			list = append(list, k)
			if len(list) >= 50 {
				break
			}
		}
		var lr struct {
			Entities map[string]struct {
				Labels map[string]struct {
					Value string `json:"value"`
				} `json:"labels"`
			} `json:"entities"`
		}
		if getJSON(ctx, c, "https://www.wikidata.org/w/api.php?action=wbgetentities&format=json&props=labels&languages=en&ids="+strings.Join(list, "%7C"), nil, &lr) {
			for k, v := range lr.Entities {
				labels[k] = v.Labels["en"].Value
			}
		}
	}
	lab := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			if l := labels[id]; l != "" {
				out = appendUniq(out, l)
			}
		}
		return out
	}

	for _, q := range ids {
		isHuman := false
		for _, v := range claimItems(q, "P31") {
			if v == "Q5" {
				isHuman = true
			}
		}
		if !isHuman {
			continue
		}
		e := ent.Entities[q]
		rec := models.Record{Platform: "Wikidata", URL: "https://www.wikidata.org/wiki/" + q, Name: e.Labels["en"].Value,
			Headline: desc[q], Roles: lab(claimItems(q, "P106")), Employers: lab(claimItems(q, "P108")),
			Education: lab(claimItems(q, "P69")), IDs: map[string]string{"wikidata": q}}
		born := lab(claimItems(q, "P19"))
		home := append(lab(claimItems(q, "P551")), lab(claimItems(q, "P937"))...)
		switch {
		case len(home) > 0:
			rec.Location = home[0]
		case len(born) > 0:
			rec.Location = born[0]
		}
		var bio []string
		if len(born) > 0 {
			bio = append(bio, "Born in "+born[0])
		}
		if c := lab(claimItems(q, "P27")); len(c) > 0 {
			bio = append(bio, "citizen of "+strings.Join(c, ", "))
		}
		rec.Bio = strings.Join(bio, "; ")
		rec.Websites = claimStrings(q, "P856")
		if v := claimStrings(q, "P496"); len(v) > 0 {
			rec.IDs["orcid"] = v[0]
		}
		if v := claimStrings(q, "P6634"); len(v) > 0 {
			rec.IDs["linkedin_numeric"] = v[0]
		}
		for _, x := range []struct{ prop, plat string }{{"P2002", "twitter"}, {"P2003", "instagram"}, {"P2037", "github"}, {"P2013", "facebook"}} {
			for _, h := range claimStrings(q, x.prop) {
				rec.Usernames = append(rec.Usernames, x.plat+":"+h)
			}
		}
		wikidataExtraIDs(&rec, func(p string) []string { return claimStrings(q, p) })
		if img := claimStrings(q, "P18"); len(img) > 0 {
			rec.Photo = "https://commons.wikimedia.org/wiki/Special:FilePath/" + url.PathEscape(img[0]) + "?width=500"
		}
		emit(finding("Wikidata person", "identity", 0.8, rec, t))
	}
}

// authorityIDs are identifiers Wikidata holds for a person on authority files and researcher sites, read from the claims the reader
// already downloaded (no extra request). Each is kept as a Record id so two records that state the same id are joined (a shared id is
// something only its register can issue). Property numbers are from Wikidata's property list as remembered, covered by a fixture test.
var authorityIDs = []struct{ prop, kind string }{
	{"P214", "viaf"}, {"P213", "isni"}, {"P227", "gnd"}, {"P244", "loc authority"}, {"P269", "idref"}, {"P2038", "researchgate"},
	{"P2397", "youtube channel"},
}

// accountProps are Wikidata properties holding a handle on a social network ("platform:handle" in Record.Usernames).
var accountProps = []struct{ prop, plat string }{
	{"P4033", "mastodon"}, {"P3789", "telegram"}, {"P7085", "tiktok"}, {"P12361", "bluesky"}, {"P3836", "pinterest"}, {"P2984", "snapchat"},
}

func wikidataExtraIDs(rec *models.Record, claimStrings func(string) []string) {
	for _, a := range authorityIDs {
		if v := claimStrings(a.prop); len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			rec.IDs[a.kind] = strings.TrimSpace(v[0])
		}
	}
	for _, a := range accountProps {
		for _, h := range claimStrings(a.prop) {
			if h = strings.TrimPrefix(strings.TrimSpace(h), "@"); h != "" {
				rec.Usernames = append(rec.Usernames, a.plat+":"+h)
			}
		}
	}
}
