// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package people

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/browser"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

const liPage200 = `<html><head><title>Seif Ali - SOC analyst at Acme | LinkedIn</title>
<script type="application/ld+json">{"@context":"http://schema.org","@graph":[{"@type":"Person","name":"Seif Ali",
"url":"https://www.linkedin.com/in/seif-ali","address":{"@type":"PostalAddress","addressLocality":"Cairo"},
"worksFor":[{"@type":"Organization","name":"Acme"}],"alumniOf":[{"@type":"EducationalOrganization","name":"Some University"}]}]}</script></head></html>`

// fakeLinkedIn replaces the network and the browser for one test.
func fakeLinkedIn(t *testing.T, get func(u string) (int, string, string), dump func(u string) (string, error)) {
	t.Helper()
	og, of, od, op := liGet, liFind, liDump, liPause
	liPause = 0
	liGet = func(_ context.Context, _ *httpx.Client, u string) (int, string, string, error) {
		s, b, f := get(u)
		return s, b, f, nil
	}
	liFind = func() (string, error) { return "/fake/chrome", nil }
	liDump = func(_ context.Context, _ string, u string) (string, error) {
		if dump == nil {
			return "", errors.New("no browser in this test")
		}
		return dump(u)
	}
	t.Cleanup(func() { liGet, liFind, liDump, liPause = og, of, od, op })
}

func caseWith(f ...models.Finding) *models.Report {
	return &models.Report{Target: models.Target{Username: "sudosoc"}, Findings: f}
}

func TestLinkedInJobsFromOwnerStatedLinks(t *testing.T) {
	site := models.Finding{Module: "domain", Source: "website", URL: "https://sudosoc.com/", Status: models.StatusFound,
		Record: &models.Record{Platform: "Website", Websites: []string{"https://www.linkedin.com/in/Seif-Ali/"}}}
	bio := models.Finding{Module: "profilecard", Source: "GitHub profile card", URL: "https://github.com/sudosoc", Status: models.StatusFound,
		Record: &models.Record{Bio: "SOC analyst. linkedin.com/in/other-slug and https://www.linkedin.com/in/seif-ali"}}
	mention := models.Finding{Module: "mentions", Source: "a forum", Status: models.StatusFound, Details: map[string]string{"text": "https://www.linkedin.com/in/stranger"}}
	jobs := linkedInJobs(caseWith(site, bio, mention))
	var got []string
	for _, j := range jobs {
		got = append(got, j.Data.(liJob).url)
	}
	want := "https://www.linkedin.com/in/other-slug/ https://www.linkedin.com/in/seif-ali/"
	if strings.Join(got, " ") != want {
		t.Fatalf("jobs = %v, want %s (profile links first, a mention never)", got, want)
	}

	// Already given in the target: the people module read it.
	rep := caseWith(site)
	rep.Target.Links = []string{"https://linkedin.com/in/seif-ali"}
	if j := linkedInJobs(rep); len(j) != 0 {
		t.Errorf("a target link is read again: %v", j)
	}
	// LinkedIn already walled this run: nothing more is asked.
	walled := wallFinding("https://www.linkedin.com/in/x/")
	if j := linkedInJobs(caseWith(site, walled)); len(j) != 0 {
		t.Errorf("reads after a sign-in wall: %v", j)
	}
}

func TestLinkedInReadDiscoveredProfile(t *testing.T) {
	fakeLinkedIn(t, func(u string) (int, string, string) { return 200, liPage200, u }, nil)
	job := linkedInJobs(caseWith(models.Finding{Module: "profiles", Source: "GitHub", URL: "https://github.com/sudosoc", Status: models.StatusFound,
		Details: map[string]string{"blog": "https://www.linkedin.com/in/seif-ali"}}))
	if len(job) != 1 {
		t.Fatalf("jobs: %v", job)
	}
	out := linkedInRead(context.Background(), nil, job[0], false)
	if len(out) != 1 || out[0].Record == nil {
		t.Fatalf("read: %+v", out)
	}
	r := out[0].Record
	if r.Name != "Seif Ali" || r.Headline != "SOC analyst at Acme" || r.Location != "Cairo" || len(r.Employers) == 0 || len(r.Education) == 0 {
		t.Errorf("record: %+v", r)
	}
	if out[0].Details["found on"] != "https://github.com/sudosoc" {
		t.Errorf("found on: %v", out[0].Details)
	}
	for _, e := range out[0].Entities {
		if e.Strong {
			t.Errorf("a discovered profile made a strong entity: %+v", e)
		}
	}
}

func TestLinkedInSignInWall(t *testing.T) {
	job := linkedInJobs(caseWith(models.Finding{Module: "profiles", Source: "GitHub", URL: "https://github.com/sudosoc", Status: models.StatusFound,
		Details: map[string]string{"blog": "https://www.linkedin.com/in/seif-ali"}}))[0]

	// The plain client is redirected to the wall.
	fakeLinkedIn(t, func(string) (int, string, string) {
		return 200, "<html>Sign in to view</html>", "https://www.linkedin.com/authwall?trk=x"
	}, nil)
	out := linkedInRead(context.Background(), nil, job, false)
	if len(out) != 1 || out[0].Status != models.StatusError || out[0].Details["access"] != "sign_in" || !strings.Contains(out[0].Details["error"], "sign-in wall") {
		t.Fatalf("wall via HTTP: %+v", out)
	}
	if !strings.Contains(out[0].Details["error"], "never signs in") {
		t.Errorf("the finding must say ARGUS does not sign in: %q", out[0].Details["error"])
	}

	// Refused, then the browser option meets the wall.
	fakeLinkedIn(t, func(string) (int, string, string) { return 999, "", "" }, func(string) (string, error) { return "", browser.ErrBlocked })
	out = linkedInRead(context.Background(), nil, job, true)
	if len(out) != 1 || out[0].Details["access"] != "sign_in" {
		t.Fatalf("wall via browser: %+v", out)
	}

	// Refused without the browser option: a block, not a wall.
	fakeLinkedIn(t, func(string) (int, string, string) { return 999, "", "" }, nil)
	out = linkedInRead(context.Background(), nil, job, false)
	if len(out) != 1 || out[0].Details["access"] != "" || !strings.Contains(out[0].Details["error"], "blocks automated access") {
		t.Fatalf("refused: %+v", out)
	}

	// Refused, and the browser reads the public page.
	fakeLinkedIn(t, func(string) (int, string, string) { return 999, "", "" }, func(string) (string, error) { return liPage200, nil })
	out = linkedInRead(context.Background(), nil, job, true)
	if len(out) != 1 || out[0].Record == nil || out[0].Record.Name != "Seif Ali" {
		t.Fatalf("browser read: %+v", out)
	}
}

func TestLinkedInModuleStopsAtWall(t *testing.T) {
	calls := 0
	fakeLinkedIn(t, func(u string) (int, string, string) {
		calls++
		return 200, "<html>join linkedin</html>", "https://www.linkedin.com/authwall"
	}, nil)
	var got []models.Finding
	linkedIn(context.Background(), nil, models.Target{FullName: "Seif Ali", Links: []string{"https://www.linkedin.com/in/seif-ali"}}, func(f models.Finding) { got = append(got, f) }, false)
	if calls != 1 || len(got) != 1 || got[0].Details["access"] != "sign_in" {
		t.Fatalf("calls=%d findings=%+v", calls, got)
	}
}
