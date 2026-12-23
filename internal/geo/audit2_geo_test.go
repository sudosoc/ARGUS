// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package geo

import (
	"slices"
	"testing"
)

func TestInferRangeKeepsEveryOffsetInside(t *testing.T) {
	for tz := -11; tz <= 14; tz++ {
		var h [24]int
		for l := 0; l < 24; l++ {
			if l >= 7 {
				h[((l-tz)%24+24)%24] = 12
			}
		}
		r, ok := InferRange(h)
		if !ok || !r.Contains(float64(tz)) || r.Lo == r.Hi {
			t.Errorf("true %d: %s (ok=%v)", tz, r.Label(), ok)
		}
		if (tz == 12 || tz == 13) && !r.Wrapped {
			t.Errorf("true %d must be marked as cut at the date line", tz)
		}
	}
}

func TestPlacesInTextBios(t *testing.T) {
	cases := map[string][]string{
		"Based in Cairo, Egypt. Love coffee":     {"Cairo, Egypt"},
		"Based in Cairo. Software Engineer at X": {"Cairo"},
		"📍Cairo, Egypt":                          {"Cairo, Egypt"},
		"based in Rio de Janeiro":                {"Rio de Janeiro"},
		"مقيم في القاهرة":                        {"القاهرة"},
		"📍 القاهرة، مصر":                         {"القاهرة، مصر"},
		"Graduated from Harvard University":      nil,
		"Quotes from Steve Jobs":                 nil,
	}
	for in, want := range cases {
		got := PlacesInText(in)
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCleanAndNominatimTypes(t *testing.T) {
	if got := Clean("Remote | Cairo"); got != "Cairo" {
		t.Errorf("got %q", got)
	}
	for _, typ := range []string{"shop", "continent"} {
		if parseNominatim([]byte(`[{"lat":"1","lon":"2","addresstype":"`+typ+`","address":{"country":"X"}}]`)) != nil {
			t.Errorf("%s must not be a place", typ)
		}
	}
	if p := parseNominatim([]byte(`[{"lat":"1","lon":"2","addresstype":"city","address":{"city":"Cairo"}}]`)); p == nil || p.Precision != "city" {
		t.Error("a city stays a city")
	}
}
