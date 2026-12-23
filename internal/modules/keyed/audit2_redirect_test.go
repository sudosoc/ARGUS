// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keyed

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// A redirect to another host must never receive a saved key (custom headers and ?key= are not stripped by net/http).
func TestKeyNotHandedToRedirectTarget(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/x", http.StatusFound)
	}))
	defer first.Close()
	old := map[string]string{}
	for k, v := range bases {
		old[k] = v
		bases[k] = first.URL
	}
	defer func() {
		for k, v := range old {
			bases[k] = v
		}
	}()
	s := New(func(string) (string, bool) { return secret, true })
	out := scan(t, s, models.Target{IP: "192.0.2.1", Domain: "example.org", Email: "a@example.org", Company: "Example"})
	if hits.Load() != 0 {
		t.Fatalf("the other host received %d request(s)", hits.Load())
	}
	if len(out) == 0 {
		t.Error("a redirect should be reported as an error finding")
	}
}
