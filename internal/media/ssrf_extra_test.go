// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package media

import (
	"context"
	"testing"
)

func TestCheckURLRejectsNonPublicRanges(t *testing.T) {
	for _, u := range []string{
		"http://100.64.0.1/", "http://198.18.0.1/", "http://[64:ff9b::7f00:1]/",
		"http://[::ffff:127.0.0.1]/", "http://[fec0::1]/", "http://127.0.0.1/", "http://10.0.0.1/",
	} {
		if err := CheckURL(context.Background(), u); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
	if err := CheckURL(context.Background(), "http://8.8.8.8/"); err != nil {
		t.Errorf("public address refused: %v", err)
	}
}
