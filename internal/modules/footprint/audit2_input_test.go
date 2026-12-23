// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

func page(body string) pageRead {
	b := plainMarks(asciiDigits(body))
	return pageRead{page: fetch.Page{Final: "https://directory.example/p/1", Access: fetch.OK}, raw: b, text: visibleText(b)}
}

func TestPhoneWrittenInOddWays(t *testing.T) {
	pi := parsePhone("+201001234567")
	m := pi.matcher()
	for _, c := range []struct {
		html string
		ok   bool
		conf float64
	}{
		{"<p>+20&nbsp;100&nbsp;123&nbsp;4567</p>", true, 0.85},
		{"<p>0100\u20131234567</p>", true, 0.6},
		{"<p>+20\u200e100\u200e1234567</p>", true, 0.85},
		{"<p>&#1632;&#1633;&#1632;&#1632;&#1633;&#1634;&#1635;&#1636;&#1637;&#1638;&#1639;</p>", true, 0.6},
		{"<p>00201001234567</p>", true, 0.85},
		{"<p>0020 100 123 4567</p>", true, 0.85},
		{"<p>\u200e+20\u200e 100 123 4567</p>", true, 0.85},
		{"<p>+20 (0)100 123 4567</p>", true, 0.85},
		{"<!-- <p>tel 01001234567</p> -->", false, 0},
		{"<p>+44 100 123 4567</p>", false, 0},
	} {
		lo, hi, conf, ok := m.locate(page(c.html).text)
		_ = lo
		_ = hi
		if ok != c.ok || (ok && conf != c.conf) {
			t.Errorf("%q: ok=%v conf=%v, want %v %v", c.html, ok, conf, c.ok, c.conf)
		}
	}
}

func TestForeignCountryCodeIsNotTheNumber(t *testing.T) {
	pi := parsePhoneFor(models.Target{Phone: "+966501234567"})
	m := pi.matcher()
	if _, _, _, ok := m.locate("Contact: Omar Fathy, mobile: +971 50 123 4567"); ok {
		t.Error("a UAE number was accepted for a Saudi one")
	}
	for _, s := range []string{"+966 (0)50 123 4567", "050 123 4567", "+966 50 123 4567"} {
		if _, _, _, ok := m.locate("tel " + s + " now"); !ok {
			t.Errorf("%q should match", s)
		}
	}
	uk := parsePhoneFor(models.Target{Phone: "+442072228750"})
	if _, _, _, ok := uk.matcher().locate("Call +1 207-222-8750 now"); ok {
		t.Error("a US number was accepted for a UK one")
	}
}

func TestStructuredNationalNumberOfAnotherCountry(t *testing.T) {
	pi := parsePhoneFor(models.Target{Phone: "+442072228750"})
	pr := page(`<script type="application/ld+json">{"@type":"Restaurant","name":"Lobster Co","telephone":"(207) 222-8750",
 "url":"https://lobster.example.com","sameAs":["https://twitter.com/examplelobster"]}</script><p>Lobster</p>`)
	is := phoneTest(pi)
	m := pi.matcher()
	lo, hi, _, ok := m.locate(pr.text)
	if ok {
		t.Fatal("must not locate")
	}
	_ = lo
	_ = hi
	for _, n := range ldNodes(pr.raw) {
		if n.has(is) {
			t.Error("a national-format US number identified the UK number")
		}
	}
}

func TestShortPhoneIsNotSearched(t *testing.T) {
	for _, p := range []string{"12345", "+"} {
		s := &Scanner{}
		var out []models.Finding
		// Scan returns before any search when there are no variants; no pool or searcher is needed
		err := s.Scan(t.Context(), models.Target{Phone: p}, scanner.Deps{}, func(f models.Finding) { out = append(out, f) })
		if err != nil {
			t.Fatal(err)
		}
		if len(out) == 0 || out[0].Status != models.StatusError || !strings.Contains(out[0].Details["error"], "fewer than 7 digits") {
			t.Errorf("%q: %+v", p, out)
		}
	}
}

func TestMailtoAndTelLinksCount(t *testing.T) {
	s := &Scanner{}
	_ = s
	pr := page(`<p><a href="mailto:jane@target.example">Email me</a> <a href="tel:+201001234567">Call</a></p>`)
	em := emailMatcher("jane@target.example")
	if _, _, _, ok := em.locate(pr.text); ok {
		t.Fatal("text alone should not contain it (test setup)")
	}
	text := visibleText(contactHref.ReplaceAllString(pr.raw, " $1 $0"))
	if _, _, _, ok := em.locate(text); !ok {
		t.Error("mailto value not found")
	}
	if _, _, _, ok := parsePhone("+201001234567").matcher().locate(text); !ok {
		t.Error("tel value not found")
	}
}

func TestMoreInfoAtIsNotAnAddress(t *testing.T) {
	m := emailMatcher("info@acme.test")
	for text, want := range map[string]bool{
		"For more info at acme.test, see the site.": false,
		"samatexample.com":                          false,
		"info [at] acme [dot] test":                 true,
		"info at acme dot test":                     true,
		"info@acme.test":                            true,
	} {
		if _, _, ok := m.find(text); ok != want {
			t.Errorf("%q: %v want %v", text, ok, want)
		}
	}
}

func TestGravatarOddTypesKeepTheRest(t *testing.T) {
	for _, body := range []string{
		`{"entry":[{"displayName":"Jane Roe","name":[],"accounts":[{"domain":"github.com","username":"janeroe","verified":true}]}]}`,
		`{"entry":[{"displayName":"Jane Roe","accounts":[{"domain":"github.com","username":"janeroe","verified":"true"}]}]}`,
	} {
		if !json.Valid([]byte(body)) {
			t.Fatal("bad fixture")
		}
		f, ok := parseGravatar("abc", []byte(body))
		if !ok || f.Details["display name"] != "Jane Roe" {
			t.Fatalf("%s: %+v", body, f)
		}
		e, found := has(f.Entities, models.EntUsername, "janeroe")
		if !found || !e.Strong {
			t.Errorf("verified account lost: %+v", f.Entities)
		}
	}
}

func TestArabicNames(t *testing.T) {
	for before, want := range map[string]string{
		"للتواصل مع خدمة العملاء: ": "",
		"الاسم: أحمد محمود هاتف: ":  "أحمد محمود",
		"أحمد محمود - موبايل: ":     "أحمد محمود",
		"التحرير، القاهرة هاتف: ":   "",
	} {
		if got := nameBefore(before, "x.example"); got != want {
			t.Errorf("%q -> %q, want %q", before, got, want)
		}
	}
}

func TestAddressAndCompanyAreNotNames(t *testing.T) {
	for _, before := range []string{"5 Elm Road, New Cairo, Tel: ", "London, United Kingdom | Tel: ", "Nile Trading Company - Tel: "} {
		if got := nameBefore(before, "x.example"); got != "" {
			t.Errorf("%q -> %q", before, got)
		}
	}
}

func TestWindowDoesNotInventContacts(t *testing.T) {
	pad := strings.Repeat("x ", 80)
	body := "<p>" + pad + "jane.roe@mailhost.com " + "</p><p>Tel +1 555 123 4567</p>"
	pr := page(body)
	pi := parsePhone("+15551234567")
	m := pi.matcher()
	lo, hi, _, ok := m.locate(pr.text)
	if !ok {
		t.Fatal("not located")
	}
	x := extractNear(pr, "phone", phoneTest(pi), m, lo, hi)
	for _, e := range x.ents {
		if e.Type == models.EntEmail && e.Value != "jane.roe@mailhost.com" {
			t.Errorf("invented %q", e.Value)
		}
	}
}

func TestSearchHandleDropsWhatsAppAndChannels(t *testing.T) {
	pr := page(`<script type="application/ld+json">{"@type":"Person","name":"Jane Roe","telephone":"+201001234567",
"sameAs":["https://wa.me/201001234567","https://www.linkedin.com/in/jane-roe","https://www.youtube.com/channel/UCabc123"]}</script>`)
	pi := parsePhone("+201001234567")
	m := pi.matcher()
	pr.text += " +201001234567"
	lo, hi, _, _ := m.locate(pr.text)
	x := extractNear(pr, "phone", phoneTest(pi), m, lo, hi)
	var users []string
	for _, e := range x.ents {
		if e.Type == models.EntUsername {
			users = append(users, e.Value)
		}
	}
	if len(users) != 1 || users[0] != "jane-roe" {
		t.Errorf("usernames %v", users)
	}
}
