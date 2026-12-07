// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

func pngOf(w, h int, seed int) []byte {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			v := uint8((x*seed + y*(seed+3)) % 251)
			im.Set(x, y, color.RGBA{v, uint8(int(v) * 3 % 255), uint8(x % 255), 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}

// A picture is judged by what was downloaded: a landscape banner served as an "avatar" and a default shown for many accounts are
// kept in the list with the reason, never compared or grouped; a real square picture is untouched.
func TestPhotoStageSetsBrandArtworkApart(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	banner, person := pngOf(262, 200, 7), pngOf(200, 200, 11)
	shared := pngOf(120, 120, 5)
	mux := http.NewServeMux()
	serve := func(b []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(b)
		}
	}
	mux.HandleFunc("/unavatar.io/twitch/x", serve(banner))
	mux.HandleFunc("/avatar/real", serve(person))
	for _, p := range []string{"/a/avatar1", "/b/avatar2", "/c/avatar3"} {
		mux.HandleFunc(p, serve(shared))
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	rep := &models.Report{}
	for _, p := range []string{"/unavatar.io/twitch/x", "/avatar/real", "/a/avatar1", "/b/avatar2", "/c/avatar3"} {
		rep.Entities = append(rep.Entities, models.Entity{Type: models.EntImage, Value: srv.URL + p, Source: "t: " + p})
	}
	e.photoStage(context.Background(), rep)

	by := map[string]models.Photo{}
	for _, p := range rep.Photos {
		by[p.URL[len(srv.URL):]] = p
	}
	if by["/unavatar.io/twitch/x"].Brand == "" {
		t.Errorf("a 262x200 banner served as an avatar was kept as a portrait: %+v", by["/unavatar.io/twitch/x"])
	}
	if by["/avatar/real"].Brand != "" {
		t.Errorf("a square picture was flagged: %q", by["/avatar/real"].Brand)
	}
	for _, p := range []string{"/a/avatar1", "/b/avatar2", "/c/avatar3"} {
		if by[p].Brand == "" || by[p].Group != 0 {
			t.Errorf("%s: a default shown for three accounts must be flagged and ungrouped: %+v", p, by[p])
		}
	}
	for _, f := range rep.Findings {
		if f.Module == "photos" {
			t.Errorf("a same-picture finding was made from brand artwork: %s", f.Source)
		}
	}
}
