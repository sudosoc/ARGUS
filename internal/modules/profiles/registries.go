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

// Package registries and code hosts that publish a public author page without a key: NuGet (owner query), Packagist
// (vendor package list) and Bitbucket (workspace). One request each; the typed username is the only thing sent.
// Existence is stated as existence: a registry that has packages under a name says nothing about who owns the name
// elsewhere, so the confidence stays modest and the account is not tied to a person here.

var (
	nugetBase     = "https://azuresearch-usnc.nuget.org"
	packagistBase = "https://packagist.org"
	bitbucketBase = "https://api.bitbucket.org"
)

func init() {
	enrichers = append(enrichers,
		enricher{"nuget", nugetOwner},
		enricher{"packagist", packagistVendor},
		enricher{"bitbucket", bitbucketWorkspace},
	)
}

func nugetOwner(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		TotalHits int `json:"totalHits"`
		Data      []struct {
			ID            string   `json:"id"`
			Authors       []string `json:"authors"`
			Owners        []string `json:"owners"`
			TotalDownload int64    `json:"totalDownloads"`
			ProjectURL    string   `json:"projectUrl"`
		} `json:"data"`
	}
	if !util.GetJSON(ctx, c, nugetBase+"/query?take=20&q=owner:"+url.QueryEscape(user), &r) || len(r.Data) == 0 {
		return
	}
	var names, authors []string
	var dl int64
	var ents []models.Entity
	seen := map[string]bool{}
	for _, p := range r.Data {
		owned := false
		for _, o := range p.Owners {
			owned = owned || strings.EqualFold(o, user)
		}
		if !owned {
			continue // the search is fuzzy; only packages that list the name as owner count
		}
		names = append(names, p.ID)
		dl += p.TotalDownload
		for _, a := range p.Authors {
			if a = strings.TrimSpace(a); a != "" && !seen[strings.ToLower(a)] {
				seen[strings.ToLower(a)] = true
				authors = append(authors, a)
			}
		}
		if x, ok := siteEnt(p.ProjectURL, false); ok {
			ents = append(ents, x)
		}
	}
	if len(names) == 0 {
		return
	}
	d := map[string]string{"area": "open source", "packages": strconv.Itoa(len(names)), "examples": list3(names), "downloads": strconv.FormatInt(dl, 10),
		"note": "packages that list this name as owner; the author names are what the packages state, not a verified identity"}
	util.Put(d, "authors named on packages", strings.Join(authors, ", "))
	emit(profile("NuGet owner", "https://www.nuget.org/profiles/"+esc(user), 0.5, d, ents...))
}

func packagistVendor(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		PackageNames []string `json:"packageNames"`
	}
	if !util.GetJSON(ctx, c, packagistBase+"/packages/list.json?vendor="+url.QueryEscape(strings.ToLower(user)), &r) || len(r.PackageNames) == 0 {
		return
	}
	d := map[string]string{"area": "open source", "packages": strconv.Itoa(len(r.PackageNames)), "examples": list3(r.PackageNames),
		"note": "packages published under this vendor name"}
	emit(profile("Packagist vendor", "https://packagist.org/packages/"+esc(strings.ToLower(user))+"/", 0.5, d))
}

func bitbucketWorkspace(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Slug      string `json:"slug"`
		Name      string `json:"name"`
		Type      string `json:"type"`
		CreatedOn string `json:"created_on"`
		Links     struct {
			HTML struct {
				Href string `json:"href"`
			} `json:"html"`
			Avatar struct {
				Href string `json:"href"`
			} `json:"avatar"`
		} `json:"links"`
	}
	if !util.GetJSON(ctx, c, bitbucketBase+"/2.0/workspaces/"+esc(user), &r) || !strings.EqualFold(r.Slug, user) {
		return
	}
	d := map[string]string{"area": "open source"}
	if !strings.EqualFold(strings.TrimSpace(r.Name), user) {
		realName(d, r.Name) // a workspace name equal to the handle is not a name
	}
	util.Put(d, "created", r.CreatedOn)
	util.Put(d, "picture", r.Links.Avatar.Href)
	emit(profile("Bitbucket workspace", util.FirstNonEmpty(r.Links.HTML.Href, "https://bitbucket.org/"+esc(user)+"/"), 0.5, d, nameEnt(d, nil)...))
}

func list3(s []string) string {
	if len(s) > 3 {
		s = s[:3]
	}
	return strings.Join(s, ", ")
}
