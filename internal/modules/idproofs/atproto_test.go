// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package idproofs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

type atFix struct {
	txt, wellKnown, profileHandle, labels string
}

func atServer(t *testing.T, f atFix) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/resolve":
			if !strings.HasPrefix(r.URL.Query().Get("name"), "_atproto.") || r.URL.Query().Get("type") != "TXT" {
				t.Errorf("bad DoH query: %s", r.URL.RawQuery)
			}
			if f.txt == "" {
				_, _ = w.Write([]byte(`{"Status":3}`))
				return
			}
			_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"name":"x","type":16,"data":"\"` + f.txt + `\""}]}`))
		case "/.well-known/atproto-did":
			if f.wellKnown == "" {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write([]byte(f.wellKnown + "\n"))
		case "/xrpc/app.bsky.actor.getProfile":
			if f.profileHandle == "" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"did":"did:plc:abc","handle":"` + f.profileHandle + `","displayName":"Sam Lee","description":"hi","createdAt":"2023-05-01T00:00:00Z","labels":[` + f.labels + `]}`))
		default:
			w.WriteHeader(404)
		}
	}))
}

func runAT(t *testing.T, f atFix, own bool) []models.Finding {
	srv := atServer(t, f)
	defer srv.Close()
	ob, od, oa := baseFor, dohBase, bskyAPI
	baseFor = func(string) string { return srv.URL }
	dohBase, bskyAPI = srv.URL+"/resolve", srv.URL
	defer func() { baseFor, dohBase, bskyAPI = ob, od, oa }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	atprotoJob(context.Background(), c, "sam.example-lab.org", own, func(x models.Finding) { got = append(got, x) })
	return got
}

func TestATProtoTwoWayProof(t *testing.T) {
	got := runAT(t, atFix{txt: "did=did:plc:abc", profileHandle: "sam.example-lab.org"}, true)
	if len(got) != 1 || got[0].Confidence < 0.85 || !strings.HasPrefix(got[0].Details["verification"], "two-way") {
		t.Fatalf("%+v", got)
	}
	e := got[0].Entities[0]
	if e.Type != models.EntUsername || !e.Strong || e.Basis == "" {
		t.Errorf("a typed handle with a two-way proof is strong with a basis: %+v", e)
	}
	// the domain of an e-mail address is not the person: same proof, never strong
	if got := runAT(t, atFix{wellKnown: "did:plc:abc", profileHandle: "sam.example-lab.org"}, false); len(got) != 1 || got[0].Entities[0].Strong || got[0].Details["note"] == "" {
		t.Errorf("e-mail domain must not be strong: %+v", got)
	}
}

func TestATProtoOneWayConflictAndOptOut(t *testing.T) {
	if got := runAT(t, atFix{txt: "did=did:plc:abc", profileHandle: "handle.invalid"}, true); len(got) != 1 || len(got[0].Entities) != 0 || got[0].Confidence > 0.5 {
		t.Errorf("one-way: %+v", got)
	}
	if got := runAT(t, atFix{txt: "did=did:plc:abc", wellKnown: "did:plc:other", profileHandle: "sam.example-lab.org"}, true); len(got) != 1 || got[0].Details["conflict"] == "" || len(got[0].Entities) != 0 {
		t.Errorf("conflict: %+v", got)
	}
	if got := runAT(t, atFix{txt: "did=did:plc:abc", profileHandle: "sam.example-lab.org", labels: `{"val":"!no-unauthenticated"}`}, true); len(got) != 0 {
		t.Errorf("an account that hides from signed-out visitors must not be reported: %+v", got)
	}
	if got := runAT(t, atFix{}, true); len(got) != 0 {
		t.Errorf("no record, no finding: %+v", got)
	}
	if got := runAT(t, atFix{txt: "v=spf1 -all"}, true); len(got) != 0 {
		t.Errorf("an unrelated TXT record: %+v", got)
	}
}

func TestATProtoDomains(t *testing.T) {
	list, typed := atprotoDomains(models.Target{Domain: "Example-Lab.org", Username: "sam.bsky.social", Alias: "plainhandle", Email: "x@corp.example"})
	if strings.Join(list, ",") != "example-lab.org,sam.bsky.social,corp.example" || !typed["example-lab.org"] || !typed["sam.bsky.social"] || typed["corp.example"] {
		t.Errorf("domains %v %v", list, typed)
	}
	if l, _ := atprotoDomains(models.Target{Email: "a@gmail.com", Username: "gargron@mastodon.social"}); len(l) != 0 {
		t.Errorf("free mail and name@server are not domains: %v", l)
	}
}
