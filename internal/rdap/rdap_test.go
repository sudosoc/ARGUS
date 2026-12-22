// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package rdap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/util"
)

func TestRedacted(t *testing.T) {
	for _, v := range []string{"", "REDACTED FOR PRIVACY", "Data Protected", "not disclosed", "Privacy Contact"} {
		if !redacted(v) {
			t.Errorf("%q should be redacted", v)
		}
	}
	for _, v := range []string{"Jane Doe", "Acme Inc", "abuse@acme.org"} {
		if redacted(v) {
			t.Errorf("%q is real data", v)
		}
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if util.FirstNonEmpty("", "", "x", "y") != "x" || util.FirstNonEmpty() != "" {
		t.Error("firstNonEmpty")
	}
}

func TestFlatten(t *testing.T) {
	raw := `{"roles":["registrant"],"vcardArray":["vcard",[
		["version",{},"text","4.0"],
		["fn",{},"text","Jane Doe"],
		["org",{},"text",["Acme Inc"]],
		["email",{},"text","Jane@Acme.ORG"],
		["tel",{},"uri","tel:+15551234"]]],
	  "entities":[{"roles":["abuse"],"vcardArray":["vcard",[["email",{},"text","abuse@acme.org"],["fn",{},"text","REDACTED FOR PRIVACY"]]]},
	             {"roles":["noc"],"vcardArray":["vcard",[["fn",{},"text","REDACTED"]]]}]}`
	var e rEntity
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	got := flatten(e)
	if len(got) != 2 {
		t.Fatalf("want 2 contacts (the fully redacted one is dropped), got %+v", got)
	}
	c := got[0]
	if c.Name != "Jane Doe" || c.Org != "Acme Inc" || c.Email != "jane@acme.org" || c.Phone != "+15551234" {
		t.Errorf("first contact: %+v", c)
	}
	if got[1].Email != "abuse@acme.org" || got[1].Name != "" {
		t.Errorf("redacted name must be blanked, other fields kept: %+v", got[1])
	}
}

func TestFlattenMarksRegistrarStaff(t *testing.T) {
	raw := `{"roles":["registrar"],"vcardArray":["vcard",[["fn",{},"text","Big Registrar"],["email",{},"text","help@bigregistrar.test"]]],
	  "entities":[{"roles":["technical"],"vcardArray":["vcard",[["fn",{},"text","Rita Registrar"],["email",{},"text","rita@bigregistrar.test"]]]}]}`
	var e rEntity
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	got := flatten(e)
	if len(got) != 2 || got[1].Under != "registrar" || !IsRegistrarSide(got[1]) || !IsRegistrarSide(got[0]) {
		t.Fatalf("nested registrar staff must be marked: %+v", got)
	}
	own := Contact{Roles: []string{"registrant"}, Name: "Jane Doe", Email: "jane@acme.test"}
	if IsRegistrarSide(own) || IsProxy(own) {
		t.Error("an ordinary registrant is neither")
	}
}

func TestIsProxy(t *testing.T) {
	for _, c := range []Contact{
		{Org: "Domains By Proxy, LLC", Email: "ex.test@domainsbyproxy.com"},
		{Name: "WhoisGuard Protected"}, {Org: "Withheld for Privacy ehf"}, {Email: "x@contactprivacy.com"},
		{Org: "Identity Protect Limited"},
	} {
		if !IsProxy(c) {
			t.Errorf("%+v is a privacy service", c)
		}
	}
	if IsProxy(Contact{Name: "Jane Doe", Org: "Acme Inc", Email: "jane@acme.test"}) {
		t.Error("a real registrant is not a proxy")
	}
}

func TestPublicSuffixLen(t *testing.T) {
	for name, want := range map[string]int{
		"example.com": 1, "example.co.uk": 2, "example.com.eg": 2, "example.or.jp": 2, "shop.example.me.uk": 2,
		"example.go.ke": 2, "example.sch.uk": 2, "example.io": 1, "shop.abc.de": 1, "me.uk": 1,
	} {
		if got := SuffixLenOf(name); got != want {
			t.Errorf("SuffixLenOf(%s) = %d, want %d", name, got, want)
		}
	}
}

func TestLookupDomainNeverAsksForAPublicSuffix(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path == "/domain/co.uk" || r.URL.Path == "/domain/uk" {
			_, _ = w.Write([]byte(`{"ldhName":"co.uk","events":[{"eventAction":"registration","eventDate":"1996-01-01T00:00:00Z"}]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	old := BaseURL
	defer func() { BaseURL = old }()
	BaseURL = srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	d, err := LookupDomain(context.Background(), c, "free-name.co.uk")
	if err == nil {
		t.Fatalf("an unregistered name must not borrow the suffix's record: %+v", d)
	}
	for _, p := range asked {
		if p == "/domain/co.uk" || p == "/domain/uk" {
			t.Errorf("asked the registry for a public suffix: %v", asked)
		}
	}
}
