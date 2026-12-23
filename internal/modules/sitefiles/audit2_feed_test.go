// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sitefiles

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// A feed address that the page names on another host is not an address the operator typed: it must not be read when it
// is private (the private-address test hook is OFF here).
func TestFeedOnAnotherPrivateHostIsNotRead(t *testing.T) {
	var hits atomic.Int32
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `<rss><channel><title>secret</title><item><author>Admin Person</author></item></channel></rss>`)
	}))
	defer inner.Close()
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><link rel="alternate" type="application/rss+xml" href="%s/admin"></head></html>`, inner.URL)
	}))
	defer page.Close()
	c, _ := httpx.New(httpx.Options{Timeout: 5 * time.Second, InsecureTLS: true})
	var got []models.Finding
	feeds(context.Background(), c, page.URL, func(f models.Finding) { got = append(got, f) })
	if hits.Load() != 0 || len(got) != 0 {
		t.Fatalf("private feed host was read: hits=%d findings=%d", hits.Load(), len(got))
	}
}
