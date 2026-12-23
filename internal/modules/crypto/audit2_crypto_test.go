// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package crypto

import "testing"

func TestAddressPatternsAndFormatting(t *testing.T) {
	for a, ok := range map[string]bool{
		"1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN2":         true,
		"3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy":         true,
		"bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq": true,
		"1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN0":         false, // 0 is not base58
		"0x52908400098527886E0F7030069857D2E4169EE7": false, // ethereum, not bitcoin
		"": false,
	} {
		if btcRe.MatchString(a) != ok {
			t.Errorf("btcRe(%q)=%v", a, !ok)
		}
	}
	if !ethRe.MatchString("0x52908400098527886E0F7030069857D2E4169EE7") || ethRe.MatchString("0x5290") || ethRe.MatchString("52908400098527886E0F7030069857D2E4169EE7") {
		t.Fatal("ethRe")
	}
	if got := btc(123456789); got != "1.23456789 BTC" {
		t.Fatal(got)
	}
	if got := wei("1500000000000000000"); got != "1.500000 ETH" {
		t.Fatal(got)
	}
	if got := wei("not a number"); got != "not a number" {
		t.Fatal(got)
	}
}
