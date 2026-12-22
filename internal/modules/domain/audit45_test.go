// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/rdap"
)

func collect(into *[]models.Finding) func(models.Finding) {
	return func(f models.Finding) { *into = append(*into, f) }
}

// F1: names answered by a wildcard record work; they are not takeover candidates.
func TestTakeoverIgnoresWildcardAnsweredNames(t *testing.T) {
	oldS, oldH, oldC := subSources, lookupHost, lookupCNAME
	defer func() { subSources, lookupHost, lookupCNAME = oldS, oldH, oldC }()
	subSources = []subSource{{"stub", func(context.Context, *httpx.Client, string) []string {
		return []string{"blog.ex.test", "shop.ex.test", "gone.ex.test"}
	}}}
	lookupHost = func(_ context.Context, n string) ([]string, error) {
		if n == "gone.ex.test" {
			return nil, &net.DNSError{Err: "no such host", Name: n, IsNotFound: true}
		}
		return []string{"192.0.2.1"}, nil // wildcard: every other name answers
	}
	lookupCNAME = func(_ context.Context, n string) (string, error) {
		if n == "gone.ex.test" {
			return "dead.herokuapp.com.", nil
		}
		return "owner.github.io.", nil
	}
	var got []models.Finding
	subdomainsJob(context.Background(), nil, "ex.test", collect(&got))
	var tk []string
	for _, f := range got {
		if f.Category == "takeover" {
			tk = append(tk, f.Source)
		}
	}
	if len(tk) != 1 || !strings.Contains(tk[0], "gone.ex.test") {
		t.Fatalf("only the really dangling name may be reported, got %v", tk)
	}
}

func rdapServer(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
	old := rdap.BaseURL
	rdap.BaseURL = srv.URL
	t.Cleanup(func() { rdap.BaseURL = old; srv.Close() })
}

// F2: the registrar's staff and a privacy proxy are not the owner.
func TestRDAPRegistrarStaffAndProxyAreNotOwnerEntities(t *testing.T) {
	rdapServer(t, `{"ldhName":"ex.test","entities":[
	 {"roles":["registrar"],"vcardArray":["vcard",[["fn",{},"text","Big Registrar"],["org",{},"text",["Big Registrar Inc"]]]],
	  "entities":[{"roles":["technical"],"vcardArray":["vcard",[["fn",{},"text","NOC"],["email",{},"text","noc@bigregistrar.test"]]]},
	              {"roles":["administrative"],"vcardArray":["vcard",[["fn",{},"text","Rita Registrar"],["email",{},"text","rita@bigregistrar.test"]]]}]},
	 {"roles":["registrant"],"vcardArray":["vcard",[["fn",{},"text","Domains By Proxy, LLC"],["email",{},"text","ex.test@domainsbyproxy.com"]]]}]}`)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	rdapJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 {
		t.Fatalf("findings: %+v", got)
	}
	if len(got[0].Entities) != 0 {
		t.Errorf("no entity may come from the registrar's staff or the proxy: %+v", got[0].Entities)
	}
	if got[0].Details["registrant hidden"] == "" {
		t.Errorf("the hidden owner should be stated: %+v", got[0].Details)
	}
}

func TestRDAPRealRegistrantStillBecomesEntity(t *testing.T) {
	rdapServer(t, `{"ldhName":"ex.test","entities":[{"roles":["registrant"],"vcardArray":["vcard",[["fn",{},"text","Jane Doe"],["email",{},"text","jane@ex.test"]]]}]}`)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	rdapJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 || len(got[0].Entities) != 2 {
		t.Fatalf("want e-mail and name: %+v", got)
	}
}

// ---- F3: e-mail security claims ----------------------------------------

type fakeDNS struct {
	txt  map[string][]string
	txtE map[string]error
	mx   []*net.MX
	mxE  error
}

func (f fakeDNS) install(t *testing.T) {
	old := dnsr
	t.Cleanup(func() { dnsr = old })
	notFound := func(n string) error { return &net.DNSError{Err: "no such host", Name: n, IsNotFound: true} }
	dnsr.IP = func(_ context.Context, n string) ([]net.IP, error) { return []net.IP{net.ParseIP("192.0.2.1")}, nil }
	dnsr.NS = func(_ context.Context, n string) ([]*net.NS, error) { return nil, notFound(n) }
	dnsr.CNAME = func(_ context.Context, n string) (string, error) { return n + ".", nil }
	dnsr.MX = func(_ context.Context, n string) ([]*net.MX, error) { return f.mx, f.mxE }
	dnsr.TXT = func(_ context.Context, n string) ([]string, error) {
		if e, ok := f.txtE[n]; ok {
			return nil, e
		}
		if v, ok := f.txt[n]; ok {
			return v, nil
		}
		return nil, notFound(n)
	}
}

func emailFinding(t *testing.T, domain string) map[string]string {
	t.Helper()
	var got []models.Finding
	dnsJob(context.Background(), nil, domain, collect(&got))
	for _, f := range got {
		if f.Category == "email-security" {
			return f.Details
		}
	}
	return map[string]string{}
}

func TestMailClaimsNeedARealAnswer(t *testing.T) {
	mx := []*net.MX{{Host: "mx.ex.test.", Pref: 10}}
	servfail := &net.DNSError{Err: "server misbehaving", IsTemporary: true}

	// TXT lookups fail: nothing may be called "missing"
	fakeDNS{mx: mx, txtE: map[string]error{"ex.test": servfail, "_dmarc.ex.test": servfail}}.install(t)
	em := emailFinding(t, "ex.test")
	for _, k := range []string{"SPF", "DMARC"} {
		if strings.Contains(em[k], "missing") || strings.Contains(em[k], "spoof") {
			t.Errorf("%s after a DNS error: %q", k, em[k])
		}
	}

	// null MX: the domain accepts no mail; no spoofing claim
	fakeDNS{mx: []*net.MX{{Host: ".", Pref: 0}}}.install(t)
	em = emailFinding(t, "ex.test")
	if em["SPF"] != "" || em["DMARC"] != "" || !strings.Contains(em["Mail"], "null MX") {
		t.Errorf("null MX: %+v", em)
	}

	// subdomain inherits the organisational DMARC policy
	fakeDNS{mx: mx, txt: map[string][]string{"_dmarc.ex.test": {"v=DMARC1; p=reject"}}}.install(t)
	em = emailFinding(t, "mail.ex.test")
	if em["DMARC"] == "missing" || em["DMARC policy"] != "reject" || !strings.Contains(em["DMARC applies from"], "ex.test") {
		t.Errorf("inherited DMARC: %+v", em)
	}
	if strings.Contains(em["SPF"], "missing") {
		t.Errorf("no SPF but an enforcing DMARC is not 'missing': %q", em["SPF"])
	}

	// a real gap is still reported
	fakeDNS{mx: mx}.install(t)
	em = emailFinding(t, "ex.test")
	if !strings.Contains(em["SPF"], "missing") || em["DMARC"] != "missing" {
		t.Errorf("real gap lost: %+v", em)
	}
}

func TestDKIMNeedsAKeyRecord(t *testing.T) {
	// a wildcard TXT below the name answers every selector with an SPF line
	f := fakeDNS{mx: []*net.MX{{Host: "mx.ex.test.", Pref: 10}}, txt: map[string][]string{}}
	f.install(t)
	dnsr.TXT = func(_ context.Context, n string) ([]string, error) {
		if strings.Contains(n, "_domainkey.") {
			if strings.HasPrefix(n, "google.") {
				return []string{"v=DKIM1; k=rsa; p=MIGf"}, nil
			}
			return []string{"v=spf1 -all"}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: n, IsNotFound: true}
	}
	em := emailFinding(t, "ex.test")
	if em["DKIM selectors found"] != "google" {
		t.Errorf("only a real key record counts: %q", em["DKIM selectors found"])
	}
}

func TestDNSAbsent(t *testing.T) {
	if !dnsAbsent(nil) || !dnsAbsent(&net.DNSError{IsNotFound: true}) || dnsAbsent(errors.New("timeout")) || dnsAbsent(&net.DNSError{IsTimeout: true}) {
		t.Error("dnsAbsent")
	}
}

// ---- F4: a redirect to another site --------------------------------------

func TestWebJobDoesNotAttributeAnotherSite(t *testing.T) {
	const home = `<html><head><title>ex.test is for sale</title>
<script type="application/ld+json">{"@type":"Person","name":"Bob Broker","email":"bob@broker.test"}</script></head>
<body>contact bob@broker.test <a href="https://twitter.com/brokertest">t</a></body></html>`
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			http.Error(w, "no tls here", http.StatusBadGateway)
			return
		}
		switch r.Host {
		case "ex.test":
			http.Redirect(w, r, "http://broker.test/sale?d=ex.test", http.StatusFound)
		case "broker.test":
			if strings.HasSuffix(r.URL.Path, "security.txt") {
				_, _ = w.Write([]byte("Contact: mailto:security@broker.test\n"))
				return
			}
			_, _ = w.Write([]byte(home))
		case "www.ex.test":
			_, _ = w.Write([]byte(`<html><head><title>Ex Test</title></head><body>hello</body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	c, err := httpx.New(httpx.Options{Retries: 0, Proxies: []string{proxy.URL}})
	if err != nil {
		t.Fatal(err)
	}
	var got []models.Finding
	webJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 || got[0].Source != "Website" {
		var srcs []string
		for _, f := range got {
			srcs = append(srcs, f.Source)
		}
		t.Fatalf("a redirect to another site must give only the Website finding, got %v", srcs)
	}
	if !strings.Contains(got[0].Details["note"], "another site") || got[0].Record != nil {
		t.Errorf("%+v", got[0])
	}
}

func TestSecurityTxtContactAtAnotherSiteIsNotStrong(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		if strings.HasSuffix(r.URL.Path, "security.txt") {
			_, _ = w.Write([]byte("Contact: mailto:own@ex.test\nContact: mailto:triage@disclosure.test\n"))
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>Ex Test Studio</title></head><body>hello</body></html>`))
	}))
	defer proxy.Close()
	c, _ := httpx.New(httpx.Options{Retries: 0, Proxies: []string{proxy.URL}})
	var got []models.Finding
	webJob(context.Background(), c, "ex.test", collect(&got))
	strong := map[string]bool{}
	for _, f := range got {
		if f.Source == "security.txt" {
			for _, e := range f.Entities {
				strong[e.Value] = e.Strong
			}
		}
	}
	if !strong["own@ex.test"] || strong["triage@disclosure.test"] {
		t.Errorf("only the domain's own address is strong: %+v", strong)
	}
}
