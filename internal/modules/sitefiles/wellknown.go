// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sitefiles

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/rdap"
)

// blueskyBase is the public Bluesky AppView (a seam for tests).
var blueskyBase = "https://public.api.bsky.app"

var (
	didRe   = regexp.MustCompile(`^did:(?:plc:[a-z2-7]{24}|web:[a-z0-9.\-]+)$`)
	teamRe  = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	fprRe   = regexp.MustCompile(`^(?:[0-9A-F]{2}:){31}[0-9A-F]{2}$`)
	pkgRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+$`)
	bundleR = regexp.MustCompile(`^[A-Za-z0-9\-.]+$`)
)

// registrable is the registrable domain of a host.
func registrable(host string) string {
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	labels := strings.Split(host, ".")
	n := rdap.PublicSuffixLen(labels) + 1
	if len(labels) <= n {
		return host
	}
	return strings.Join(labels[len(labels)-n:], ".")
}

// adsOwnerLinks turns ownerdomain= lines of ads.txt into relations. The owner declared by the site itself is one-way, so it is a
// signal only; a platform named as owner is ignored.
func adsOwnerLinks(host string, lines []string) []models.InfraLink {
	self := registrable(host)
	var out []models.InfraLink
	for _, l := range lines {
		k, v, ok := strings.Cut(l, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "ownerdomain") {
			continue
		}
		o := registrable(v)
		if o == "" || o == self || strings.ContainsAny(o, " /@") || !strings.Contains(o, ".") || models.IsSharedPlatform(o) {
			continue
		}
		out = append(out, models.InfraLink{A: self, B: o, Kind: "ads-owner-domain", Key: o, Weight: models.InfraKindWeight("ads-owner-domain"),
			Sources: []string{"ads.txt"}, Caveat: "the site's own statement; the other site was not checked to say the same"})
	}
	return out
}

func notHTML(b []byte) bool {
	return !strings.Contains(strings.ToLower(string(b[:min(len(b), 300)])), "<html")
}

// wellKnown reads a small, fixed set of standard files under /.well-known/ of the typed domain (about ten requests): app links of
// Android and iOS, the Bluesky handle file, Matrix server delegation and NodeInfo. Nothing is guessed beyond these paths.
func wellKnown(ctx context.Context, c *httpx.Client, domain, base string, emit func(models.Finding)) {
	self := registrable(domain)

	// ---- Android Digital Asset Links ---------------------------------------
	if resp, ok := get(ctx, c, base+"/.well-known/assetlinks.json", 512<<10); ok && notHTML(resp.Body) {
		var al []struct {
			Relation []string `json:"relation"`
			Target   struct {
				Namespace string   `json:"namespace"`
				Package   string   `json:"package_name"`
				Prints    []string `json:"sha256_cert_fingerprints"`
			} `json:"target"`
		}
		if json.Unmarshal(resp.Body, &al) == nil {
			var links []models.InfraLink
			pk := map[string][]string{}
			for _, e := range al {
				if e.Target.Namespace != "android_app" || !pkgRe.MatchString(e.Target.Package) {
					continue
				}
				pkg := e.Target.Package
				links = append(links, models.InfraLink{A: self, B: "app:android:" + pkg, Kind: "app-package", Key: pkg, Weight: models.InfraKindWeight("app-package"), Sources: []string{"assetlinks.json"},
					Caveat: "the site lists the app; the store listing was not read"})
				for _, p := range e.Target.Prints {
					p = strings.ToUpper(strings.TrimSpace(p))
					if !fprRe.MatchString(p) {
						continue
					}
					pk[pkg] = append(pk[pkg], p)
					links = append(links, models.InfraLink{A: self, B: "cert:android:" + p, Kind: "android-signing", Key: p, Weight: models.InfraKindWeight("android-signing"), Sources: []string{"assetlinks.json"},
						Caveat: "an app can be signed by an agency for several clients; a debug key is shared by many developers"})
				}
			}
			if len(links) > 0 {
				var parts []string
				var pkgs []string
				for p := range pk {
					pkgs = append(pkgs, p)
				}
				sort.Strings(pkgs)
				for _, p := range pkgs {
					parts = append(parts, p+" (signing certificate SHA-256 "+strings.Join(pk[p], ", ")+")")
				}
				if len(parts) == 0 {
					for _, l := range links {
						parts = append(parts, l.Key)
					}
				}
				f := models.Finding{Source: "Android app links", Category: "web", URL: base + "/.well-known/assetlinks.json", Status: models.StatusFound, Confidence: 0.85,
					Details: map[string]string{"apps": strings.Join(parts, "; "), "note": "the same signing certificate on another domain's file points to one developer; shown as a relation only when both domains are in the case"}}
				models.EncodeInfraLinks(&f, links)
				emit(f)
			}
		}
	}

	// ---- Apple app-site-association ----------------------------------------
	for _, p := range []string{"/.well-known/apple-app-site-association", "/apple-app-site-association"} {
		resp, ok := get(ctx, c, base+p, 512<<10)
		if !ok || !notHTML(resp.Body) {
			continue
		}
		var aa struct {
			Applinks struct {
				Details []struct {
					AppID  string   `json:"appID"`
					AppIDs []string `json:"appIDs"`
				} `json:"details"`
			} `json:"applinks"`
			Webcred struct {
				Apps []string `json:"apps"`
			} `json:"webcredentials"`
		}
		if json.Unmarshal(resp.Body, &aa) != nil {
			continue
		}
		ids := map[string]bool{}
		for _, d := range aa.Applinks.Details {
			ids[d.AppID] = true
			for _, a := range d.AppIDs {
				ids[a] = true
			}
		}
		for _, a := range aa.Webcred.Apps {
			ids[a] = true
		}
		var links []models.InfraLink
		var shown []string
		teams := map[string]bool{}
		var all []string
		for id := range ids {
			all = append(all, id)
		}
		sort.Strings(all)
		for _, id := range all {
			team, bundle, ok := strings.Cut(id, ".")
			if !ok || !teamRe.MatchString(team) || !bundleR.MatchString(bundle) {
				continue
			}
			shown = append(shown, id)
			links = append(links, models.InfraLink{A: self, B: "app:ios:" + bundle, Kind: "app-package", Key: bundle, Weight: models.InfraKindWeight("app-package"), Sources: []string{"apple-app-site-association"}})
			if !teams[team] {
				teams[team] = true
				links = append(links, models.InfraLink{A: self, B: "team:apple:" + team, Kind: "apple-team", Key: team, Weight: models.InfraKindWeight("apple-team"), Sources: []string{"apple-app-site-association"},
					Caveat: "an agency can publish apps for several clients under one team"})
			}
		}
		if len(links) > 0 {
			f := models.Finding{Source: "iOS app links", Category: "web", URL: base + p, Status: models.StatusFound, Confidence: 0.85,
				Details: map[string]string{"app IDs (Team ID.bundle ID)": list(shown, 12)}}
			models.EncodeInfraLinks(&f, links)
			emit(f)
		}
		break
	}

	// ---- Bluesky handle file ------------------------------------------------
	if resp, ok := get(ctx, c, base+"/.well-known/atproto-did", 4<<10); ok && notHTML(resp.Body) {
		did := strings.TrimSpace(string(resp.Body))
		if didRe.MatchString(did) {
			d := map[string]string{"DID": did}
			var ents []models.Entity
			var links []models.InfraLink
			if handle := blueskyHandle(ctx, c, did); handle != "" {
				d["the Bluesky account's handle"] = handle
				if strings.EqualFold(handle, strings.TrimSpace(domain)) {
					d["check"] = "confirmed both ways: the domain names the account and the account uses the domain as its handle"
					ents = append(ents, models.Entity{Type: models.EntAccount, Value: "bluesky:" + handle, Basis: "the domain's own file names this account and the account's handle is the domain"})
					links = append(links, models.InfraLink{A: self, B: "bluesky:" + did, Kind: "atproto-handle", Key: did, Weight: models.InfraKindWeight("atproto-handle"), TwoWay: true,
						Sources: []string{"atproto-did", "Bluesky profile"}})
				} else {
					d["check"] = "the account does not use this domain as its handle (the file is stale or the handle changed)"
				}
			} else {
				d["check"] = "the Bluesky profile could not be read; only the domain's own file was seen"
			}
			f := models.Finding{Source: "Bluesky handle file", Category: "identity-proof", URL: base + "/.well-known/atproto-did", Status: models.StatusFound, Confidence: 0.8, Details: d, Entities: ents}
			models.EncodeInfraLinks(&f, links)
			emit(f)
		}
	}

	// ---- Matrix server delegation -------------------------------------------
	if resp, ok := get(ctx, c, base+"/.well-known/matrix/server", 8<<10); ok && notHTML(resp.Body) {
		var m struct {
			Server string `json:"m.server"`
		}
		if json.Unmarshal(resp.Body, &m) == nil && strings.TrimSpace(m.Server) != "" {
			emit(models.Finding{Source: "Matrix server file", Category: "web", URL: base + "/.well-known/matrix/server", Status: models.StatusFound, Confidence: 0.8,
				Details: map[string]string{"Matrix homeserver delegated to": strings.TrimSpace(m.Server)}})
		}
	}

	// ---- NodeInfo (fediverse software) --------------------------------------
	if resp, ok := get(ctx, c, base+"/.well-known/nodeinfo", 16<<10); ok && notHTML(resp.Body) {
		var ni struct {
			Links []struct{ Href string } `json:"links"`
		}
		if json.Unmarshal(resp.Body, &ni) == nil {
			for _, l := range ni.Links {
				u, err := url.Parse(l.Href)
				bu, _ := url.Parse(base)
				if err != nil || bu == nil || !strings.EqualFold(u.Host, bu.Host) { // only the file's own host
					continue
				}
				r2, ok := get(ctx, c, base+u.RequestURI(), 32<<10)
				if !ok {
					continue
				}
				var doc struct {
					Software struct{ Name, Version string } `json:"software"`
					Usage    struct {
						Users struct {
							Total int `json:"total"`
						} `json:"users"`
					} `json:"usage"`
				}
				if json.Unmarshal(r2.Body, &doc) == nil && doc.Software.Name != "" {
					d := map[string]string{"software": doc.Software.Name + " " + doc.Software.Version}
					if doc.Usage.Users.Total > 0 {
						d["registered users"] = itoa(doc.Usage.Users.Total)
					}
					emit(models.Finding{Source: "NodeInfo", Category: "web", URL: base + u.RequestURI(), Status: models.StatusFound, Confidence: 0.85, Details: d})
					break
				}
			}
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// blueskyHandle reads the handle of a DID from the public Bluesky AppView ("" when it cannot be read).
func blueskyHandle(ctx context.Context, c *httpx.Client, did string) string {
	resp, ok := get(ctx, c, blueskyBase+"/xrpc/app.bsky.actor.getProfile?actor="+url.QueryEscape(did), 64<<10)
	if !ok {
		return ""
	}
	var p struct {
		Handle string `json:"handle"`
	}
	if json.Unmarshal(resp.Body, &p) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(p.Handle))
}

func list(items []string, max int) string {
	if len(items) > max {
		return strings.Join(items[:max], ", ") + " … (+" + strconv.Itoa(len(items)-max) + " more)"
	}
	return strings.Join(items, ", ")
}
