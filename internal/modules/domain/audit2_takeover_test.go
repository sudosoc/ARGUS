// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "testing"

func TestTakeoverServiceRegionalS3(t *testing.T) {
	cases := map[string]string{
		"bkt.s3.amazonaws.com":                      "AWS S3",
		"bkt.s3.us-west-2.amazonaws.com":            "AWS S3",
		"bkt.s3-website-us-east-1.amazonaws.com":    "AWS S3 website",
		"bkt.s3-website.eu-central-1.amazonaws.com": "AWS S3 website",
		"x.github.io":      "GitHub Pages",
		"www.example.org":  "",
		"s3.amazonaws.com": "",
	}
	for cn, want := range cases {
		if got := takeoverService(cn); got != want {
			t.Errorf("%s: got %q want %q", cn, got, want)
		}
	}
}
