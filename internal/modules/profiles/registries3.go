// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// Extension and plugin registries: Mozilla add-ons, Open VSX, WordPress.org, the Arch user repository. Each is one or two keyless
// reads. A listing that carries the typed name is a fact about the name ("exists"); it is tied to the person only when its own
// homepage or repository link points at github.com/<typed handle> (Details["linked back"], scored in attribute). Field names are
// from each service's public documentation and are tested on recorded-shape fixtures only (not read live).

var (
	amoBase     = "https://addons.mozilla.org"
	openVSXBase = "https://open-vsx.org"
	wpOrgBase   = "https://api.wordpress.org"
	wpProfile   = "https://profiles.wordpress.org"
	aurBase     = "https://aur.archlinux.org"
)

func init() {
	enrichers = append(enrichers,
		enricher{"mozilla-addons", mozillaAddons},
		enricher{"openvsx", openVSX},
		enricher{"wordpress-org", wordpressOrg},
		enricher{"aur", archAUR},
	)
}

// registryFinding builds the finding every registry reader emits: linked says the listing links back to the typed handle.
func registryFinding(source, link string, d map[string]string, user string, linkTexts []string, ents []models.Entity) models.Finding {
	conf := 0.35
	if hit := linkedBack(user, linkTexts...); hit != "" {
		conf = 0.75
		d["linked back"] = "github.com/" + user
		d["attribution"] = "the listing links to github.com/" + user
	} else {
		d["note"] = "a listing under this name exists; nothing on it links it to the typed handle, so it may belong to someone else"
		ents = nil // a site named by a listing nobody tied to the handle is not a lead
	}
	return profile(source, link, conf, d, ents...)
}

func mozillaAddons(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		Username      string `json:"username"`
		URL           string `json:"url"`
		Homepage      string `json:"homepage"`
		Location      string `json:"location"`
		Occupation    string `json:"occupation"`
		Biography     string `json:"biography"`
		PictureURL    string `json:"picture_url"`
		NumAddons     int    `json:"num_addons_listed"`
		Created       string `json:"created"`
		IsAddonDev    bool   `json:"is_addon_developer"`
		IsArtistTheme bool   `json:"is_artist"`
	}
	if !getJSON(ctx, c, amoBase+"/api/v5/accounts/account/"+esc(user)+"/", &r) || r.ID == 0 || (r.Username != "" && !strings.EqualFold(r.Username, user)) {
		return
	}
	d := map[string]string{"area": "browser extensions", "add-ons listed": strconv.Itoa(r.NumAddons)}
	util.Put(d, "display name", r.Name)
	util.Put(d, "homepage", r.Homepage)
	util.Put(d, "location", r.Location)
	util.Put(d, "occupation", r.Occupation)
	util.Put(d, "bio", util.Clip(stripTags(r.Biography), 300))
	util.Put(d, "created", r.Created)
	util.Put(d, "avatar", r.PictureURL)
	var ents []models.Entity
	if e, ok := siteEnt(r.Homepage, false); ok {
		ents = append(ents, e)
	}
	emit(registryFinding("Mozilla add-ons author", util.FirstNonEmpty(r.URL, amoBase+"/user/"+esc(user)+"/"), d, user, []string{r.Homepage, r.Biography}, ents))
}

func openVSX(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var ns struct {
		Name       string            `json:"name"`
		Verified   bool              `json:"verified"`
		Extensions map[string]string `json:"extensions"`
		Error      string            `json:"error"`
	}
	if !getJSON(ctx, c, openVSXBase+"/api/"+esc(user), &ns) || ns.Error != "" || !strings.EqualFold(ns.Name, user) || len(ns.Extensions) == 0 {
		return
	}
	var names []string
	for n := range ns.Extensions {
		names = append(names, n)
	}
	sortStrings(names)
	first := names[0]
	d := map[string]string{"area": "editor extensions", "extensions": strconv.Itoa(len(names)), "examples": list3(names)}
	if ns.Verified {
		d["namespace verified"] = "yes (the registry checked that the publisher owns the namespace; this does not prove who the person is)"
	}
	// one extension's own metadata says where its source lives; that is the only link that can tie the namespace to a handle
	var ext struct {
		Repository string `json:"repository"`
		Homepage   string `json:"homepage"`
		Bugs       string `json:"bugs"`
		Published  string `json:"timestamp"`
	}
	texts := []string{}
	if getJSON(ctx, c, ns.Extensions[first], &ext) {
		texts = append(texts, ext.Repository, ext.Homepage, ext.Bugs)
		util.Put(d, "repository", ext.Repository)
		util.Put(d, "homepage", ext.Homepage)
		util.Put(d, "latest version published", ext.Published)
	}
	var ents []models.Entity
	if e, ok := siteEnt(ext.Homepage, false); ok {
		ents = append(ents, e)
	}
	emit(registryFinding("Open VSX publisher", openVSXBase+"/user-settings/namespace/"+esc(user), d, user, texts, ents))
}

func wordpressOrg(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Info    struct{ Results int } `json:"info"`
		Plugins []struct {
			Name          string `json:"name"`
			Slug          string `json:"slug"`
			Author        string `json:"author"`
			AuthorProfile string `json:"author_profile"`
			Homepage      string `json:"homepage"`
			Active        int    `json:"active_installs"`
			Added         string `json:"added"`
		} `json:"plugins"`
	}
	q := wpOrgBase + "/plugins/info/1.2/?action=query_plugins&request%5Bauthor%5D=" + url.QueryEscape(user) + "&request%5Bper_page%5D=20"
	if !getJSON(ctx, c, q, &r) || len(r.Plugins) == 0 {
		return
	}
	// the search is by author slug, but only an exact profile link counts: the author field is HTML naming the profile
	var names, texts []string
	installs := 0
	oldest := ""
	for _, p := range r.Plugins {
		prof := strings.ToLower(p.AuthorProfile + " " + p.Author)
		if !strings.Contains(prof, "profiles.wordpress.org/"+strings.ToLower(user)+"/") && !strings.Contains(prof, "profiles.wordpress.org/"+strings.ToLower(user)+"\"") {
			continue
		}
		names = append(names, p.Name)
		installs += p.Active
		texts = append(texts, p.Homepage)
		if p.Added != "" && (oldest == "" || p.Added < oldest) {
			oldest = p.Added
		}
	}
	if len(names) == 0 {
		return
	}
	d := map[string]string{"area": "web publishing", "plugins": strconv.Itoa(len(names)), "examples": list3(names), "active installs (sum, rounded by WordPress.org)": strconv.Itoa(installs)}
	util.Put(d, "first plugin added", oldest)
	var ents []models.Entity
	for _, h := range texts {
		if e, ok := siteEnt(h, false); ok {
			ents = append(ents, e)
			break
		}
	}
	emit(registryFinding("WordPress.org plugin author", wpProfile+"/"+esc(user)+"/", d, user, texts, ents))
}

func archAUR(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Type    string `json:"type"`
		Results []struct {
			Name       string `json:"Name"`
			Maintainer string `json:"Maintainer"`
			URL        string `json:"URL"`
			First      int64  `json:"FirstSubmitted"`
			Votes      int    `json:"NumVotes"`
		} `json:"results"`
	}
	if !getJSON(ctx, c, aurBase+"/rpc/v5/search/"+esc(user)+"?by=maintainer", &r) || len(r.Results) == 0 {
		return
	}
	var names, texts []string
	votes := 0
	var first int64
	for _, p := range r.Results {
		if !strings.EqualFold(p.Maintainer, user) { // the search is a substring match: only the exact maintainer counts
			continue
		}
		names = append(names, p.Name)
		texts = append(texts, p.URL)
		votes += p.Votes
		if p.First > 0 && (first == 0 || p.First < first) {
			first = p.First
		}
	}
	if len(names) == 0 {
		return
	}
	sortStrings(names)
	d := map[string]string{"area": "Linux packaging", "packages maintained": strconv.Itoa(len(names)), "examples": list3(names), "votes": strconv.Itoa(votes)}
	if first > 0 {
		d["first submitted"] = timeFromUnix(first)
	}
	emit(registryFinding("Arch AUR maintainer", aurBase+"/packages?SeB=m&K="+url.QueryEscape(user), d, user, texts, nil))
}
