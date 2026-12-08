// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import (
	"reflect"
	"testing"
)

func TestNamePivotFor(t *testing.T) {
	if got := NamePivotFor([]string{"social", "people", "dorks"}); !reflect.DeepEqual(got, []string{"people", "dorks"}) {
		t.Fatalf("only chosen collectors may follow a name: %v", got)
	}
	if got := NamePivotFor([]string{"sanctions", "people"}); !reflect.DeepEqual(got, []string{"people", "sanctions"}) {
		t.Fatalf("sanctions runs when chosen: %v", got)
	}
	for _, m := range NamePivotFor(nil) {
		if m == "sanctions" || IsOptional(m) {
			t.Fatalf("%s must not follow a found name unasked", m)
		}
	}
}
