// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/health"
)

func TestHealthStreamsOneLinePerService(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			w.WriteHeader(500)
		}
	}))
	defer up.Close()
	old := health.Sources
	health.Sources = []health.Source{{Name: "a", Used: "x", URL: up.URL + "/a"}, {Name: "b", Used: "x", URL: up.URL + "/down"}}
	defer func() { health.Sources = old }()

	ts := newTestServer(t)
	resp := do(t, "GET", ts.URL+"/api/health?stream=1", "", authed())
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	got := map[string]bool{}
	for sc.Scan() {
		var r health.Result
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("not a JSON line: %q", sc.Text())
		}
		got[r.Name] = r.OK
	}
	if len(got) != 2 || !got["a"] || got["b"] {
		t.Errorf("one line per service with its outcome: %v", got)
	}
}
