// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package intel

import "testing"

func TestFreeMailCountryDomains(t *testing.T) {
	for d, want := range map[string]bool{"yahoo.co.uk": true, "hotmail.fr": true, "outlook.sa": true, "yahoo.com.br": true, "Yahoo.CO.UK": true,
		"yahoo.example.com": false, "liveco.uk": false, "acme.co.uk": false} {
		if IsFreeMail(d) != want {
			t.Errorf("%s: want %v", d, want)
		}
	}
}

func TestCleanInput(t *testing.T) {
	for in, want := range map[string]string{"\u200fjohn\u200b_doe ": "john_doe", "\u202a+٢٠ ١٠٠\u202c": "+20 100", "a\u00a0b": "a b", "\ufeffx": "x"} {
		if got := CleanInput(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}
