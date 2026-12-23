// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sitefiles

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

const fpr = "9A:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF"

func runWellKnown(t *testing.T, mux *http.ServeMux, domainOf func(string) string) (map[string]models.Finding, []models.InfraLink) {
	t.Helper()
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	c, _ := httpx.New(httpx.Options{Timeout: 5 * time.Second, InsecureTLS: true})
	got := map[string]models.Finding{}
	var links []models.InfraLink
	host := strings.TrimPrefix(srv.URL, "https://")
	wellKnown(context.Background(), c, domainOf(host), srv.URL, func(f models.Finding) {
		got[f.Source] = f
		if raw := f.Details[models.DetailInfraLinks]; raw != "" {
			var l []models.InfraLink
			if err := json.Unmarshal([]byte(raw), &l); err != nil {
				t.Fatal(err)
			}
			links = append(links, l...)
		}
	})
	return got, links
}

func TestWellKnownAppLinksAndHandle(t *testing.T) {
	bsky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"did":"did:plc:abcdefghijklmnopqrstuvwx","handle":"ex.test"}`)
	}))
	defer bsky.Close()
	old := blueskyBase
	blueskyBase = bsky.URL
	defer func() { blueskyBase = old }()
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/assetlinks.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"relation":["delegate_permission/common.handle_all_urls"],"target":{"namespace":"android_app","package_name":"com.ex.shop","sha256_cert_fingerprints":["%s","bad"]}},{"target":{"namespace":"web","site":"https://x"}}]`, fpr)
	})
	mux.HandleFunc("/.well-known/apple-app-site-association", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"applinks":{"details":[{"appIDs":["ABCDE12345.com.ex.shop","ABCDE12345.com.ex.pay"],"components":[]}]},"webcredentials":{"apps":["ABCDE12345.com.ex.shop"]}}`)
	})
	mux.HandleFunc("/.well-known/atproto-did", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "did:plc:abcdefghijklmnopqrstuvwx\n") })
	mux.HandleFunc("/.well-known/matrix/server", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"m.server":"matrix.ex.test:443"}`) })
	mux.HandleFunc("/.well-known/nodeinfo", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"links":[{"rel":"x","href":"https://evil.example/ni"},{"rel":"y","href":"https://%s/nodeinfo/2.0"}]}`, r.Host)
	})
	mux.HandleFunc("/nodeinfo/2.0", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"software":{"name":"mastodon","version":"4.2"},"usage":{"users":{"total":12}}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>soft 404</html>") })
	got, links := runWellKnown(t, mux, func(string) string { return "ex.test" })
	if f := got["Android app links"]; !strings.Contains(f.Details["apps"], "com.ex.shop") || !strings.Contains(f.Details["apps"], fpr) || strings.Contains(f.Details["apps"], "bad") {
		t.Fatalf("android: %+v", f)
	}
	if f := got["iOS app links"]; !strings.Contains(f.Details["app IDs (Team ID.bundle ID)"], "ABCDE12345.com.ex.pay") {
		t.Fatalf("ios: %+v", f)
	}
	h := got["Bluesky handle file"]
	if len(h.Entities) != 1 || h.Entities[0].Value != "bluesky:ex.test" || h.Entities[0].Basis == "" || !strings.Contains(h.Details["check"], "both ways") {
		t.Fatalf("bluesky: %+v", h)
	}
	if got["Matrix server file"].Details["Matrix homeserver delegated to"] != "matrix.ex.test:443" {
		t.Errorf("matrix")
	}
	if got["NodeInfo"].Details["software"] != "mastodon 4.2" || got["NodeInfo"].Details["registered users"] != "12" {
		t.Errorf("nodeinfo: %+v", got["NodeInfo"])
	}
	kinds := map[string]int{}
	for _, l := range links {
		kinds[l.Kind]++
		if l.A != "ex.test" {
			t.Errorf("A must be the registrable domain: %+v", l)
		}
	}
	if kinds["android-signing"] != 1 || kinds["apple-team"] != 1 || kinds["app-package"] != 3 || kinds["atproto-handle"] != 1 {
		t.Errorf("link kinds: %v", kinds)
	}
}

func TestBlueskyHandleMismatchIsNotConfirmed(t *testing.T) {
	bsky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"handle":"someone-else.bsky.social"}`) }))
	defer bsky.Close()
	old := blueskyBase
	blueskyBase = bsky.URL
	defer func() { blueskyBase = old }()
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/atproto-did", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "did:plc:abcdefghijklmnopqrstuvwx") })
	got, links := runWellKnown(t, mux, func(string) string { return "ex.test" })
	f := got["Bluesky handle file"]
	if len(f.Entities) != 0 || len(links) != 0 || !strings.Contains(f.Details["check"], "does not use this domain") {
		t.Fatalf("%+v", f)
	}
}

func TestWellKnownIgnoresSoft404sAndInvalidIDs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/atproto-did", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "not a did") })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>everything is 200</html>") })
	got, _ := runWellKnown(t, mux, func(string) string { return "ex.test" })
	if len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestAdsOwnerdomainLinkSkipsSelfAndPlatforms(t *testing.T) {
	ls := adsOwnerLinks("shop.ex.test", []string{"ownerdomain=ex.test", "ownerdomain=Parent-Corp.test", "ownerdomain=cloudfront.net", "managerdomain=ads.test", "contact=a@b.c"})
	if len(ls) != 1 || ls[0].B != "parent-corp.test" || ls[0].A != "ex.test" || ls[0].Weight != 0.5 {
		t.Fatalf("%+v", ls)
	}
}
