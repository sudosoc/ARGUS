// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package keyed holds the collectors that need a key the operator supplies: Shodan, Censys, SecurityTrails, VirusTotal, Hunter,
// Have I Been Pwned, GreyNoise (full context), Companies House and OpenCorporates. Every one is off until its key is saved in
// Settings and the provider is switched on; a collector without a usable key does nothing and sends nothing. A key is sent only to
// its own service, in a header where the service allows one, and is removed from every error text and log line before it is kept.
package keyed

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// Providers lists the settings ids this module reads.
var Providers = []string{"shodan", "censys", "securitytrails", "virustotal", "hunter", "hibp", "greynoise", "companieshouse", "opencorporates"}

// bases are the service addresses; tests point them at a local server.
var bases = map[string]string{
	"shodan": "https://api.shodan.io", "censys": "https://search.censys.io", "securitytrails": "https://api.securitytrails.com",
	"virustotal": "https://www.virustotal.com", "hunter": "https://api.hunter.io", "hibp": "https://haveibeenpwned.com",
	"greynoise": "https://api.greynoise.io", "companieshouse": "https://api.company-information.service.gov.uk", "opencorporates": "https://api.opencorporates.com",
}

// Scanner is the module. Keys resolves a provider id to its key and whether the operator switched it on.
type Scanner struct {
	Keys func(provider string) (string, bool)
}

var _ scanner.Scanner = (*Scanner)(nil)

// New returns the module.
func New(keys func(string) (string, bool)) *Scanner { return &Scanner{Keys: keys} }

func (s *Scanner) Name() string { return "keyed" }
func (s *Scanner) Description() string {
	return "services that need a key you saved in Settings (Shodan, Censys, SecurityTrails, VirusTotal, Hunter, HIBP, GreyNoise, Companies House, OpenCorporates); off until a key is saved and switched on"
}

func (s *Scanner) key(p string) (string, bool) {
	if s.Keys == nil {
		return "", false
	}
	k, on := s.Keys(p)
	return strings.TrimSpace(k), on && strings.TrimSpace(k) != ""
}

func (s *Scanner) any() bool {
	for _, p := range Providers {
		if _, ok := s.key(p); ok {
			return true
		}
	}
	return false
}

func (s *Scanner) CanRun(t models.Target) bool {
	return s.any() && (t.IP != "" || t.Domain != "" || t.Email != "" || t.Company != "" || t.FullName != "")
}

// call sends one request, decodes JSON, and removes the key from any error text. 404 is reported as (nil, 404).
func call(ctx context.Context, c *httpx.Client, key string, req httpx.Request, out any) (int, error) {
	req.Timeout = 20 * time.Second
	req.MaxBody = 1 << 20
	req.NoRetry = true
	req.NoRedirect = true // a custom key header or ?key= must never follow a redirect to another host
	resp, err := c.Do(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("%s", scrub(err.Error(), key))
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if out != nil && json.Unmarshal(resp.Body, out) != nil {
		return 200, fmt.Errorf("unreadable answer")
	}
	return 200, nil
}

func scrub(s, key string) string {
	if key == "" {
		return s
	}
	for _, k := range []string{key, url.QueryEscape(key), url.PathEscape(key), base64.StdEncoding.EncodeToString([]byte(key))} {
		s = strings.ReplaceAll(s, k, "***")
	}
	return s
}

func fail(source string, status int, err error) models.Finding {
	msg := err.Error()
	switch status {
	case 401, 403:
		msg += ": the key was refused (check it in Settings)"
	case 402:
		msg += ": this endpoint needs a paid plan"
	case 429:
		msg += ": rate limit reached"
	}
	return models.Finding{Source: source, Category: "keyed", Status: models.StatusError, Details: map[string]string{"error": msg}}
}

func found(source, link string, conf float64, d map[string]string, ents ...models.Entity) models.Finding {
	d["needs key"] = "yes (the key you saved in Settings)"
	return models.Finding{Source: source, Category: "keyed", URL: link, Status: models.StatusFound, Confidence: conf, Details: d, Entities: ents}
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	var wg sync.WaitGroup
	run := func(provider string, f func(key string)) {
		key, ok := s.key(provider)
		if !ok {
			return
		}
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() { defer wg.Done(); f(key) }); err != nil {
			wg.Done()
		}
	}
	c := d.HTTP
	domain, _ := intel.NormalizeDomain(t.Domain)
	if t.IP != "" {
		ip := t.IP
		run("shodan", func(k string) { shodanHost(ctx, c, k, ip, emit) })
		run("censys", func(k string) { censysHost(ctx, c, k, ip, emit) })
		run("greynoise", func(k string) { greynoise(ctx, c, k, ip, emit) })
		run("virustotal", func(k string) { virustotal(ctx, c, k, "ip_addresses", ip, emit) })
	}
	if domain != "" {
		run("securitytrails", func(k string) { securityTrails(ctx, c, k, domain, emit) })
		run("virustotal", func(k string) { virustotal(ctx, c, k, "domains", domain, emit) })
		run("hunter", func(k string) { hunter(ctx, c, k, domain, emit) })
	}
	if e := strings.ToLower(strings.TrimSpace(t.Email)); strings.Contains(e, "@") {
		run("hibp", func(k string) { hibp(ctx, c, k, e, emit) })
	}
	if q := strings.TrimSpace(t.Company); q != "" {
		run("companieshouse", func(k string) { companiesHouse(ctx, c, k, "companies", q, emit) })
		run("opencorporates", func(k string) { openCorporates(ctx, c, k, q, emit) })
	}
	if q := strings.TrimSpace(t.FullName); q != "" {
		run("companieshouse", func(k string) { companiesHouse(ctx, c, k, "officers", q, emit) })
	}
	wg.Wait()
	return ctx.Err()
}

func list(s []string, n int) string {
	if len(s) > n {
		s = append(append([]string{}, s[:n]...), fmt.Sprintf("… (%d more)", len(s)-n))
	}
	return strings.Join(s, ", ")
}

func shodanHost(ctx context.Context, c *httpx.Client, key, ip string, emit func(models.Finding)) {
	var r struct {
		Org, ISP, OS string
		Ports        []int    `json:"ports"`
		Hostnames    []string `json:"hostnames"`
		Domains      []string `json:"domains"`
		Vulns        []string `json:"vulns"`
		LastUpdate   string   `json:"last_update"`
		Country      string   `json:"country_name"`
		City         string   `json:"city"`
		Data         []struct {
			Product string `json:"product"`
			Port    int    `json:"port"`
		} `json:"data"`
	}
	// Shodan accepts the key only as a query parameter; it is removed from any error text by call.
	st, err := call(ctx, c, key, httpx.Request{URL: bases["shodan"] + "/shodan/host/" + url.PathEscape(ip) + "?key=" + url.QueryEscape(key)}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("Shodan host "+ip, st, err))
		}
		return
	}
	ports := make([]string, 0, len(r.Ports))
	for _, p := range r.Ports {
		ports = append(ports, strconv.Itoa(p))
	}
	var prods []string
	for _, x := range r.Data {
		if x.Product != "" {
			prods = append(prods, x.Product+":"+strconv.Itoa(x.Port))
		}
	}
	d := map[string]string{"organisation": r.Org, "ISP": r.ISP, "open ports": strings.Join(ports, ", "), "hostnames": list(r.Hostnames, 8), "last update": r.LastUpdate}
	if len(prods) > 0 {
		d["products"] = list(prods, 10)
	}
	if len(r.Vulns) > 0 {
		d["known vulnerabilities (as indexed)"] = list(r.Vulns, 12)
	}
	var ents []models.Entity
	for _, h := range r.Hostnames {
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: h})
	}
	emit(found("Shodan host "+ip, "https://www.shodan.io/host/"+ip, 0.85, d, ents...))
}

func censysHost(ctx context.Context, c *httpx.Client, key, ip string, emit func(models.Finding)) {
	id, secret, ok := strings.Cut(key, ":")
	if !ok {
		emit(fail("Censys host "+ip, 0, fmt.Errorf("the Censys key must be written API-ID:SECRET")))
		return
	}
	var r struct {
		Result struct {
			Services []struct {
				Port              int    `json:"port"`
				ServiceName       string `json:"service_name"`
				TransportProtocol string `json:"transport_protocol"`
			} `json:"services"`
			AutonomousSystem struct {
				Name string `json:"name"`
				ASN  int    `json:"asn"`
			} `json:"autonomous_system"`
			Location struct {
				Country string `json:"country"`
			} `json:"location"`
			LastUpdated string `json:"last_updated_at"`
		} `json:"result"`
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(id+":"+secret))
	st, err := call(ctx, c, key, httpx.Request{URL: bases["censys"] + "/api/v2/hosts/" + url.PathEscape(ip), Headers: map[string]string{"Authorization": auth, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("Censys host "+ip, st, err))
		}
		return
	}
	var sv []string
	for _, x := range r.Result.Services {
		sv = append(sv, fmt.Sprintf("%d/%s %s", x.Port, strings.ToLower(x.TransportProtocol), x.ServiceName))
	}
	d := map[string]string{"services": list(sv, 15), "network": fmt.Sprintf("AS%d %s", r.Result.AutonomousSystem.ASN, r.Result.AutonomousSystem.Name), "country": r.Result.Location.Country, "last updated": r.Result.LastUpdated}
	emit(found("Censys host "+ip, "https://search.censys.io/hosts/"+ip, 0.85, d))
}

func greynoise(ctx context.Context, c *httpx.Client, key, ip string, emit func(models.Finding)) {
	var r struct {
		Seen           bool     `json:"seen"`
		Classification string   `json:"classification"`
		Actor          string   `json:"actor"`
		Tags           []string `json:"tags"`
		CVE            []string `json:"cve"`
		FirstSeen      string   `json:"first_seen"`
		LastSeen       string   `json:"last_seen"`
		Metadata       struct {
			Organization string `json:"organization"`
			Country      string `json:"country"`
			Category     string `json:"category"`
		} `json:"metadata"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["greynoise"] + "/v2/noise/context/" + url.PathEscape(ip), Headers: map[string]string{"key": key, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("GreyNoise context "+ip, st, err))
		}
		return
	}
	if !r.Seen {
		return
	}
	d := map[string]string{"classification": r.Classification, "actor": r.Actor, "tags": list(r.Tags, 10), "CVEs probed": list(r.CVE, 10), "first seen": r.FirstSeen, "last seen": r.LastSeen, "organisation": r.Metadata.Organization, "category": r.Metadata.Category}
	emit(found("GreyNoise context "+ip, "https://viz.greynoise.io/ip/"+ip, 0.85, d))
}

func virustotal(ctx context.Context, c *httpx.Client, key, kind, id string, emit func(models.Finding)) {
	var r struct {
		Data struct {
			Attributes struct {
				Reputation int               `json:"reputation"`
				Stats      map[string]int    `json:"last_analysis_stats"`
				Registrar  string            `json:"registrar"`
				Created    int64             `json:"creation_date"`
				ASOwner    string            `json:"as_owner"`
				Country    string            `json:"country"`
				Categories map[string]string `json:"categories"`
			} `json:"attributes"`
		} `json:"data"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["virustotal"] + "/api/v3/" + kind + "/" + url.PathEscape(id), Headers: map[string]string{"x-apikey": key, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("VirusTotal "+id, st, err))
		}
		return
	}
	a := r.Data.Attributes
	d := map[string]string{"reputation score": strconv.Itoa(a.Reputation), "registrar": a.Registrar, "network owner": a.ASOwner, "country": a.Country}
	var cats []string
	for _, v := range a.Categories {
		cats = append(cats, v)
	}
	sort.Strings(cats)
	d["categories"] = list(cats, 6)
	d["engines: malicious / suspicious / harmless"] = fmt.Sprintf("%d / %d / %d", a.Stats["malicious"], a.Stats["suspicious"], a.Stats["harmless"])
	if a.Created > 0 {
		d["created"] = time.Unix(a.Created, 0).UTC().Format("2006-01-02")
	}
	emit(found("VirusTotal "+id, "https://www.virustotal.com/gui/"+strings.ReplaceAll(kind, "_addresses", "")+"/"+id, 0.8, d))
}

func securityTrails(ctx context.Context, c *httpx.Client, key, domain string, emit func(models.Finding)) {
	var r struct {
		Subdomains []string `json:"subdomains"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["securitytrails"] + "/v1/domain/" + url.PathEscape(domain) + "/subdomains?children_only=false&include_inactive=true", Headers: map[string]string{"APIKEY": key, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("SecurityTrails subdomains "+domain, st, err))
		}
		return
	}
	if len(r.Subdomains) == 0 {
		return
	}
	var ents []models.Entity
	for i, sub := range r.Subdomains {
		if i >= 200 {
			break
		}
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: sub + "." + domain})
	}
	emit(found("SecurityTrails subdomains "+domain, "https://securitytrails.com/domain/"+domain+"/dns", 0.7,
		map[string]string{"subdomains": strconv.Itoa(len(r.Subdomains)), "examples": list(r.Subdomains, 15), "note": "names from a passive DNS index; not every name resolves today"}, ents...))
}

func hunter(ctx context.Context, c *httpx.Client, key, domain string, emit func(models.Finding)) {
	var r struct {
		Data struct {
			Organization string `json:"organization"`
			Pattern      string `json:"pattern"`
			Emails       []struct {
				Value      string `json:"value"`
				Type       string `json:"type"`
				Confidence int    `json:"confidence"`
				First      string `json:"first_name"`
				Last       string `json:"last_name"`
				Position   string `json:"position"`
			} `json:"emails"`
		} `json:"data"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["hunter"] + "/v2/domain-search?limit=10&domain=" + url.QueryEscape(domain), Headers: map[string]string{"X-API-KEY": key, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("Hunter domain search "+domain, st, err))
		}
		return
	}
	var lines []string
	var ents []models.Entity
	for _, e := range r.Data.Emails {
		who := strings.TrimSpace(e.First + " " + e.Last)
		lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s %s %s (%s, confidence %d)", e.Value, who, e.Position, e.Type, e.Confidence)))
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: strings.ToLower(e.Value)})
	}
	if len(lines) == 0 && r.Data.Pattern == "" {
		return
	}
	emit(found("Hunter domain search "+domain, "https://hunter.io/search/"+domain, 0.6,
		map[string]string{"organisation": r.Data.Organization, "address pattern": r.Data.Pattern, "addresses found": strings.Join(lines, "\n"), "note": "work addresses that Hunter found on public pages; a name here is what the page showed"}, ents...))
}

func hibp(ctx context.Context, c *httpx.Client, key, email string, emit func(models.Finding)) {
	var r []struct {
		Name        string   `json:"Name"`
		BreachDate  string   `json:"BreachDate"`
		DataClasses []string `json:"DataClasses"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["hibp"] + "/api/v3/breachedaccount/" + url.PathEscape(email) + "?truncateResponse=false",
		Headers: map[string]string{"hibp-api-key": key, "user-agent": "argus", "Accept": "application/json"}}, &r)
	if st == 404 {
		emit(models.Finding{Source: "Have I Been Pwned " + email, Category: "keyed", Status: models.StatusNotFound, Details: map[string]string{"result": "not in any breach HIBP lists (not proof it was never exposed)"}})
		return
	}
	if err != nil {
		emit(fail("Have I Been Pwned "+email, st, err))
		return
	}
	var lines []string
	for _, b := range r {
		lines = append(lines, b.Name+" ("+b.BreachDate+"): "+strings.Join(b.DataClasses, ", "))
	}
	emit(found("Have I Been Pwned "+email, "https://haveibeenpwned.com/", 0.9, map[string]string{"breaches": strconv.Itoa(len(r)), "details": strings.Join(lines, "\n"),
		"note": "names, dates and kinds of data only; ARGUS never fetches the leaked data itself"}))
}

func companiesHouse(ctx context.Context, c *httpx.Client, key, kind, q string, emit func(models.Finding)) {
	var r struct {
		Items []struct {
			Title       string `json:"title"`
			Number      string `json:"company_number"`
			Status      string `json:"company_status"`
			Created     string `json:"date_of_creation"`
			Description string `json:"description"`
			Count       int    `json:"appointment_count"`
			Address     struct {
				Locality string `json:"locality"`
				Country  string `json:"country"`
			} `json:"address"`
		} `json:"items"`
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"))
	path := "/search/companies?items_per_page=5&q="
	if kind == "officers" {
		path = "/search/officers?items_per_page=5&q="
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["companieshouse"] + path + url.QueryEscape(q), Headers: map[string]string{"Authorization": auth, "Accept": "application/json"}}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("Companies House "+kind, st, err))
		}
		return
	}
	var lines []string
	for _, it := range r.Items {
		// the registered office is left out on purpose: for a one-person company it can be a home address
		line := it.Title
		if it.Number != "" {
			line += " (no. " + it.Number + ", " + it.Status + ", created " + it.Created + ")"
		}
		if it.Count > 0 {
			line += " (" + strconv.Itoa(it.Count) + " appointments)"
		}
		if it.Address.Locality != "" {
			line += ", " + it.Address.Locality
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return
	}
	emit(found("Companies House "+kind+" search", "https://find-and-update.company-information.service.gov.uk/", 0.6,
		map[string]string{"query": q, "matches": strings.Join(lines, "\n"), "note": "UK register; a name match is not proof it is the same person; registered office addresses are not kept"}))
}

func openCorporates(ctx context.Context, c *httpx.Client, key, q string, emit func(models.Finding)) {
	var r struct {
		Results struct {
			Companies []struct {
				Company struct {
					Name         string `json:"name"`
					Number       string `json:"company_number"`
					Jurisdiction string `json:"jurisdiction_code"`
					Incorporated string `json:"incorporation_date"`
					Status       string `json:"current_status"`
					URL          string `json:"opencorporates_url"`
				} `json:"company"`
			} `json:"companies"`
		} `json:"results"`
	}
	st, err := call(ctx, c, key, httpx.Request{URL: bases["opencorporates"] + "/v0.4/companies/search?per_page=5&q=" + url.QueryEscape(q) + "&api_token=" + url.QueryEscape(key)}, &r)
	if err != nil {
		if st != 404 {
			emit(fail("OpenCorporates search", st, err))
		}
		return
	}
	var lines []string
	for _, x := range r.Results.Companies {
		co := x.Company
		lines = append(lines, fmt.Sprintf("%s (%s %s, %s, incorporated %s)", co.Name, co.Jurisdiction, co.Number, co.Status, co.Incorporated))
	}
	if len(lines) == 0 {
		return
	}
	emit(found("OpenCorporates search", "https://opencorporates.com/companies?q="+url.QueryEscape(q), 0.6, map[string]string{"query": q, "matches": strings.Join(lines, "\n"),
		"note": "an exact name can be shared by unrelated companies in different jurisdictions"}))
}
