// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"reflect"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestTargetKindsNamesTheIdentifiers(t *testing.T) {
	got := targetKinds(models.Target{Username: "x", Email: "a@b.co", IP: "1.1.1.1"})
	want := []string{"username", "e-mail", "IP"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(targetKinds(models.Target{})) != 0 {
		t.Fatal("empty target has no kinds")
	}
}
