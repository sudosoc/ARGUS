// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// Wikimedia CentralAuth: one username → every wiki the global account is attached to (language editions, Commons, Wikidata…)
// with the edit count and registration date of each. One request to meta.wikimedia.org. A user page's text is never read (userboxes
// can state belief or politics); only the public counters are. A global account with the typed name is the name's, not
// proven to be the person's: the finding stays existence-level until the usual attribution scoring says otherwise.

var wikimediaMeta = "https://meta.wikimedia.org"

func init() { enrichers = append(enrichers, enricher{"wikimedia", wikimediaAccounts}) }

// wikiHost reports whether the host is one of the Wikimedia project families (the answer is trusted data, but the link is shown and opened).
func wikiHost(h string) bool {
	h = strings.ToLower(h)
	for _, s := range []string{".wikipedia.org", ".wikimedia.org", ".wikidata.org", ".wikibooks.org", ".wikisource.org", ".wiktionary.org",
		".wikiquote.org", ".wikinews.org", ".wikiversity.org", ".wikivoyage.org", ".mediawiki.org", ".wikifunctions.org"} {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

type merged struct {
	Wiki         string `json:"wiki"`
	URL          string `json:"url"`
	Registration string `json:"timestamp"`
	Method       string `json:"method"`
	EditCount    int    `json:"editcount"`
}

func wikimediaAccounts(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Query struct {
			Info struct {
				Home         string   `json:"home"`
				ID           int64    `json:"id"`
				Name         string   `json:"name"`
				Registration string   `json:"registration"`
				EditCount    int      `json:"editcount"`
				Missing      *string  `json:"missing"`
				Locked       *string  `json:"locked"`
				Hidden       *string  `json:"hidden"`
				Groups       []string `json:"groups"`
				Merged       []merged `json:"merged"`
			} `json:"globaluserinfo"`
		} `json:"query"`
	}
	q := wikimediaMeta + "/w/api.php?action=query&meta=globaluserinfo&format=json&guiprop=merged%7Cgroups%7Ceditcount&guiuser=" + url.QueryEscape(user)
	if !getJSON(ctx, c, q, &r) {
		return
	}
	g := r.Query.Info
	if g.Missing != nil || g.Hidden != nil || g.ID == 0 || !strings.EqualFold(g.Name, user) {
		return // no such global account, or one the Wikimedia community hid
	}
	var wikis []merged
	for _, m := range g.Merged {
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" || !wikiHost(u.Hostname()) || (m.EditCount == 0 && m.Wiki != g.Home) {
			continue
		}
		m.URL = "https://" + u.Hostname()
		wikis = append(wikis, m)
	}
	sort.SliceStable(wikis, func(i, j int) bool { return wikis[i].EditCount > wikis[j].EditCount })
	total := g.EditCount
	if total == 0 {
		for _, w := range wikis {
			total += w.EditCount
		}
	}
	var lines []string
	oldest := g.Registration
	for _, w := range wikis {
		lines = append(lines, w.Wiki+" ("+strconv.Itoa(w.EditCount)+" edits)")
		if w.Registration != "" && (oldest == "" || w.Registration < oldest) {
			oldest = w.Registration
		}
	}
	d := map[string]string{"area": "wiki editing", "wikis with this account": strconv.Itoa(len(wikis)), "edits (all wikis)": strconv.Itoa(total)}
	util.Put(d, "home wiki", g.Home)
	util.Put(d, "registered", oldest)
	util.Put(d, "global groups", strings.Join(g.Groups, ", "))
	if g.Locked != nil {
		d["global account"] = "locked"
	}
	if len(lines) > 0 {
		d["wikis"] = strings.Join(lines[:min(len(lines), 12)], "; ")
	}
	d["note"] = "a global account with this name exists; the name alone does not show it is the person you are looking for. User pages were not read"
	emit(profile("Wikimedia global account", wikimediaMeta+"/wiki/Special:CentralAuth/"+esc(user), 0.6, d))
	for _, w := range wikis[:min(len(wikis), 5)] {
		if w.EditCount == 0 {
			continue
		}
		wd := map[string]string{"area": "wiki editing", "wiki": w.Wiki, "edits": strconv.Itoa(w.EditCount)}
		util.Put(wd, "registered", w.Registration)
		emit(profile("Wikimedia account ("+w.Wiki+")", w.URL+"/wiki/User:"+esc(user), 0.55, wd))
	}
}
