// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package geo

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestInferOffset(t *testing.T) {
	// active 08:00-22:00 local at UTC+2 => UTC 06..20, quiet 21..05 UTC
	var h [24]int
	for hr := 6; hr <= 20; hr++ {
		h[hr] = 20
	}
	off, conf, ok := InferOffset(h)
	if !ok || off != 2 || conf < 0.3 {
		t.Fatalf("offset=%v conf=%v ok=%v", off, conf, ok)
	}
	var flat [24]int
	for i := range flat {
		flat[i] = 10
	}
	if _, _, ok := InferOffset(flat); ok {
		t.Fatal("flat activity should give no estimate")
	}
	var few [24]int
	few[5] = 3
	if _, _, ok := InferOffset(few); ok {
		t.Fatal("too few events accepted")
	}
}

func TestAnalyseClusters(t *testing.T) {
	pts := []models.GeoPoint{
		{Label: "Cairo, Egypt", Kind: "self-declared", Lat: 30.04, Lon: 31.23, Country: "Egypt", CountryCode: "EG", Precision: "city", Weight: 0.7},
		{Label: "Giza", Kind: "self-declared", Lat: 30.01, Lon: 31.21, Country: "Egypt", CountryCode: "EG", Precision: "city", Weight: 0.7},
		{Label: "EG", Kind: "phone", Lat: 26, Lon: 30, Country: "Egypt", CountryCode: "EG", Precision: "country", Weight: 0.2},
		{Label: "Berlin", Kind: "ip", Lat: 52.5, Lon: 13.4, Country: "Germany", CountryCode: "DE", Precision: "city", Weight: 0.3},
	}
	s := Analyse(pts, "Cairo", &Place{Lat: 30.04, Lon: 31.23, CountryCode: "EG", Precision: "city"})
	if len(s.Clusters) != 2 || s.Clusters[0].CountryCode != "EG" || len(s.Clusters[0].Points) != 3 {
		t.Fatalf("clusters: %+v", s.Clusters)
	}
	if s.Clusters[0].Score <= 0.9 || s.GivenFit != "agrees" {
		t.Fatalf("score=%v fit=%s", s.Clusters[0].Score, s.GivenFit)
	}
	if s.Conflict != "" {
		t.Fatalf("unexpected conflict: %s", s.Conflict)
	}
}

func TestClean(t *testing.T) {
	for _, junk := range []string{"Remote", "Earth", "🌍", "n/a", "  "} {
		if Clean(junk) != "" {
			t.Errorf("%q should be junk", junk)
		}
	}
	if Clean("Cairo, Egypt 🇪🇬") != "Cairo, Egypt" {
		t.Errorf("got %q", Clean("Cairo, Egypt 🇪🇬"))
	}
}

func TestPlacesInText(t *testing.T) {
	got := PlacesInText("Security engineer. Based in Cairo, Egypt and building tools. Originally from Lyon.")
	if len(got) != 2 || got[0] != "Cairo, Egypt" || got[1] != "Lyon" {
		t.Fatalf("got %q", got)
	}
	if len(PlacesInText("I work remotely and like coffee")) != 0 {
		t.Fatal("false positive")
	}
}

// P5: the sign convention. Someone in Egypt (UTC+2, December) is asleep from about 22:00 to 05:00 UTC.
func TestInferOffsetEgypt(t *testing.T) {
	var h [24]int
	for hour := 6; hour <= 20; hour++ { // awake 08:00-22:00 local
		h[hour] = 12
	}
	off, _, ok := InferOffset(h)
	if !ok || off != 2 {
		t.Fatalf("UTC+2 expected, got %v %v", off, ok)
	}
	if OffsetLabel(off) != "UTC+02:00" {
		t.Errorf("label %s", OffsetLabel(off))
	}
	// the same person seen from the other side of the world sleeps at a different UTC hour
	var us [24]int
	for hour := 12; hour <= 26; hour++ { // awake 07:00-21:00 at UTC-5
		us[hour%24] = 12
	}
	// the estimate is good to about an hour (it assumes the quiet window is centred on 03:30 local): the sign is what must be right
	if off, _, ok := InferOffset(us); !ok || off > -4 || off < -6 {
		t.Errorf("about UTC-5 expected, got %v %v", off, ok)
	}
}

func TestSampleGates(t *testing.T) {
	week := Sample{Events: 300, ActiveDays: 7, SpanDays: 7} // a dense week: plenty of events, no rhythm
	if week.TZReason() == "" || week.WeekReason() == "" {
		t.Error("one week must not support a timezone or a weekday pattern")
	}
	if !strings.Contains(week.TZReason(), "300 public events on 7 days over 7 days") {
		t.Errorf("the reason states the sample: %s", week.TZReason())
	}
	ok := Sample{Events: 200, ActiveDays: 30, SpanDays: 60}
	if ok.TZReason() != "" || ok.WeekReason() != "" {
		t.Errorf("two months of activity is enough: %q %q", ok.TZReason(), ok.WeekReason())
	}
	if (Sample{Events: 79, ActiveDays: 30, SpanDays: 60}).TZReason() == "" || (Sample{Events: 200, ActiveDays: 9, SpanDays: 60}).TZReason() == "" || (Sample{Events: 200, ActiveDays: 30, SpanDays: 20}).TZReason() == "" {
		t.Error("each minimum is enforced on its own")
	}
	if ok.Scale() != 1 || (Sample{SpanDays: 30}).Scale() != 0.5 || (Sample{SpanDays: 1}).Scale() != 0.3 {
		t.Errorf("scale: %v %v %v", ok.Scale(), (Sample{SpanDays: 30}).Scale(), (Sample{SpanDays: 1}).Scale())
	}
}
