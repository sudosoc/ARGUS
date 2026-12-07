// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"context"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Sites: realsite answers 404 for an unknown name; echosite answers 200 to every name; adultsite is like realsite but sensitive.
func stubPages(t *testing.T) {
	t.Helper()
	old := verifyPage
	t.Cleanup(func() { verifyPage = old })
	verifyPage = func(_ context.Context, _ *httpx.Client, u string) fetch.Page {
		switch {
		case strings.Contains(u, "realsite.example/bob"), strings.Contains(u, "adultsite.example/bob"):
			return fetch.Page{Access: "ok", Status: 200, Body: []byte("<h1>bob</h1>")}
		case strings.Contains(u, "realsite.example/zq"), strings.Contains(u, "adultsite.example/zq"):
			return fetch.Page{Access: "not_found", Status: 404}
		case strings.Contains(u, "echosite.example/"):
			return fetch.Page{Access: "ok", Status: 200, Body: []byte("<h1>welcome " + u + "</h1>")}
		}
		return fetch.Page{Access: "network"}
	}
}

func hit(site, host string, conf float64, tags string) models.Finding {
	d := map[string]string{"username": "bob", "via": "maigret"}
	if tags != "" {
		d["tags"] = tags
	}
	return models.Finding{Source: site, Category: "social", URL: "https://" + host + "/bob", Status: models.StatusFound, Confidence: conf, Details: d,
		Entities: []models.Entity{{Type: models.EntEmail, Value: "bob@x.example", Strong: true}}}
}

func TestWrappedHitsAreCappedUnlessArgusAgrees(t *testing.T) {
	stubPages(t)
	in := []models.Finding{hit("RealSite", "realsite.example", 0.8, ""), hit("EchoSite", "echosite.example", 0.7, ""), hit("Nowhere", "nowhere.example", 0.7, ""),
		hit("AdultSite", "adultsite.example", 0.7, "porn"), hit("AdultEcho", "adultecho.example", 0.7, "porn")}
	out := vetWrapped(context.Background(), nil, Inputs{Username: "bob"}, in)
	v := func(i int) string { return out[i].Details[VerificationKey] }
	if !strings.HasPrefix(v(0), "verified by ARGUS") || out[0].Confidence != 0.8 {
		t.Errorf("a hit the site confirms keeps its confidence: %v %v", v(0), out[0].Confidence)
	}
	for _, i := range []int{1, 2, 4} {
		if !strings.HasPrefix(v(i), "tool claim, not verified by ARGUS") || out[i].Confidence > 0.45 {
			t.Errorf("hit %d must be a capped tool claim: %v %v", i, v(i), out[i].Confidence)
		}
	}
	if !strings.Contains(v(1), "answers any name") {
		t.Errorf("echo site reason: %s", v(1))
	}
	for _, e := range out[1].Entities {
		if e.Strong {
			t.Error("nothing may be followed from an unverified claim")
		}
	}
	if out[3].Details[SensitiveKey] != "adult" || !strings.HasPrefix(v(3), "verified") {
		t.Errorf("a verified sensitive site is flagged, not hidden: %v", out[3].Details)
	}
	if out[4].Details[SensitiveKey] != "adult" || len(out[4].Entities) != 0 {
		t.Errorf("an unverified sensitive claim loses its entities: %+v", out[4])
	}
}
