// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package cvparse

import (
	"slices"
	"testing"

	"github.com/sudosoc/argus/internal/extract"
)

const cvText = "+1 555 123 4567\n2015 Portfolio\nExperience\nAcme Ltd\nJan 2019 – Present\nBeta Ltd\nMar 2015 - Dec 2018\n"

func TestPhoneDoesNotRunIntoNextLine(t *testing.T) {
	got := extract.Phones(cvText)
	if !slices.Equal(got, []string{"+15551234567"}) {
		t.Fatalf("%v", got)
	}
	if got := extract.Phones("<p>+1 555 123 4567</p><p>2015 Portfolio</p>"); !slices.Equal(got, []string{"+15551234567"}) {
		t.Fatalf("html: %v", got)
	}
}

func TestMonthDateRangeIsNotAnEmployer(t *testing.T) {
	cv := Parse(cvText)
	if !slices.Equal(cv.Employers, []string{"Acme Ltd", "Beta Ltd"}) {
		t.Fatalf("%v", cv.Employers)
	}
}
