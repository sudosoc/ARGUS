// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package phone

import (
	"context"
	"testing"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

func run(t *testing.T, tg models.Target) []models.Finding {
	t.Helper()
	var out []models.Finding
	if err := New().Scan(context.Background(), tg, scanner.Deps{}, func(f models.Finding) { out = append(out, f) }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestValidInternationalNumber(t *testing.T) {
	fs := run(t, models.Target{Phone: "+442071838750"})
	if len(fs) != 1 || fs[0].Details["region (ISO)"] != "GB" || fs[0].Details["valid"] != "yes" ||
		fs[0].Details["E.164"] != "+442071838750" || fs[0].Details["line type"] != "fixed line" {
		t.Fatalf("%+v", fs)
	}
}

func TestNationalNumberNeedsRegionHint(t *testing.T) {
	if fs := run(t, models.Target{Phone: "2071838750"}); len(fs) != 1 || fs[0].Status != models.StatusUncertain {
		t.Fatalf("no region: should be uncertain with a hint: %+v", fs)
	}
	fs := run(t, models.Target{Phone: "02071838750", Location: "London, United Kingdom"})
	if len(fs) != 1 || fs[0].Details["region (ISO)"] != "GB" {
		t.Fatalf("location hint should resolve the region: %+v", fs)
	}
}

func TestRegionInference(t *testing.T) {
	if n := Normalize("0020 10 1234 5678"); n != "+20 10 1234 5678" {
		t.Errorf("00 prefix: %q", n)
	}
	if r, how := Region("+201012345678", ""); r != "" || how != "stated" {
		t.Errorf("stated: %q %q", r, how)
	}
	if r, how := Region("01012345678", "القاهرة"); r != "EG" || how != "location" {
		t.Errorf("Arabic city: %q %q", r, how)
	}
	if r, how := RegionFor(models.Target{Phone: "01012345678", FullName: "سيف السيد"}); r != "EG" || how != "script" {
		t.Errorf("an Arabic name and an Egyptian-only number: %q %q", r, how)
	}
	if r, how := RegionFor(models.Target{Phone: "01012345678", Email: "a@b.com.eg"}); r != "EG" || how != "domain" {
		t.Errorf("an .eg address: %q %q", r, how)
	}
	if r, _ := Region("01012345678", ""); r != "" {
		t.Errorf("without any hint the country stays unknown: %q", r)
	}
	if r, _ := Region("12345", ""); r != "" {
		t.Errorf("a number that fits nowhere stays unknown: %q", r)
	}
}

func TestRegionTable(t *testing.T) {
	for loc, want := range map[string]string{"Kyiv, Ukraine": "", "Busan, South Korea": "", "Muscat, Oman": "OM", "سلطنة عمان": "OM", "Cairo": "EG", "London, UK": "GB", "Dubai, Cairo": ""} {
		for i := 0; i < 50; i++ {
			if got := GuessRegion(loc); got != want {
				t.Fatalf("GuessRegion(%q) = %q want %q", loc, got, want)
			}
		}
	}
	if r, how := Region("971501234567", ""); r != "AE" || how != "code" {
		t.Errorf("a number that starts with its country code: %s %s", r, how)
	}
	if r, how := Region("01012345678", "Dubai"); how == "location" && r == "AE" {
		t.Errorf("an Egyptian number is not Emirati because of the place: %s", r)
	}
}

func TestE164(t *testing.T) {
	for _, c := range []struct{ phone, loc, want string }{
		{"0020 10 1234 5678", "", "+201012345678"},
		{"01012345678", "Egypt", "+201012345678"},
		{"+20 10 1234 5678", "", "+201012345678"},
		{"201012345678", "", "+201012345678"},
		{"01012345678", "", ""}, // fits several countries
		{"12345", "Egypt", ""},
	} {
		if got := E164(models.Target{Phone: c.phone, Location: c.loc}); got != c.want {
			t.Errorf("E164(%q, %q) = %q, want %q", c.phone, c.loc, got, c.want)
		}
	}
}
