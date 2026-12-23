// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"context"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
)

func TestFetchWebBracketsAnIPv6Literal(t *testing.T) {
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // nothing is sent; the error text shows the address that was built
	_, err = FetchWeb(ctx, c, "2001:db8::1")
	if err != nil && strings.Contains(err.Error(), "invalid port") {
		t.Fatalf("unbracketed IPv6 literal: %v", err)
	}
}
