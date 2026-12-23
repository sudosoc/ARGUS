// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package ip investigates an IP address from public sources only: reverse
// DNS, ASN (Team Cymru over DNS), RDAP registration, geolocation, passively
// indexed open ports / CVEs (Shodan InternetDB), co-hosted domains, and the
// TLS certificate / web banner the address presents on 443/80.
//
// It never scans ports itself.
package ip

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/netguard"
	"github.com/sudosoc/argus/internal/probe"
	"github.com/sudosoc/argus/internal/rdap"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// Scanner is the IP module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New builds the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "ip" }
func (s *Scanner) Description() string {
	return "rDNS, ASN, RDAP, geolocation, open ports/CVEs (passive), co-hosted domains, TLS banner"
}
func (s *Scanner) CanRun(t models.Target) bool { return t.IP != "" }

type job func(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding))

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	a, ok := intel.NormalizeIP(t.IP)
	if !ok {
		return nil
	}
	jobs := []job{ptrJob, asnJob}
	if intel.PublicIP(a) && netguard.Public(a) {
		jobs = append(jobs, rdapJob, geoJob, internetDBJob, greyNoiseJob, reverseIPJob, bannerJob)
	} else {
		emit(fnd(a.String(), "ip", "", 0.9, map[string]string{
			"note": "private / loopback / link-local address: only local DNS checks are possible"}))
	}

	var (
		wg   sync.WaitGroup
		done atomic.Int64
	)
	for _, j := range jobs {
		wg.Add(1)
		err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			j(ctx, d.HTTP, a, emit)
			if d.Progress != nil {
				d.Progress(s.Name(), int(done.Add(1)), len(jobs))
			}
		})
		if err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	return ctx.Err()
}

func fnd(source, category, url string, conf float64, d map[string]string, ents ...models.Entity) models.Finding {
	return models.Finding{Source: source, Category: category, URL: url,
		Status: models.StatusFound, Confidence: conf, Details: d, Entities: ents}
}

func errFinding(source, category string, err error) models.Finding {
	return models.Finding{Source: source, Category: category, Status: models.StatusError,
		Details: map[string]string{"error": err.Error()}}
}

func ptrJob(ctx context.Context, _ *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	lctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	names, _ := net.DefaultResolver.LookupAddr(lctx, a.String())
	if len(names) == 0 {
		return
	}
	var ents []models.Entity
	for i, n := range names {
		names[i] = strings.TrimSuffix(n, ".")
		if d, ok := intel.NormalizeDomain(names[i]); ok {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: d})
		}
	}
	emit(fnd("Reverse DNS (PTR)", "dns", "", 0.9, map[string]string{"hostnames": strings.Join(names, ", ")}, ents...))
}

// asnJob uses Team Cymru's DNS-based IP→ASN mapping (no HTTP, no key).
func asnJob(ctx context.Context, _ *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	zone := "origin.asn.cymru.com"
	if a.Is6() {
		zone = "origin6.asn.cymru.com"
	}
	lctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	txt, err := net.DefaultResolver.LookupTXT(lctx, intel.ReverseDNSName(a)+"."+zone)
	if err != nil || len(txt) == 0 {
		return
	}
	f := strings.Split(txt[0], "|")
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	if len(f) < 3 {
		return
	}
	asn := strings.Fields(f[0])[0]
	d := map[string]string{"ASN": "AS" + asn, "prefix": f[1], "country": f[2]}
	if len(f) >= 4 {
		util.Put(d, "registry", f[3])
	}
	if len(f) >= 5 {
		util.Put(d, "allocated", f[4])
	}
	if nt, err := net.DefaultResolver.LookupTXT(lctx, "AS"+asn+".asn.cymru.com"); err == nil && len(nt) > 0 {
		if p := strings.Split(nt[0], "|"); len(p) >= 5 {
			util.Put(d, "AS name", strings.TrimSpace(p[4]))
		}
	}
	emit(fnd("ASN (Team Cymru)", "network", "https://bgp.he.net/AS"+asn, 0.95, d))
}

func rdapJob(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	n, err := rdap.LookupIP(ctx, c, a.String())
	if err != nil {
		if ctx.Err() == nil {
			emit(errFinding("IP registration (RDAP)", "whois", err))
		}
		return
	}
	d := map[string]string{}
	util.Put(d, "network name", n.Name)
	util.Put(d, "handle", n.Handle)
	util.Put(d, "type", n.Type)
	util.Put(d, "country", n.Country)
	util.Put(d, "range", strings.TrimSpace(n.Start+" – "+n.End))
	util.Put(d, "CIDR", strings.Join(n.CIDRs, ", "))
	util.Put(d, "parent", n.Parent)
	util.Put(d, "registered", n.Created)
	util.Put(d, "last changed", n.Updated)
	util.Put(d, "remarks", n.Remarks)
	var ents []models.Entity
	seen := map[string]bool{}
	for _, ct := range n.Contacts {
		role := strings.Join(ct.Roles, "/")
		label := strings.Join(util.NonEmpty(ct.Name, ct.Org, ct.Email, ct.Phone), " · ")
		if label != "" {
			if old := d[role]; old != "" {
				label = old + " | " + label
			}
			d[role] = label
		}
		if strings.Contains(ct.Email, "@") && !seen[ct.Email] {
			seen[ct.Email] = true
			// abuse/noc mailboxes belong to the network operator, not the subject
			ents = append(ents, models.Entity{Type: models.EntEmail, Value: ct.Email})
		}
	}
	emit(fnd("IP registration (RDAP)", "whois", "https://rdap.org/ip/"+a.String(), 0.9, d, ents...))
}

func getJSON(ctx context.Context, c *httpx.Client, url string, timeout time.Duration, out any) bool {
	resp, err := c.Do(ctx, httpx.Request{URL: url, Timeout: timeout, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil || resp.StatusCode != 200 {
		return false
	}
	return json.Unmarshal(resp.Body, out) == nil
}

func geoJob(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	var r struct {
		Success    bool    `json:"success"`
		Type       string  `json:"type"`
		Continent  string  `json:"continent"`
		Country    string  `json:"country"`
		Region     string  `json:"region"`
		City       string  `json:"city"`
		Postal     string  `json:"postal"`
		Lat        float64 `json:"latitude"`
		Lon        float64 `json:"longitude"`
		Connection struct {
			ASN    int    `json:"asn"`
			Org    string `json:"org"`
			ISP    string `json:"isp"`
			Domain string `json:"domain"`
		} `json:"connection"`
		Timezone struct {
			ID string `json:"id"`
		} `json:"timezone"`
	}
	if !getJSON(ctx, c, "https://ipwho.is/"+a.String(), 15*time.Second, &r) || !r.Success {
		return
	}
	d := map[string]string{}
	util.Put(d, "country", r.Country)
	util.Put(d, "region", r.Region)
	util.Put(d, "city", r.City)
	util.Put(d, "postal", r.Postal)
	util.Put(d, "coordinates", strconv.FormatFloat(r.Lat, 'f', 4, 64)+", "+strconv.FormatFloat(r.Lon, 'f', 4, 64))
	util.Put(d, "timezone", r.Timezone.ID)
	util.Put(d, "organisation", r.Connection.Org)
	util.Put(d, "ISP", r.Connection.ISP)
	util.Put(d, "ISP domain", r.Connection.Domain)
	d["note"] = "IP geolocation is approximate (usually city-level, often the ISP's location)"
	if n := cdnProvider(r.Connection.Org, r.Connection.ISP); n != "" {
		d["cdn"] = n
		d["note"] = "this is a " + n + " edge address (anycast): the place is the provider's, not the owner's, and is not used for the location analysis"
	}
	if n := hostingProvider(r.Connection.Org, r.Connection.ISP, r.Connection.Domain); n != "" && d["cdn"] == "" {
		d["hosting"] = n
		d["note"] = "this address belongs to " + n + " (a hosting / data-centre network): the place is the provider's, not the owner's, and must not be read as where a person lives"
	}
	var ents []models.Entity
	if dom, ok := intel.NormalizeDomain(r.Connection.Domain); ok {
		ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom})
	}
	emit(fnd("Geolocation", "geo", "", 0.6, d, ents...))
}

// internetDBJob reads Shodan's free InternetDB: ports and CVEs that Shodan has
// already observed. We do not touch the target.
func internetDBJob(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	var r struct {
		Ports     []int    `json:"ports"`
		Hostnames []string `json:"hostnames"`
		CPEs      []string `json:"cpes"`
		Tags      []string `json:"tags"`
		Vulns     []string `json:"vulns"`
	}
	if !getJSON(ctx, c, "https://internetdb.shodan.io/"+a.String(), 15*time.Second, &r) {
		return
	}
	if len(r.Ports)+len(r.Hostnames)+len(r.CPEs)+len(r.Tags)+len(r.Vulns) == 0 {
		return
	}
	d := map[string]string{"note": "passively indexed by Shodan InternetDB; not scanned by argus"}
	var ps []string
	for _, p := range r.Ports {
		ps = append(ps, strconv.Itoa(p))
	}
	util.Put(d, "open ports", strings.Join(ps, ", "))
	util.Put(d, "hostnames", strings.Join(r.Hostnames, ", "))
	util.Put(d, "software (CPE)", strings.Join(r.CPEs, ", "))
	util.Put(d, "tags", strings.Join(r.Tags, ", "))
	util.Put(d, "known vulnerabilities", strings.Join(r.Vulns, ", "))
	var ents []models.Entity
	for _, h := range r.Hostnames {
		if dom, ok := intel.NormalizeDomain(h); ok {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom})
		}
	}
	conf := 0.8
	cat := "exposure"
	for _, t := range r.Tags {
		if strings.EqualFold(t, "cdn") && len(r.Vulns) == 0 {
			// a CDN edge shows the provider's ports, not the typed site's: information, not a risk to fix
			cat = "network"
			d["note"] = "CDN edge address: these ports belong to the provider, not to the typed site. Passively indexed by Shodan InternetDB; not scanned by argus"
		}
	}
	emit(fnd("Open ports & CVEs (Shodan InternetDB)", cat, "https://www.shodan.io/host/"+a.String(), conf, d, ents...))
}

func reverseIPJob(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	resp, err := c.Do(ctx, httpx.Request{URL: "https://api.hackertarget.com/reverseiplookup/?q=" + a.String(), Timeout: 25 * time.Second})
	if err != nil || resp.StatusCode != 200 {
		return
	}
	body := strings.TrimSpace(string(resp.Body))
	if body == "" || strings.HasPrefix(body, "error") || strings.Contains(body, "API count exceeded") || strings.HasPrefix(body, "No DNS") {
		return
	}
	var hosts []string
	for _, h := range strings.Fields(body) {
		if strings.Contains(h, ".") && !strings.HasSuffix(h, ".arpa") {
			hosts = append(hosts, strings.ToLower(h))
		}
	}
	if len(hosts) == 0 {
		return
	}
	sort.Strings(hosts)
	shown := hosts
	var ents []models.Entity
	for _, h := range shown[:min(len(shown), 200)] {
		if dom, ok := intel.NormalizeDomain(h); ok {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom})
		}
	}
	emit(fnd("Co-hosted domains (reverse IP)", "network", "", 0.6, map[string]string{
		"count": strconv.Itoa(len(hosts)), "domains": strings.Join(shown, ", "),
		"note": "shared hosting puts unrelated sites on one IP; treat as leads"}, ents...))
}

func bannerJob(ctx context.Context, c *httpx.Client, a netip.Addr, emit func(models.Finding)) {
	host := a.String()
	if cert, err := probe.FetchCert(ctx, host, 443); err == nil {
		d := map[string]string{"subject": cert.Subject, "issuer": cert.Issuer,
			"valid until": cert.NotAfter.Format("2006-01-02")}
		util.Put(d, "names in certificate", strings.Join(cert.SANs, ", "))
		var ents []models.Entity
		if dom, ok := intel.NormalizeDomain(cert.Subject); ok {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: dom, Strong: true})
		}
		emit(fnd("TLS certificate on :443", "tls", "", 0.85, d, ents...))
	}
	if w, err := probe.FetchWeb(ctx, c, host); err == nil {
		d := map[string]string{"status": strconv.Itoa(w.Status), "final URL": w.FinalURL}
		util.Put(d, "title", w.Meta.Title)
		util.Put(d, "server", w.Header.Get("Server"))
		emit(fnd("Web service on the IP", "web", w.FinalURL, 0.8, d))
	}
}

// cdnProvider names the CDN or anycast provider when an address belongs to one (its location and open ports say nothing about the site's owner).
func cdnProvider(names ...string) string {
	for _, n := range names {
		l := strings.ToLower(n)
		for _, p := range [][2]string{{"cloudflare", "Cloudflare"}, {"akamai", "Akamai"}, {"fastly", "Fastly"}, {"cloudfront", "CloudFront"},
			{"incapsula", "Imperva"}, {"imperva", "Imperva"}, {"sucuri", "Sucuri"}, {"stackpath", "StackPath"}, {"cdn77", "CDN77"}, {"bunny", "Bunny"}} {
			if strings.Contains(l, p[0]) {
				return p[1]
			}
		}
	}
	return ""
}

// hostingProvider names a hosting or cloud provider when an address belongs to
// one: the geolocation of such an address is the data centre, not a person.
// A bare "Google" or "Microsoft" is not matched (those can be offices).
func hostingProvider(names ...string) string {
	for _, n := range names {
		l := strings.ToLower(n)
		for _, p := range [][2]string{
			{"amazon", "Amazon AWS"}, {"aws", "Amazon AWS"}, {"google cloud", "Google Cloud"}, {"googleusercontent", "Google Cloud"},
			{"microsoft azure", "Microsoft Azure"}, {"azure", "Microsoft Azure"}, {"digitalocean", "DigitalOcean"}, {"hetzner", "Hetzner"},
			{"ovh", "OVH"}, {"linode", "Linode / Akamai Connected Cloud"}, {"vultr", "Vultr"}, {"choopa", "Vultr"}, {"contabo", "Contabo"},
			{"scaleway", "Scaleway"}, {"oracle cloud", "Oracle Cloud"}, {"alibaba", "Alibaba Cloud"}, {"tencent cloud", "Tencent Cloud"},
			{"leaseweb", "Leaseweb"}, {"godaddy", "GoDaddy"}, {"hostinger", "Hostinger"}, {"namecheap", "Namecheap"},
			{"github", "GitHub"}, {"vercel", "Vercel"}, {"netlify", "Netlify"}, {"heroku", "Heroku"}, {"rackspace", "Rackspace"},
			{"ionos", "IONOS"}, {"hostgator", "HostGator"}, {"bluehost", "Bluehost"}, {"siteground", "SiteGround"},
		} {
			if strings.Contains(l, p[0]) {
				return p[1]
			}
		}
	}
	return ""
}
