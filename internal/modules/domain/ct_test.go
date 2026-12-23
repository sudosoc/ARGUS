// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func testCertPEM(t *testing.T, org string) string {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "ex.test", Organization: []string{org}, Country: []string{"GB"}, Locality: []string{"London"}},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"ex.test"}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func crtServer(t *testing.T, org string, fail bool) (reqs *[]string) {
	t.Helper()
	var seen []string
	big := make([]string, 50)
	for i := range big {
		big[i] = fmt.Sprintf("h%d.big.test", i)
	}
	rows := `[
{"id":1,"issuer_name":"C=US, O=Let's Encrypt, CN=R3","common_name":"ex.test","name_value":"ex.test\nwww.ex.test","entry_timestamp":"2021-03-02T10:00:00.123","not_before":"2021-03-02T09:00:00"},
{"id":2,"issuer_name":"C=US, O=DigiCert Inc, CN=DigiCert TLS","common_name":"ex.test","name_value":"ex.test\nsib.test","entry_timestamp":"2023-05-01T10:00:00","not_before":"2023-05-01T09:00:00"},
{"id":3,"issuer_name":"C=US, O=DigiCert Inc, CN=DigiCert TLS","common_name":"ex.test","name_value":"ex.test\nsib.test\n*.ex.test","entry_timestamp":"2024-05-01T10:00:00","not_before":"2024-05-01T09:00:00"},
{"id":4,"issuer_name":"O=Cloudflare, Inc.","common_name":"sni1.cloudflaressl.com","name_value":"ex.test\nsni1.cloudflaressl.com\nmulti.test","entry_timestamp":"2022-01-01T10:00:00"},
{"id":5,"issuer_name":"O=Sectigo","common_name":"big.test","name_value":"ex.test\n` + strings.Join(big, `\n`) + `","entry_timestamp":"2022-02-01T10:00:00"}
]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RawQuery)
		q := r.URL.Query()
		switch {
		case fail:
			http.Error(w, "busy", 502)
		case q.Get("d") != "":
			_, _ = w.Write([]byte(testCertPEM(t, org)))
		case q.Get("O") != "":
			_, _ = w.Write([]byte(`[{"id":9,"issuer_name":"O=DigiCert","name_value":"orgsite.test\nex.test","entry_timestamp":"2020-01-01T00:00:00"}]`))
		default:
			_, _ = w.Write([]byte(rows))
		}
	}))
	old := crtBase
	crtBase = srv.URL
	crtMemo.Lock()
	crtMemo.m = map[string]*crtEntry{}
	crtMemo.Unlock()
	t.Cleanup(func() { crtBase = old; srv.Close() })
	return &seen
}

func TestCertificateTransparencyHistorySiblingsAndOrg(t *testing.T) {
	reqs := crtServer(t, "Example Ltd", false)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	ctJob(context.Background(), c, "ex.test", collect(&got))
	by := map[string]models.Finding{}
	for _, f := range got {
		by[f.Source] = f
	}
	h := by["Certificate Transparency history"]
	if h.Details["certificates"] != "5" || h.Details["first certificate logged"] != "2021-03-02" || !strings.Contains(h.Details["newest host names"], "www.ex.test (first seen 2021-03-02)") {
		t.Fatalf("history: %+v", h.Details)
	}
	if !strings.Contains(h.Details["authorities by year"], "2021: Let's Encrypt") || !strings.Contains(h.Details["authorities by year"], "2023: DigiCert Inc") {
		t.Errorf("authorities: %q", h.Details["authorities by year"])
	}
	ls := linksOf(t, got)
	kinds := map[string]models.InfraLink{}
	for _, l := range ls {
		kinds[l.B+"|"+l.Kind] = l
	}
	s, ok := kinds["sib.test|ct-same-certificate"]
	if !ok || s.Weight != 0.7 {
		t.Fatalf("sibling link missing or wrong: %+v", ls)
	}
	for k := range kinds {
		if strings.HasPrefix(k, "multi.test") || strings.Contains(k, "cloudflare") || strings.Contains(k, "big.test") {
			t.Errorf("multi-tenant or huge certificate produced a relation: %s", k)
		}
	}
	if _, ok := kinds["orgsite.test|ct-same-org"]; !ok {
		t.Errorf("organisation search result missing: %+v", ls)
	}
	o := by["Organisation in certificate"]
	if o.Details["organisation"] != "Example Ltd" || o.Details["country"] != "GB" {
		t.Errorf("org: %+v", o.Details)
	}
	f := by["Domains on the same certificates"]
	if len(f.Entities) != 1 || f.Entities[0].Value != "sib.test" || f.Entities[0].Basis == "" {
		t.Errorf("sib.test shares two certificates and may be followed, others may not: %+v", f.Entities)
	}
	// the list was asked once for the history job (the memo serves the subdomain source too)
	n := 0
	for _, q := range *reqs {
		if strings.Contains(q, "q=%25.ex.test") || strings.Contains(q, "q=%.ex.test") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("crt.sh list requested %d times", n)
	}
}

func TestCertificateOrganisationWithoutCompanyFormIsNotSearched(t *testing.T) {
	reqs := crtServer(t, "Jane Roe", false)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	ctJob(context.Background(), c, "ex.test", collect(&got))
	for _, q := range *reqs {
		if strings.Contains(q, "O=") {
			t.Fatalf("a possible sole trader was searched: %s", q)
		}
	}
	for _, f := range got {
		if f.Source == "Organisation in certificate" && !strings.Contains(f.Details["note"], "sole trader") {
			t.Errorf("no caveat: %+v", f.Details)
		}
	}
}

func TestCertificateTransparencyFailureIsAGap(t *testing.T) {
	crtServer(t, "x", true)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	ctJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 || got[0].Status != models.StatusError || !strings.Contains(got[0].Details["error"], "gap") {
		t.Fatalf("%+v", got)
	}
}

func TestCrtSubdomainSourceUsesTheSharedAnswer(t *testing.T) {
	crtServer(t, "x", false)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	names := subSources[0].run(context.Background(), c, "ex.test")
	if len(names) < 4 || !strings.Contains(strings.Join(names, " "), "www.ex.test") {
		t.Fatalf("%v", names)
	}
}
