// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package insights

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func factor(a *models.Authenticity, name string) *models.Factor {
	for i := range a.Factors {
		if a.Factors[i].Name == name {
			return &a.Factors[i]
		}
	}
	return nil
}

// Build promises never to change the report: the final scrub used to write through shared slices.
func TestBuildDoesNotRewriteEvidence(t *testing.T) {
	rep := postsFixture()
	rep.PostSources = []models.PostSource{{Platform: "Mastodon", Handle: "islam_dev@m.example", URL: "https://m.example/@islam_dev", Count: 3}}
	rep.Identities[0].Usernames = []models.Fact{{Value: "Forum:lhassan", Sources: []string{"ChristianForums"}}}
	before := marshal(t, rep)
	Build(rep)
	if after := marshal(t, rep); after != before {
		t.Fatalf("the report changed:\nbefore %s\nafter  %s", before, after)
	}
}

// A person's own name is never filtered (docs/INSIGHTS.md).
func TestOwnNameDoesNotWipeBrief(t *testing.T) {
	for _, name := range []string{"Islam Ahmed", "Christian Weber", "عبد الله حسن", "Ramadan Ali"} {
		rep := fixture()
		rep.Identities[0].Label = name
		rep.Identities[0].Names = []models.Fact{{Value: name, Sources: []string{"GitHub", "Keybase"}, Confirmed: true}}
		in := Build(rep)
		if strings.Contains(in.Brief.Headline, sensitive.Withheld) || !strings.Contains(in.Brief.Headline, name) {
			t.Errorf("%s: headline %q", name, in.Brief.Headline)
		}
		if strings.Contains(in.Brief.Paragraphs[0], sensitive.Withheld) {
			t.Errorf("%s: paragraph %q", name, in.Brief.Paragraphs[0])
		}
		for _, l := range in.Limits {
			if strings.Contains(l, "derived item(s) were left out") {
				t.Errorf("%s: false hint %q", name, l)
			}
		}
	}
	rep := fixture()
	rep.Identities[0].Names[0].Value = "Islam Ahmed"
	rep.Identities[0].Headlines = []models.Fact{{Value: "Labour party activist", Sources: []string{"GitHub"}}}
	if h := Build(rep).Brief.Headline; strings.Contains(h, "Labour") {
		t.Fatalf("text around the name is still judged: %q", h)
	}
}

func TestWhoisDateIsNotAnAccount(t *testing.T) {
	rep := fixture()
	rep.Timeline = []models.TimelineEvent{{Date: "1995-03-01", Event: "account created", Source: "RDAP", URL: "https://rdap.example/bigcorp.example"}}
	rep.Findings = append(rep.Findings, models.Finding{Module: "domain", Source: "RDAP", URL: "https://rdap.example/bigcorp.example", Status: models.StatusFound, Details: map[string]string{"created": "1995-03-01"}})
	in := Build(rep)
	if in.Persona != nil && in.Persona.FirstTrace != "" {
		t.Fatalf("first trace %q from %q", in.Persona.FirstTrace, in.Persona.FirstSource)
	}
	if f := factor(in.Authenticity, "Age of accounts"); f == nil || f.Effect != 0 {
		t.Fatalf("age factor %+v", f)
	}
}

func TestOtherPersonsRecordIsNotCredited(t *testing.T) {
	rep := fixture()
	base := factor(Build(rep).Authenticity, "Third-party records")
	other := &models.Record{Platform: "DBLP", URL: "https://dblp.example/other", Name: "Layla Hassan"}
	rep.Findings = append(rep.Findings, models.Finding{Module: "people", Source: "DBLP", Status: models.StatusFound, URL: other.URL, Record: other})
	got := factor(Build(rep).Authenticity, "Third-party records")
	if (base == nil) != (got == nil) || (base != nil && base.Detail != got.Detail) {
		t.Fatalf("another person's record counted: %+v vs %+v", base, got)
	}
}

func TestTwoReadingsOfOneAccountAreNotAnImpersonator(t *testing.T) {
	rep := fixture()
	a := &models.Record{Platform: "GitHub", URL: "https://github.example/ada", Name: "Ada Moss", Photo: "pp", Usernames: []string{"GitHub:ada"}}
	b := &models.Record{Platform: "GitHub", URL: "https://github.example/ada", Name: "ada", Photo: "pp", Usernames: []string{"GitHub:ada"}}
	rep.Findings = []models.Finding{{Module: "profiles", Source: "GitHub", Status: models.StatusFound, URL: a.URL, Record: a}, {Module: "profilecard", Source: "GitHub card", Status: models.StatusFound, URL: b.URL, Record: b}}
	rep.Identities[0].Records = []models.RecordRef{{Platform: "GitHub", URL: a.URL}}
	for _, af := range Build(rep).Authenticity.Accounts {
		for _, fl := range af.Flags {
			if strings.HasPrefix(fl, "picture also used") {
				t.Fatalf("flagged: %v", af)
			}
		}
	}
	// "Seif" and "Seif Alsayed" on two sites are one name
	c := &models.Record{Platform: "Mastodon", URL: "https://m.example/seif", Name: "Seif", Photo: "pp"}
	d := &models.Record{Platform: "Keybase", URL: "https://k.example/seif", Name: "Seif Alsayed", Photo: "pp"}
	rep.Findings = []models.Finding{{Module: "profiles", Source: "M", Status: models.StatusFound, URL: c.URL, Record: c}, {Module: "profiles", Source: "K", Status: models.StatusFound, URL: d.URL, Record: d}}
	rep.Identities[0].Records = []models.RecordRef{{Platform: "Mastodon", URL: c.URL}, {Platform: "Keybase", URL: d.URL}}
	for _, af := range Build(rep).Authenticity.Accounts {
		if len(af.Flags) > 0 && strings.Contains(strings.Join(af.Flags, ";"), "picture also used") {
			t.Fatalf("flagged: %v", af)
		}
	}
}

func TestStrangersOnTikTokAreNotLinked(t *testing.T) {
	mk := func(name, handle, site string) models.Finding {
		r := &models.Record{Platform: "Site" + handle, URL: "https://" + handle + ".example/" + handle, Name: name, Websites: []string{site}, Usernames: []string{"Site" + handle + ":" + handle}}
		return models.Finding{Module: "profilecard", Source: r.Platform, Status: models.StatusFound, URL: r.URL, Record: r}
	}
	rep := &models.Report{Findings: []models.Finding{mk("Ann Lee", "ann", "https://tiktok.com/@ann"), mk("Bob Roy", "bob", "https://tiktok.com/@bob")}}
	for _, l := range Build(rep).HiddenLinks {
		if strings.Contains(strings.Join(l.Evidence, " "), "tiktok") {
			t.Fatalf("linked strangers: %+v", l)
		}
	}
	rep = &models.Report{Findings: []models.Finding{mk("Ann Lee", "ann", "https://linktr.ee/alice"), mk("Bob Roy", "bob", "https://linktr.ee/alice")}}
	found := false
	for _, l := range Build(rep).HiddenLinks {
		found = found || strings.Contains(strings.Join(l.Evidence, " "), "linktr.ee/alice")
	}
	if !found {
		t.Fatalf("same page not linked: %+v", Build(rep).HiddenLinks)
	}
}

func TestFutureExpiryIsNotActivity(t *testing.T) {
	rep := fixture()
	rep.Timeline = []models.TimelineEvent{
		{Date: "2015-03-01", Event: "account created", Source: "GitHub profile"},
		{Date: time.Now().AddDate(0, 9, 0).Format("2006-01-02"), Event: "expires", Source: "RDAP"},
	}
	in := Build(rep)
	for _, a := range in.Life.Anomalies {
		if a.Kind == "recent" {
			t.Fatalf("expiry read as activity: %+v", a)
		}
	}
	if in.Persona != nil && in.Persona.LatestTrace != "2015-03-01" {
		t.Fatalf("latest trace %q", in.Persona.LatestTrace)
	}
}

func TestImageSearchPictureDoesNotPlaceThePerson(t *testing.T) {
	rep := &models.Report{Photos: []models.Photo{{URL: "u", Sources: []string{"images: bing"}, GPS: "48.85,2.35", Taken: "2022:05:01 10:00:00"}}}
	if m := Build(rep).Movement; m != nil && len(m.Places) > 0 {
		t.Fatalf("placed by a web image: %+v", m)
	}
	rep = &models.Report{
		Photos: []models.Photo{{URL: "u", Sources: []string{"GitHub"}, GPS: "48.85,2.35", Taken: "2022:05:01 10:00:00"}},
		Geo:    &models.GeoSummary{Points: []models.GeoPoint{{Label: "Paris", Kind: "exif", Lat: 48.85, Lon: 2.35}}},
	}
	m := Build(rep).Movement
	if m == nil || len(m.Places) != 1 || m.Places[0].N != 1 {
		t.Fatalf("one picture counted twice: %+v", m)
	}
}

func TestBriefSentences(t *testing.T) {
	in := Build(fixture())
	joined := strings.Join(in.Brief.Paragraphs, "\n")
	if !strings.Contains(joined, "Activity pattern (time zone") {
		t.Fatalf("the rhythm needs its own sentence: %q", joined)
	}
	for _, p := range in.Brief.Paragraphs {
		if strings.HasPrefix(p, "The person ") && strings.Contains(p, " is mostly") {
			t.Fatalf("pattern glued to the person sentence: %q", p)
		}
		if strings.Contains(p, "first seen online") && !strings.Contains(p, "was first seen online") {
			t.Fatalf("grammar: %q", p)
		}
	}
	a := &models.Authenticity{Factors: []models.Factor{{Name: "A", Effect: 10}, {Name: "B", Effect: 9}, {Name: "C", Effect: 8}, {Name: "D", Effect: 7}, {Name: "E", Effect: 6}}}
	if s := topFactors(a); strings.Contains(s, "d (") || strings.Contains(s, "e (") || !strings.Contains(s, "c (") {
		t.Fatalf("top factors %q", s)
	}
}

func TestHandleTieIsDeterministic(t *testing.T) {
	rep := fixture()
	rep.Findings = nil
	for _, h := range []string{"adamoss", "ada"} {
		for _, s := range []string{"A", "B", "C"} {
			rep.Findings = append(rep.Findings, models.Finding{Module: "social", Source: s + " " + h, Status: models.StatusFound, Details: map[string]string{"username": h}})
		}
	}
	for i := 0; i < 40; i++ {
		p := Build(rep).Persona
		if p == nil || !strings.Contains(strings.Join(p.Habits, " "), "“ada”") {
			t.Fatalf("run %d: %v", i, p)
		}
	}
}

func TestGluedTagsAndProtectedPlatformsLeftOut(t *testing.T) {
	rep := fixture()
	rep.Posts = []models.Post{{Platform: "Mastodon", Handle: "lhassan", Kind: "post", Text: "hello there", Time: "2026-01-02T10:00:00Z", Tags: []string{"proudmuslim", "mentalhealth", "gaypride", "مسلمون", "dfir", "osint"}, Links: []string{"https://grindr.com/x"}}}
	in := Build(rep)
	var topics []string
	for _, l := range in.Content.Topics {
		topics = append(topics, l.Label)
	}
	if strings.Join(topics, ",") != "dfir,osint" && strings.Join(topics, ",") != "osint,dfir" {
		t.Fatalf("topics %v", topics)
	}
	if len(in.Content.Domains) != 0 {
		t.Fatalf("domains %v", in.Content.Domains)
	}
	rep = fixture()
	rep.Findings = append(rep.Findings, models.Finding{Module: "social", Source: "Grindr profile", Status: models.StatusFound, URL: "https://grindr.example/lhassan", Details: map[string]string{"username": "lhassan"}},
		models.Finding{Module: "social", Source: "Truth Social profile", Status: models.StatusFound, URL: "https://truth.example/lhassan", Details: map[string]string{"username": "lhassan"}})
	for _, p := range Build(rep).Persona.Platforms {
		if strings.Contains(p, "Grindr") || strings.Contains(p, "Truth") || p == sensitive.Withheld {
			t.Fatalf("platform %q listed", p)
		}
	}
}
