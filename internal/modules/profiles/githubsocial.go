// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// githubSocial reads the networks the GitHub account's owner linked on the profile itself (GET /users/<u>/social_accounts:
// provider + url, one request). Only the owner can add them, so each one is an owner-stated cross-reference; like every GitHub
// reading it stays non-strong until the account itself is corroborated (see attribute: the GitHub readings stand or fall together).
func init() { enrichers = append(enrichers, enricher{"github-social", githubSocial}) }

func githubSocial(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var accts []struct {
		Provider string `json:"provider"`
		URL      string `json:"url"`
	}
	if !getJSON(ctx, c, ghAPI+"/users/"+esc(user)+"/social_accounts", &accts) || len(accts) == 0 {
		return
	}
	d := map[string]string{"note": "networks the account's owner linked on the GitHub profile"}
	var lines []string
	var ents []models.Entity
	basis := "linked by the owner on the GitHub profile (social_accounts)"
	seen := map[string]bool{}
	for _, a := range accts {
		link := strings.TrimSpace(a.URL)
		if !strings.HasPrefix(strings.ToLower(link), "http") || seen[strings.ToLower(link)] {
			continue
		}
		seen[strings.ToLower(link)] = true
		lines = append(lines, a.Provider+": "+link)
		if e, ok := socialEntity(a.Provider, link); ok {
			e.Basis = basis
			ents = append(ents, e)
		}
		if len(lines) >= 20 {
			break
		}
	}
	if len(lines) == 0 {
		return
	}
	d["linked accounts"] = strings.Join(lines, "; ")
	emit(profile("GitHub social accounts", ghWeb+"/"+esc(user), 0.9, d, ents...))
}

var (
	mastoPath = regexp.MustCompile(`^/@([A-Za-z0-9_.-]+)/?$`)
	bskyPath  = regexp.MustCompile(`^/profile/([A-Za-z0-9_.:-]+)/?$`)
	xPath     = regexp.MustCompile(`^/([A-Za-z0-9_]{1,15})/?$`)
)

// socialEntity maps one linked account to the entity the engine can follow: a username (X, Mastodon name@server, Bluesky handle)
// is Strong (the owner stated it); anything else is kept as a plain URL that is shown, not followed.
func socialEntity(provider, link string) (models.Entity, bool) {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return models.Entity{}, false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch strings.ToLower(provider) {
	case "twitter", "x":
		if m := xPath.FindStringSubmatch(u.Path); m != nil {
			return userEnt(m[1], true)
		}
	case "mastodon":
		if m := mastoPath.FindStringSubmatch(u.Path); m != nil && strings.Contains(host, ".") {
			return userEnt(m[1]+"@"+host, true)
		}
	case "bluesky":
		if m := bskyPath.FindStringSubmatch(u.Path); m != nil && !strings.HasPrefix(m[1], "did:") {
			return userEnt(m[1], true)
		}
	}
	return models.Entity{Type: models.EntURL, Value: link}, true
}
