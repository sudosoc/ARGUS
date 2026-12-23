// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import "testing"

func TestGradeInfraLinks(t *testing.T) {
	in := []InfraLink{
		{A: "a.test", B: "b.test", Kind: "adsense-publisher", Key: "pub-1", Weight: 0.85, TwoWay: true},
		{A: "b.test", B: "a.test", Kind: "adsense-publisher", Key: "PUB-1", Weight: 0.85, Sources: []string{"ads.txt"}}, // same link, other direction
		{A: "a.test", B: "b.test", Kind: "google-analytics", Key: "UA-1", Weight: 0.5},
		{A: "a.test", B: "c.test", Kind: "google-analytics", Key: "UA-1", Weight: 0.5},
		{A: "a.test", B: "c.test", Kind: "google-analytics-4", Key: "G-1", Weight: 0.4}, // same family as UA: not independent
		{A: "a.test", B: "d.test", Kind: "same-tenant", Key: "t", Weight: 0.9},
		{A: "a.test", B: "a.test", Kind: "hotjar", Key: "9", Weight: 0.5}, // self
	}
	out := GradeInfraLinks(in)
	var ab, ac, ad int
	for _, l := range out {
		switch l.B {
		case "b.test":
			ab++
			if l.Grade != GradeLikely || l.Weight < 0.85 || l.Weight > 0.95 || len(l.Kinds) != 2 {
				t.Errorf("two independent kinds must be likely: %+v", l)
			}
		case "c.test":
			ac++
			if l.Grade != GradePossible || len(l.Kinds) != 0 {
				t.Errorf("UA and GA4 are one family, so still possible: %+v", l)
			}
		case "d.test":
			ad++
			if l.Grade != GradeLikely {
				t.Errorf("a tenant's own domain list is declared: %+v", l)
			}
		}
	}
	if ab != 2 || ac != 2 || ad != 1 || len(out) != 5 {
		t.Fatalf("counts ab=%d ac=%d ad=%d total=%d", ab, ac, ad, len(out))
	}
}

func TestOneWayPairsNeverExceedEightyPercent(t *testing.T) {
	out := GradeInfraLinks([]InfraLink{
		{A: "a", B: "b", Kind: "adsense-publisher", Key: "1", Weight: 0.85},
		{A: "a", B: "b", Kind: "facebook-pixel", Key: "2", Weight: 0.6},
	})
	if out[0].Weight > 0.8 {
		t.Errorf("no two-way link: %v", out[0].Weight)
	}
}

func TestCollectInfraLinksUsesEvidenceIDs(t *testing.T) {
	f := Finding{Source: "x", EvidenceIDs: []string{"e3"}}
	EncodeInfraLinks(&f, []InfraLink{{A: "a.test", B: "b.test", Kind: "hotjar", Key: "1", Weight: 0.5}})
	r := &Report{Findings: []Finding{f, {Source: "y", Details: map[string]string{DetailInfraLinks: "not json"}}}}
	r.CollectInfraLinks()
	if len(r.InfraLinks) != 1 || r.InfraLinks[0].EvidenceIDs[0] != "e3" || r.InfraLinks[0].Sources[0] != "x" {
		t.Fatalf("%+v", r.InfraLinks)
	}
}

func TestSharedPlatformAndIgnoredValues(t *testing.T) {
	for h, want := range map[string]bool{"foo.cloudfront.net": true, "sni123.cloudflaressl.com": true, "example.org": false, "x.github.io": true} {
		if IsSharedPlatform(h) != want {
			t.Errorf("%s", h)
		}
	}
	if !SharedValueIgnored("adsense-publisher", "pub-0000000000000000") || SharedValueIgnored("adsense-publisher", "pub-1234567890123456") {
		t.Error("placeholder publisher")
	}
}

func TestDeriveSharedAssets(t *testing.T) {
	in := []InfraLink{
		{A: "a.test", B: "cert:android:9A", Kind: "android-signing", Key: "9A", Weight: 0.9, Sources: []string{"assetlinks.json"}},
		{A: "b.test", B: "cert:android:9A", Kind: "android-signing", Key: "9A", Weight: 0.9},
		{A: "c.test", B: "cert:android:11", Kind: "android-signing", Key: "11", Weight: 0.9},
	}
	d := DeriveSharedAssets(in)
	if len(d) != 1 || d[0].A != "a.test" || d[0].B != "b.test" || !d[0].TwoWay || d[0].Weight != 0.9 {
		t.Fatalf("%+v", d)
	}
	var many []InfraLink
	for i := 0; i < SpreadLimit+2; i++ {
		many = append(many, InfraLink{A: string(rune('a'+i)) + ".test", B: "cert:android:DBG", Kind: "android-signing", Key: "DBG", Weight: 0.9})
	}
	for _, l := range DeriveSharedAssets(many) {
		if l.Weight != SpreadWeight {
			t.Fatalf("shared debug key must weigh little: %+v", l)
		}
	}
	r := &Report{Findings: []Finding{{Source: "x"}}}
	EncodeInfraLinks(&r.Findings[0], in[:2])
	r.CollectInfraLinks()
	found := false
	for _, l := range r.InfraLinks {
		if l.A == "a.test" && l.B == "b.test" {
			found = true
		}
	}
	if !found {
		t.Errorf("derived relation missing from the report: %+v", r.InfraLinks)
	}
}
