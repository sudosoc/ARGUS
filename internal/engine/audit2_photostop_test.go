// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

// Stop during the picture stage keeps the pictures already downloaded and does not list the cut-off one as broken.
func TestStopKeepsDownloadedPictures(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	person := pngOf(200, 200, 11)
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/fast", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(person)
	})
	mux.HandleFunc("/hang", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	rep := &models.Report{}
	for _, p := range []string{"/fast", "/hang"} {
		rep.Entities = append(rep.Entities, models.Entity{Type: models.EntImage, Value: srv.URL + p, Source: "t: " + p})
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(400 * time.Millisecond); cancel() }()
	e.photoStage(ctx, rep)
	got := 0
	for _, p := range rep.Photos {
		if p.SHA256 != "" {
			got++
		} else if p.Error != "" {
			t.Errorf("a download cut off by Stop is not a broken picture: %+v", p)
		}
	}
	if got != 1 {
		t.Fatalf("want the one finished picture kept, got %d of %d", got, len(rep.Photos))
	}
}
