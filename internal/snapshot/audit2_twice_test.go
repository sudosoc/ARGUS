// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package snapshot

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
)

func TestTakeTwiceSameDirDoesNotFail(t *testing.T) {
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>x</html>") }))
	defer srv.Close()
	c, _ := httpx.New(httpx.Options{})
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if _, err := Take(context.Background(), c, srv.URL+"/p", dir, false, "t"); err != nil {
			t.Fatalf("take %d: %v", i, err)
		}
	}
}
