// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package demo

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDemoIsFictionalAndSerialises(t *testing.T) {
	b, err := json.Marshal(Report())
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "fictional") || !strings.Contains(s, ".example/") {
		t.Fatal("demo must be marked fictional and use reserved example domains")
	}
	for _, bad := range []string{"@gmail", "facebook.com", "twitter.com"} {
		if strings.Contains(s, bad) {
			t.Fatalf("demo mentions %s", bad)
		}
	}
}
