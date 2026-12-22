// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestUsernameWarnings(t *testing.T) {
	for in, want := range map[string]string{"bob": "short", "@x_y_z": "short", "telegram": "common", "Ahmed2001": "common", "layla_hassan_dfir": "", "": ""} {
		got := UsernameWarnings(in)
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || !strings.Contains(got[0], "is "+want)) {
			t.Errorf("%q: %v", in, got)
		}
	}
	if got := UsernameWarnings("bob", "Bob"); len(got) != 1 {
		t.Errorf("the same name is warned about once: %v", got)
	}
}

func TestSearchNotes(t *testing.T) {
	n := SearchNotes(models.Target{FullName: "Seif Elsayed", Phone: "01012345678"})
	all := strings.Join(n, "\n")
	if !strings.Contains(all, "Seif Alsayed") || !strings.Contains(all, "country could not be told") {
		t.Fatalf("%v", n)
	}
	if got := SearchNotes(models.Target{Phone: "+201012345678"}); len(got) != 0 {
		t.Fatalf("a stated country needs no note: %v", got)
	}
}
