// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package bskygraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func run(t *testing.T, h http.HandlerFunc) []models.Finding {
	srv := httptest.NewServer(h)
	defer srv.Close()
	old := api
	api = srv.URL
	defer func() { api = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var got []models.Finding
	_ = New().Scan(context.Background(), models.Target{Username: "alice"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { got = append(got, f) })
	return got
}

func TestOptedOutAccountIsNotRead(t *testing.T) {
	calls := 0
	got := run(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "getProfile") {
			_, _ = w.Write([]byte(`{"did":"did:me","handle":"alice.bsky.social","labels":[{"val":"!no-unauthenticated"}]}`))
			return
		}
		calls++
		_, _ = w.Write([]byte(`{}`))
	})
	if calls != 0 {
		t.Errorf("%d follow-list requests for an account that opted out", calls)
	}
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Errorf("want one not-collected note: %+v", got)
	}
}

func TestRefusedListsAreAGapNotZero(t *testing.T) {
	got := run(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "getProfile") {
			_, _ = w.Write([]byte(`{"did":"did:me","handle":"alice.bsky.social"}`))
			return
		}
		w.WriteHeader(429)
	})
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Errorf("%+v", got)
	}
	got = run(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Errorf("a rate-limited profile must not look like no account: %+v", got)
	}
}
