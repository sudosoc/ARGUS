// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestEnricherStopsAfterAWall(t *testing.T) {
	n := 0
	fakeLinkedIn(t, func(u string) (int, string, string) {
		n++
		return 200, "<html>Sign in to LinkedIn</html>", "https://www.linkedin.com/authwall?x=1"
	}, nil)
	var fs []models.Finding
	for _, s := range []string{"a-aaa", "b-bbb", "c-ccc"} {
		fs = append(fs, models.Finding{Module: "profiles", Source: "GitHub", URL: "https://github.com/x" + s, Status: models.StatusFound,
			Details: map[string]string{"blog": "https://www.linkedin.com/in/" + s}})
	}
	jobs := linkedInJobs(caseWith(fs...))
	if len(jobs) != 3 {
		t.Fatalf("jobs %d", len(jobs))
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	e := LinkedInEnricher(false)
	for _, j := range jobs {
		e.Read(context.Background(), c, j)
	}
	if n != 1 {
		t.Errorf("%d requests after the first wall", n)
	}
}

func TestRateLimitIsNotRetriedThroughTheBrowser(t *testing.T) {
	dumps := 0
	fakeLinkedIn(t, func(u string) (int, string, string) { return 429, "", u }, func(u string) (string, error) { dumps++; return "<html></html>", nil })
	c, _ := httpx.New(httpx.Options{Retries: 0})
	r := readLinkedInPage(context.Background(), c, "https://www.linkedin.com/in/x/", true, "/fake/chrome")
	if r.outcome != liRefused || dumps != 0 {
		t.Errorf("outcome %s dumps %d", r.outcome, dumps)
	}
}
