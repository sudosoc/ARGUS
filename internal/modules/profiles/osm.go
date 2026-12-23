// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// OpenStreetMap contributor footprint: when a mapper account was created, how many changesets it has, which editor it uses and the
// coarse area of its latest edits. Two requests (the latest 100 changesets, then the user record). The area is where the EDITS were
// made, rounded to 0.1°; it says nothing about where the person lives (people map places they visit, follow or read about) and is
// never emitted as a location entity. A mapper with the typed display name is the name's, not proven to be the person.

var osmBase = "https://api.openstreetmap.org"

func init() { enrichers = append(enrichers, enricher{"openstreetmap", osmContributor}) }

func osmContributor(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var cs struct {
		Changesets []struct {
			Created string  `json:"created_at"`
			UID     int64   `json:"uid"`
			User    string  `json:"user"`
			Count   int     `json:"changes_count"`
			MinLat  float64 `json:"min_lat"`
			MaxLat  float64 `json:"max_lat"`
			MinLon  float64 `json:"min_lon"`
			MaxLon  float64 `json:"max_lon"`
			Tags    struct {
				CreatedBy string `json:"created_by"`
			} `json:"tags"`
		} `json:"changesets"`
	}
	if !getJSON(ctx, c, osmBase+"/api/0.6/changesets.json?limit=100&display_name="+url.QueryEscape(user), &cs) {
		return
	}
	var uid int64
	editors := map[string]int{}
	cells := map[[2]int]int{}
	cellSum := map[[2]int][2]float64{}
	newest, oldest := "", ""
	n := 0
	for _, ch := range cs.Changesets {
		if !strings.EqualFold(ch.User, user) {
			continue
		}
		uid = ch.UID
		n++
		if ch.Tags.CreatedBy != "" {
			editors[editorName(ch.Tags.CreatedBy)]++
		}
		if ch.Created != "" {
			if newest == "" || ch.Created > newest {
				newest = ch.Created
			}
			if oldest == "" || ch.Created < oldest {
				oldest = ch.Created
			}
		}
		if ch.MaxLat != 0 || ch.MinLat != 0 || ch.MaxLon != 0 || ch.MinLon != 0 {
			lat, lon := (ch.MinLat+ch.MaxLat)/2, (ch.MinLon+ch.MaxLon)/2
			k := [2]int{int(math.Floor(lat)), int(math.Floor(lon))}
			cells[k]++
			s := cellSum[k]
			cellSum[k] = [2]float64{s[0] + lat, s[1] + lon}
		}
	}
	if n == 0 || uid == 0 {
		return
	}
	d := map[string]string{"area": "mapping", "recent changesets read": strconv.Itoa(n)}
	util.Put(d, "latest of these", newest)
	util.Put(d, "oldest of these", oldest)
	if ed := topKeys(editors, 3); len(ed) > 0 {
		d["editors"] = strings.Join(ed, ", ")
	}
	var best [2]int
	bestN := 0
	for k, v := range cells {
		if v > bestN || (v == bestN && (k[0] < best[0] || (k[0] == best[0] && k[1] < best[1]))) {
			best, bestN = k, v
		}
	}
	if bestN > 0 {
		s := cellSum[best]
		d["edit area"] = strconv.FormatFloat(round1(s[0]/float64(bestN)), 'f', 1, 64) + ", " + strconv.FormatFloat(round1(s[1]/float64(bestN)), 'f', 1, 64) +
			" (" + strconv.Itoa(bestN) + " of " + strconv.Itoa(n) + " recent changesets)"
	}
	var u struct {
		User struct {
			Created     string `json:"account_created"`
			Description string `json:"description"`
			Changesets  struct {
				Count int `json:"count"`
			} `json:"changesets"`
			Img struct {
				Href string `json:"href"`
			} `json:"img"`
		} `json:"user"`
	}
	if getJSON(ctx, c, osmBase+"/api/0.6/user/"+strconv.FormatInt(uid, 10)+".json", &u) {
		util.Put(d, "account created", u.User.Created)
		if u.User.Changesets.Count > 0 {
			d["changesets (all time)"] = strconv.Itoa(u.User.Changesets.Count)
		}
		util.Put(d, "bio", util.Clip(stripTags(u.User.Description), 300))
		util.Put(d, "avatar", u.User.Img.Href)
	}
	d["numeric id"] = strconv.FormatInt(uid, 10)
	d["note"] = "the edit area is where this account's recent edits were made (rounded to 0.1°); mappers edit places they visit, follow or read about, so it does not show where the person lives. A mapper with this display name is not proven to be the person you are looking for"
	emit(profile("OpenStreetMap contributor", "https://www.openstreetmap.org/user/"+esc(user), 0.45, d))
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// editorName reduces an editor's created_by tag ("JOSM/1.5 (19001 en)", "iD 2.27.3", "StreetComplete 51.0") to the program's name.
func editorName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "/ ("); i > 0 {
		s = s[:i]
	}
	return s
}

// topKeys lists the n most frequent keys, ties broken by name so the output is stable.
func topKeys(m map[string]int, n int) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return m[ks[i]] > m[ks[j]] || (m[ks[i]] == m[ks[j]] && ks[i] < ks[j]) })
	if len(ks) > n {
		ks = ks[:n]
	}
	return ks
}
