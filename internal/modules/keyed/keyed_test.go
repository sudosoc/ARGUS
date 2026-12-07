// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keyed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

const secret = "TOPSECRETKEY123"

func server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/shodan/host/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"org":"Example Org","isp":"Example ISP","ports":[22,443],"hostnames":["h.example.org"],"vulns":["CVE-2024-0001"],"last_update":"2026-01-01","data":[{"product":"nginx","port":443}]}`))
	})
	mux.HandleFunc("/api/v2/hosts/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"result":{"services":[{"port":443,"service_name":"HTTPS","transport_protocol":"TCP"}],"autonomous_system":{"name":"EX","asn":64500},"location":{"country":"Egypt"}}}`))
	})
	mux.HandleFunc("/v2/noise/context/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("key") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"seen":true,"classification":"benign","actor":"Example Scanner","tags":["web scanner"],"first_seen":"2024-01-01","last_seen":"2026-01-01","metadata":{"organization":"Ex","category":"hosting"}}`))
	})
	mux.HandleFunc("/api/v3/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-apikey") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"attributes":{"reputation":3,"last_analysis_stats":{"malicious":0,"suspicious":1,"harmless":70},"registrar":"Reg Inc","creation_date":1500000000,"categories":{"a":"business"}}}}`))
	})
	mux.HandleFunc("/v1/domain/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("APIKEY") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"subdomains":["www","mail","dev"]}`))
	})
	mux.HandleFunc("/v2/domain-search", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"organization":"Example","pattern":"{first}.{last}","emails":[{"value":"Jane.Roe@example.org","type":"personal","confidence":90,"first_name":"Jane","last_name":"Roe","position":"CTO"}]}}`))
	})
	mux.HandleFunc("/api/v3/breachedaccount/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "clean@") {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`[{"Name":"ExampleBreach","BreachDate":"2020-05-05","DataClasses":["Email addresses","Passwords"]}]`))
	})
	mux.HandleFunc("/search/companies", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"title":"EXAMPLE LTD","company_number":"01234567","company_status":"active","date_of_creation":"2010-01-01","address":{"locality":"London","address_line_1":"1 Private Road"}}]}`))
	})
	mux.HandleFunc("/v0.4/companies/search", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_token") != secret {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"results":{"companies":[{"company":{"name":"Example Ltd","company_number":"1","jurisdiction_code":"gb","incorporation_date":"2010-01-01","current_status":"Active"}}]}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func scan(t *testing.T, s *Scanner, tg models.Target) []models.Finding {
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(4, 4)
	defer p.Close()
	var mu sync.Mutex
	var out []models.Finding
	if err := s.Scan(context.Background(), tg, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { mu.Lock(); out = append(out, f); mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKeyedSourcesAreOffUntilEnabledAndNeverLeakTheKey(t *testing.T) {
	srv := server(t)
	old := map[string]string{}
	for k, v := range bases {
		old[k] = v
		bases[k] = srv.URL
	}
	defer func() {
		for k, v := range old {
			bases[k] = v
		}
	}()
	all := func(string) (string, bool) { return secret, true }
	tg := models.Target{IP: "192.0.2.1", Domain: "example.org", Email: "someone@example.org", Company: "Example", FullName: "Jane Roe"}

	if s := New(func(string) (string, bool) { return secret, false }); s.CanRun(tg) || len(scan(t, s, tg)) != 0 {
		t.Error("a provider that is switched off must not run or send anything")
	}
	if s := New(func(string) (string, bool) { return "", true }); s.CanRun(tg) {
		t.Error("a provider without a key must not run")
	}
	s := New(func(p string) (string, bool) {
		if p == "censys" {
			return "id:" + secret, true
		}
		if p == "companieshouse" {
			return secret, true
		}
		return secret, true
	})
	_ = all
	got := scan(t, s, tg)
	by := map[string]models.Finding{}
	for _, f := range got {
		by[f.Source] = f
	}
	for _, want := range []string{"Shodan host 192.0.2.1", "Censys host 192.0.2.1", "GreyNoise context 192.0.2.1", "VirusTotal example.org", "SecurityTrails subdomains example.org",
		"Hunter domain search example.org", "Have I Been Pwned someone@example.org", "Companies House companies search", "OpenCorporates search"} {
		f, ok := by[want]
		if !ok || f.Status != models.StatusFound {
			t.Errorf("missing %q (all: %v)", want, keys(by))
			continue
		}
		if f.Details["needs key"] == "" {
			t.Errorf("%q does not say it needs a key", want)
		}
	}
	if !strings.Contains(by["Shodan host 192.0.2.1"].Details["products"], "nginx:443") {
		t.Errorf("shodan products: %v", by["Shodan host 192.0.2.1"].Details)
	}
	blob, _ := json.Marshal(got)
	if strings.Contains(string(blob), secret) {
		t.Error("the key appears in a finding")
	}
	if strings.Contains(string(blob), "1 Private Road") {
		t.Error("a registered office address was kept")
	}
}

func TestKeyIsScrubbedFromNetworkErrors(t *testing.T) {
	old := bases["shodan"]
	defer func() { bases["shodan"] = old }()
	bases["shodan"] = "http://127.0.0.1:1" // nothing listens here
	s := New(func(p string) (string, bool) { return secret, p == "shodan" })
	got := scan(t, s, models.Target{IP: "192.0.2.9"})
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Fatalf("want one error finding, got %+v", got)
	}
	if strings.Contains(got[0].Details["error"], secret) {
		t.Errorf("the key leaked into an error: %q", got[0].Details["error"])
	}
}

func keys(m map[string]models.Finding) []string {
	var o []string
	for k := range m {
		o = append(o, k)
	}
	return o
}
