// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"math/rand"
	"testing"
)

func TestNameMemoEqualsDirect(t *testing.T) {
	pool := []string{"Seif Alsayed", "Saif Elsayed", "Seif El Sayed", "سيف السيد", "John Smith", "Jon Smith", "Smith, John", "Ana Pérez", "Ana Perez", "Maria", "M. Garcia", "Muhammad Ali", "Mohamed Ali"}
	m := nameMemo{}
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 3000; i++ {
		var a, b []string
		for j := rng.Intn(3) + 1; j > 0; j-- {
			a = append(a, pool[rng.Intn(len(pool))])
		}
		for j := rng.Intn(3) + 1; j > 0; j-- {
			b = append(b, pool[rng.Intn(len(pool))])
		}
		if got, want := m.best(a, b), bestNameMatch(a, b); got != want {
			t.Fatalf("%v vs %v: memo %v direct %v", a, b, got, want)
		}
	}
	if len(m) > len(pool)*len(pool) {
		t.Fatalf("memo has %d entries", len(m))
	}
}
