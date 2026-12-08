// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

const ldPage = `<html><head><title>Roe Plumbing</title>
<script type="application/ld+json">{"@context":"https://schema.org","@graph":[
 {"@type":"LocalBusiness","name":"Roe Plumbing Ltd","telephone":"+1 (555) 123-4567","email":"mailto:desk@roe-plumbing.example",
  "url":"https://roe-plumbing.example","address":{"streetAddress":"1 Main St","addressLocality":"Springfield","addressCountry":"US"},
  "sameAs":["https://twitter.com/roeplumbing","https://example.org/x"]}]}
</script></head><body><h1>Roe Plumbing</h1><p>Call +1 (555) 123-4567</p></body></html>`

const proxPage = `<html><body><nav><a href="https://twitter.com/directory">dir</a></nav>
<p>Contact: Jane Roe, tel +1 555 123 4567 or write to jane.roe@mail.example. Address: 5 Elm Road, Cairo</p>
<a href="https://github.com/janeroe">my github</a>
<footer><a href="https://facebook.com/pagebrand">fb</a></footer></body></html>`

func read(t *testing.T, body string) pageRead {
	t.Helper()
	b := asciiDigits(body)
	return pageRead{page: fetch.Page{Final: "https://directory.example/p/1", Access: fetch.OK}, raw: b, text: visibleText(b)}
}

func has(ents []models.Entity, typ, val string) (models.Entity, bool) {
	for _, e := range ents {
		if e.Type == typ && strings.EqualFold(e.Value, val) {
			return e, true
		}
	}
	return models.Entity{}, false
}

func TestExtractStructuredData(t *testing.T) {
	pi := parsePhone("+15551234567")
	pr := read(t, ldPage)
	m := pi.matcher()
	lo, hi, _, ok := m.locate(pr.text)
	if !ok {
		t.Fatal("number not found")
	}
	f := extractNear(pr, "phone", phoneTest(pi), m, lo, hi)
	if e, ok := has(f.ents, models.EntOrg, "Roe Plumbing Ltd"); !ok || e.Basis == "" {
		t.Errorf("business name with a basis expected: %+v", f.ents)
	}
	if e, ok := has(f.ents, models.EntUsername, "roeplumbing"); !ok || !e.Strong || e.Basis == "" {
		t.Errorf("sameAs profile must be strong with a basis: %+v", f.ents)
	}
	if e, ok := has(f.ents, models.EntDomain, "roe-plumbing.example"); !ok || !e.Strong || e.Basis == "" {
		t.Errorf("business site: %+v", f.ents)
	}
	if _, ok := has(f.ents, models.EntLocation, "1 Main St, Springfield, US"); !ok {
		t.Errorf("address: %+v", f.ents)
	}
	if e, ok := has(f.ents, models.EntEmail, "desk@roe-plumbing.example"); !ok || e.Basis == "" {
		t.Errorf("node e-mail: %+v", f.ents)
	}
}

func TestExtractProximityIsALead(t *testing.T) {
	pi := parsePhone("+15551234567")
	pr := read(t, proxPage)
	m := pi.matcher()
	lo, hi, _, ok := m.locate(pr.text)
	if !ok {
		t.Fatal("number not found")
	}
	f := extractNear(pr, "phone", phoneTest(pi), m, lo, hi)
	if e, ok := has(f.ents, models.EntName, "Jane Roe"); !ok || e.Strong || e.Basis != "" {
		t.Errorf("name beside the number is a lead without basis: %+v", f.ents)
	}
	if e, ok := has(f.ents, models.EntEmail, "jane.roe@mail.example"); !ok || e.Strong || e.Basis != "" {
		t.Errorf("e-mail beside the number is a lead: %+v", f.ents)
	}
	if _, ok := has(f.ents, models.EntLocation, "5 Elm Road, Cairo"); !ok {
		t.Errorf("labelled address: %+v", f.ents)
	}
	for _, e := range f.ents {
		if e.Strong || e.Basis != "" {
			t.Errorf("proximity entity must never be strong or have a basis: %+v", e)
		}
	}
	if _, ok := has(f.ents, models.EntUsername, "directory"); ok {
		t.Error("navigation links belong to the site")
	}
	if _, ok := has(f.ents, models.EntUsername, "pagebrand"); ok {
		t.Error("footer links belong to the site")
	}
}

func TestExtractEmailNeighbours(t *testing.T) {
	pr := read(t, `<p>Reach the owner on the number +20 100 123 4567 – Omar Fathy – or <a href="mailto:omar@shop.example">omar@shop.example</a> (Omar Fathy)</p>
<a href="https://instagram.com/omarfathy">ig</a>`)
	m := emailMatcher("omar@shop.example")
	lo, hi, _, ok := m.locate(pr.text)
	if !ok {
		t.Fatal("address not found")
	}
	f := extractNear(pr, "email", emailTest("omar@shop.example"), m, lo, hi)
	if _, ok := has(f.ents, models.EntName, "Omar Fathy"); !ok {
		t.Errorf("name: %+v", f.ents)
	}
	if _, ok := has(f.ents, models.EntPhone, "+201001234567"); !ok {
		t.Errorf("phone beside address: %+v", f.ents)
	}
	if _, ok := has(f.ents, models.EntUsername, "omarfathy"); !ok {
		t.Errorf("profile link beside address: %+v", f.ents)
	}
}

func TestHeadingIsNotAName(t *testing.T) {
	for _, s := range []string{"Contact Us: ", "Visit Our Office - Phone ", "Customer Service, call "} {
		if n := nameBefore(s, "x.example"); n != "" {
			t.Errorf("%q gave name %q", s, n)
		}
	}
	if n := nameBefore("Owner: Layla Hassan, mobile ", "x.example"); n != "Layla Hassan" {
		t.Errorf("got %q", n)
	}
}

func TestDirectoryPageGivesNoProximity(t *testing.T) {
	var b strings.Builder
	b.WriteString("<ul>")
	for i := 0; i < 20; i++ {
		b.WriteString("<li>Person Number")
		b.WriteString(strings.Repeat("x", 1))
		b.WriteString(" p" + string(rune('a'+i)) + "@dir.example</li>")
	}
	b.WriteString("<li>Jane Roe, jane@target.example</li></ul>")
	pr := read(t, b.String())
	m := emailMatcher("jane@target.example")
	lo, hi, _, _ := m.locate(pr.text)
	f := extractNear(pr, "email", emailTest("jane@target.example"), m, lo, hi)
	if !f.list || len(f.ents) != 0 {
		t.Errorf("list page must yield nothing from proximity: %+v", f)
	}
}

func TestArabicDigitsAreFound(t *testing.T) {
	pi := parsePhone("+201001234567")
	pr := read(t, "<p>للتواصل: ٠١٠٠١٢٣٤٥٦٧ أو +٢٠ ١٠٠ ١٢٣ ٤٥٦٧</p>")
	if _, _, _, ok := pi.matcher().locate(pr.text); !ok {
		t.Error("Arabic-Indic digits should be read as the number")
	}
}

// TestVerifyPage runs the whole read-and-verify path on mock pages through fetch.
func TestVerifyPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/ok/"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(ldPage))
		case strings.HasPrefix(r.URL.Path, "/wall/"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Sign in to continue</title></head></html>`))
		case strings.HasPrefix(r.URL.Path, "/other/"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><body>nothing here</body></html>`))
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	oldRw, oldTTL, oldHI := fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	fetch.Rewrite = func(u string) string {
		for _, p := range []string{"ok", "wall", "other", "blocked"} {
			if strings.Contains(u, "://"+p+".example/") {
				return srv.URL + "/" + p + "/"
			}
		}
		return srv.URL + "/none/"
	}
	media.AllowPrivateHostsForTests(true)
	defer func() {
		fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval = oldRw, oldTTL, oldHI
		media.AllowPrivateHostsForTests(false)
	}()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	pi := parsePhone("+15551234567")
	m, is := pi.matcher(), phoneTest(pi)
	s := &Scanner{}
	st := &mentionStats{}
	f, ok := s.verifyPage(context.Background(), c, "phone", `"+15551234567"`, "test", 0, "https://ok.example/a", "Roe", m, is, st)
	if !ok || f.Status != models.StatusFound || len(f.Evidence) != 1 || f.Evidence[0].Access != fetch.OK || f.Evidence[0].SHA256 == "" {
		t.Fatalf("verified page: ok=%v %+v", ok, f)
	}
	if _, ok := has(f.Entities, models.EntOrg, "Roe Plumbing Ltd"); !ok {
		t.Errorf("entities missing: %+v", f.Entities)
	}
	if _, ok := s.verifyPage(context.Background(), c, "phone", "q", "test", 0, "https://other.example/a", "", m, is, st); ok {
		t.Error("a page without the number must not verify")
	}
	for _, u := range []string{"https://wall.example/a", "https://blocked.example/a", "http://127.0.0.1/x"} {
		if _, ok := s.verifyPage(context.Background(), c, "phone", "q", "test", 0, u, "", m, is, st); ok {
			t.Errorf("%s must not verify", u)
		}
	}
	g, ok := st.gap("phone")
	if !ok || g.Status != models.StatusError || models.CauseOf(g.Details["error"]) == "" || !strings.Contains(g.Details["error"], "could not be read") {
		t.Fatalf("unreadable pages must become a gap: %+v", g)
	}
}
