// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestOpenLibraryExactNameOnly(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		_, _ = w.Write([]byte(`{"docs":[{"key":"OL1A","name":"Ada Lovelace","top_work":"Notes","work_count":3,"birth_date":"1815"},{"key":"OL2A","name":"Grace Hopper","top_work":"Other","work_count":1},{"name":"Ada Lovelace"}]}`))
	}))
	defer srv.Close()
	old := openLibraryBase
	openLibraryBase = srv.URL
	defer func() { openLibraryBase = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	openLibrary(context.Background(), c, models.Target{FullName: "Seif"}, func(f models.Finding) { got = append(got, f) })
	if n.Load() != 0 {
		t.Fatal("a one-word name must not be searched")
	}
	openLibrary(context.Background(), c, models.Target{FullName: "Ada Lovelace"}, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Confidence > 0.4 || got[0].Record.Headline != "author of Notes and 2 other works" {
		t.Fatalf("%+v", got)
	}
	if _, has := got[0].Details["birth"]; has || got[0].Record.Bio != "" {
		t.Errorf("birth data must not be shown: %+v", got[0])
	}
}
