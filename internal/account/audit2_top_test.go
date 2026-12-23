// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package account

import (
	"fmt"
	"testing"
)

func TestTopSkipsProtectedFromTheTop(t *testing.T) {
	m := map[string]int{"islam": 900, "politics": 800, "cancer": 700}
	for i := 0; i < 1000; i++ {
		m[fmt.Sprintf("tag%04d", i)] = i + 1
	}
	got := top(m, 8, true)
	if len(got) != 8 || got[0].Label != "tag0999" || got[7].Label != "tag0992" {
		t.Fatalf("%+v", got)
	}
	if n := len(top(m, 3, false)); n != 3 {
		t.Fatal(n)
	}
}
