// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package media

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"runtime"
	"testing"
)

func TestExifToolHemisphereIsStable(t *testing.T) {
	raw := []byte(`[{"EXIF:GPSLatitude":30.5,"EXIF:GPSLatitudeRef":"S","EXIF:GPSLongitude":30.5,"EXIF:GPSLongitudeRef":"W","Composite:GPSLatitude":-30.5,"Composite:GPSLongitude":-30.5}]`)
	for i := 0; i < 60; i++ {
		img := &Image{}
		parseExifTool(raw, img)
		if !img.HasGPS || img.Lat != -30.5 || img.Lon != -30.5 {
			t.Fatalf("run %d: %+v", i, img)
		}
	}
	// only the unsigned EXIF value: the reference decides
	img := &Image{}
	parseExifTool([]byte(`[{"EXIF:GPSLatitude":10,"EXIF:GPSLatitudeRef":"S","EXIF:GPSLongitude":20,"EXIF:GPSLongitudeRef":"E"}]`), img)
	if img.Lat != -10 || img.Lon != 20 {
		t.Fatalf("%+v", img)
	}
}

func TestExifToolSerialKeepsDigits(t *testing.T) {
	img := &Image{}
	parseExifTool([]byte(`[{"EXIF:SerialNumber":12345679012345679,"EXIF:Make":"X"}]`), img)
	if img.Meta["SerialNumber"] != "12345679012345679" {
		t.Fatalf("%v", img.Meta)
	}
}

func TestHugeCanvasIsNotDecoded(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 7000, 7000))); err != nil { // 49 MP
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	img, err := analyse(context.Background(), "https://x.example/a.png", buf.Bytes(), "image/png")
	runtime.ReadMemStats(&after)
	if err != nil || img.Hashed || img.Width != 7000 || img.Height != 7000 {
		t.Fatalf("%+v %v", img, err)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 60<<20 {
		t.Fatalf("allocated %d MB", grew>>20)
	}
}
