// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package idproofs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func TestAddressesSkipFreeMailAndKeepOwnDomains(t *testing.T) {
	got := addresses(models.Target{Email: "Sam@Example-Lab.org", Username: "gargron@mastodon.social"})
	if strings.Join(got, ",") != "sam@example-lab.org,gargron@mastodon.social" {
		t.Errorf("addresses: %v", got)
	}
	if len(addresses(models.Target{Email: "someone@gmail.com"})) != 0 {
		t.Error("a free mail provider publishes nothing for its users")
	}
}

func TestWebFingerAndNIP05(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/webfinger":
			if r.URL.Query().Get("resource") == "acct:sam@example-lab.org" {
				_, _ = w.Write([]byte(`{"subject":"acct:sam@example-lab.org","aliases":["https://social.example-lab.org/@sam"],"links":[{"rel":"http://webfinger.net/rel/profile-page","href":"https://social.example-lab.org/@sam"},{"rel":"self","href":"https://social.example-lab.org/users/sam"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"subject":"acct:someone-else@example-lab.org","links":[{"rel":"self","href":"https://x.example/u"}]}`))
		case "/.well-known/nostr.json":
			if r.URL.Query().Get("name") == "sam" {
				_, _ = w.Write([]byte(`{"names":{"sam":"b0635d6a9851d3aed0cd6c495b282167acf761729078d975fc341b22650b07b9"},"relays":{"b0635d6a9851d3aed0cd6c495b282167acf761729078d975fc341b22650b07b9":["wss://relay.example"]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"names":{}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := baseFor
	baseFor = func(string) string { return srv.URL }
	oldDoH := dohBase
	dohBase = srv.URL + "/resolve"
	defer func() { baseFor, dohBase = old, oldDoH }()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var mu sync.Mutex
	got := map[string]models.Finding{}
	run := func(email string) {
		if err := New().Scan(context.Background(), models.Target{Email: email}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); got[f.Source] = f; mu.Unlock() }); err != nil {
			t.Fatal(err)
		}
	}
	run("sam@example-lab.org")
	wf := got["WebFinger sam@example-lab.org"]
	if wf.Status != models.StatusFound || !strings.Contains(wf.Details["links"], "profile-page") || len(wf.Entities) == 0 {
		t.Errorf("webfinger: %+v", wf)
	}
	if n := got["Nostr NIP-05 sam@example-lab.org"]; n.Details["public key (hex)"] == "" || n.Details["relays"] != "wss://relay.example" {
		t.Errorf("nip05: %+v", n)
	}
	got = map[string]models.Finding{}
	run("other@example-lab.org") // the server answers about another subject: nothing may be reported
	if len(got) != 0 {
		t.Errorf("an answer about another subject was reported: %v", got)
	}
}

func TestLibravatarOnlyWhenARegisteredAvatarAnswers(t *testing.T) {
	sum := sha256.Sum256([]byte("sam@gmail.com"))
	known := "/avatar/" + hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == known && r.URL.Query().Get("d") == "404" {
			_, _ = w.Write([]byte("PNGDATA"))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	old := libravatarBase
	defer func() { libravatarBase = old }()
	libravatarBase = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	libravatar(context.Background(), c, "nobody@gmail.com", func(f models.Finding) { got = append(got, f) })
	if len(got) != 0 {
		t.Errorf("a 404 was reported as an avatar: %+v", got)
	}
	libravatar(context.Background(), c, "sam@gmail.com", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Source != "Libravatar" {
		t.Errorf("registered avatar missed: %+v", got)
	}
}
