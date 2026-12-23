// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// With the private-address test hook OFF every loopback server is "private", so the first host is allowed through the
// plain transport only by using a httptest server we reach via the hook... Instead: the redirect target must be refused
// even though the first request was unguarded.
func TestRedirectToAnotherHostIsGuarded(t *testing.T) {
	var hits atomic.Int32
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write([]byte("secret")) }))
	defer inner.Close()
	outer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inner.URL+"/x", http.StatusFound)
	}))
	defer outer.Close()
	c, _ := New(Options{Timeout: 5 * time.Second})
	// the first request is to a typed (unguarded) host; the redirect leaves that host
	resp, err := c.Do(context.Background(), Request{URL: outer.URL + "/", NoRetry: true})
	if err == nil && resp.StatusCode == 200 {
		t.Fatalf("redirect to another private host was followed: %q", resp.Body)
	}
	if hits.Load() != 0 {
		t.Fatal("the redirect target was contacted")
	}
}

func TestSameHostRedirectStillWorks(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	s := httptest.NewServer(mux)
	defer s.Close()
	c, _ := New(Options{Timeout: 5 * time.Second})
	resp, err := c.Do(context.Background(), Request{URL: s.URL + "/a", NoRetry: true})
	if err != nil || string(resp.Body) != "ok" {
		t.Fatalf("%v %v", resp, err)
	}
}

func TestWithPublicOnlyRefusesPrivate(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer s.Close()
	c, _ := New(Options{Timeout: 5 * time.Second})
	if _, err := c.Do(WithPublicOnly(context.Background()), Request{URL: s.URL, NoRetry: true}); err == nil {
		t.Fatal("private address read under WithPublicOnly")
	}
}
