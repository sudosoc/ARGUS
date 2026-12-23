// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

// mockWeb serves each host's pages from a map host -> path -> body, and returns the closure siteBase should use.
func mockWeb(t *testing.T, sites map[string]map[string]string) {
	t.Helper()
	media.AllowPrivateHostsForTests(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimPrefix(r.URL.Path, "/")
		host, rest, _ := strings.Cut(host, "/")
		body, ok := sites[host][rest]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	old := siteBase
	siteBase = func(h string) string { return srv.URL + "/" + h }
	t.Cleanup(func() { siteBase = old; srv.Close(); media.AllowPrivateHostsForTests(false) })
}

func ht(t *testing.T, body string, hits *[]string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.Query().Get("q"))
		_, _ = w.Write([]byte(body))
	}))
	old := hackerTargetBase
	hackerTargetBase = srv.URL
	t.Cleanup(func() { hackerTargetBase = old; srv.Close() })
}

func linksOf(t *testing.T, fs []models.Finding) []models.InfraLink {
	t.Helper()
	var out []models.InfraLink
	for _, f := range fs {
		if raw := f.Details[models.DetailInfraLinks]; raw != "" {
			var l []models.InfraLink
			if err := json.Unmarshal([]byte(raw), &l); err != nil {
				t.Fatal(err)
			}
			out = append(out, l...)
		}
	}
	return out
}

func TestTrackersTwoWayOneWayAndStoplist(t *testing.T) {
	mockWeb(t, map[string]map[string]string{
		"ex.test":     {"": `<script>ga('create','UA-111111-1')</script>`, "ads.txt": "google.com, pub-1234567890123456, DIRECT, f08c47fec0942fa0\n"},
		"sister.test": {"": `<script>ga('create','UA-111111-3')</script>`},
		"other.test":  {"": `<html>nothing here</html>`},
	})
	var asked []string
	ht(t, "sister.test,192.0.2.1\nother.test\nwww.ex.test\nfoo.cloudfront.net\nnot a host\n", &asked)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	trackersJob(context.Background(), c, "ex.test", collect(&got))
	ls := linksOf(t, got)
	by := map[string]models.InfraLink{}
	for _, l := range ls {
		by[l.B+"|"+l.Kind] = l
	}
	s := by["sister.test|google-analytics"]
	if !s.TwoWay || s.Weight != 0.5 || s.A != "ex.test" || s.Key != "UA-111111" {
		t.Fatalf("two-way link: %+v (all %+v)", s, ls)
	}
	o := by["other.test|google-analytics"]
	if o.TwoWay || o.Weight > models.OneWayCap {
		t.Fatalf("one-way link must be capped: %+v", o)
	}
	for k := range by {
		if strings.Contains(k, "cloudfront") || strings.Contains(k, "www.ex") || strings.HasPrefix(k, "ex.test") {
			t.Errorf("platform or own host became a relation: %s", k)
		}
	}
	if len(asked) == 0 || asked[0] != "pub-1234567890123456" && asked[0] != "UA-111111" {
		t.Errorf("asked %v", asked)
	}
	// the account part of a UA ID is what is looked up, never the typed name
	for _, q := range asked {
		if strings.Contains(q, "ex.test") {
			t.Errorf("the typed domain was sent: %v", asked)
		}
	}
	// only the two-way site becomes a followable lead
	for _, f := range got {
		for _, e := range f.Entities {
			if e.Value == "other.test" || e.Basis == "" {
				t.Errorf("one-way site offered as a lead: %+v", e)
			}
		}
	}
}

func TestTrackersSpreadPenalty(t *testing.T) {
	var hosts []string
	for i := 0; i < 20; i++ {
		hosts = append(hosts, fmt.Sprintf("site%d.test", i))
	}
	mockWeb(t, map[string]map[string]string{"ex.test": {"": `ga('create','UA-222222-1')`}})
	var asked []string
	ht(t, strings.Join(hosts, "\n"), &asked)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	trackersJob(context.Background(), c, "ex.test", collect(&got))
	ls := linksOf(t, got)
	if len(ls) != models.SpreadLimit {
		t.Fatalf("want %d capped links, got %d", models.SpreadLimit, len(ls))
	}
	for _, l := range ls {
		if l.Weight != models.SpreadWeight || l.TwoWay {
			t.Fatalf("spread link must weigh %.1f: %+v", models.SpreadWeight, l)
		}
	}
	for _, f := range got {
		if len(f.Entities) != 0 {
			t.Errorf("shared ID produced a lead: %+v", f.Entities)
		}
	}
}

func TestTrackersQuotaIsAGapNotSilence(t *testing.T) {
	mockWeb(t, map[string]map[string]string{"ex.test": {"": `ga('create','UA-333333-1')`}})
	var asked []string
	ht(t, "API count exceeded - Increase Quota with Membership", &asked)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	trackersJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 || !strings.Contains(got[0].Details["not checked / notes"], "quota") {
		t.Fatalf("quota must be reported: %+v", got)
	}
}

func TestTrackersNothingWithoutIDs(t *testing.T) {
	mockWeb(t, map[string]map[string]string{"ex.test": {"": `<html>no ids</html>`}})
	var asked []string
	ht(t, "x.test", &asked)
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	trackersJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 0 || len(asked) != 0 {
		t.Fatalf("nothing may be sent without an ID: %v %v", got, asked)
	}
}

func tenantServer(t *testing.T, mx string) *[]string {
	t.Helper()
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case strings.HasSuffix(r.URL.Path, "/.well-known/openid-configuration"):
			_, _ = w.Write([]byte(`{"token_endpoint":"https://login.microsoftonline.com/3f2a1b4c-0000-4000-8000-123456789abc/oauth2/token","tenant_region_scope":"EU","cloud_instance_name":"microsoftonline.com"}`))
		case r.URL.Path == "/getuserrealm.srf":
			_, _ = w.Write([]byte(`<RealmInfo Success="true"><State>4</State><UserState>1</UserState><Login>check@ex.test</Login><NameSpaceType>Federated</NameSpaceType><DomainName>ex.test</DomainName><FederationBrandName>Example Group</FederationBrandName><AuthURL>https://sso.ex.test/adfs/ls/</AuthURL></RealmInfo>`))
		case r.URL.Path == "/autodiscover/autodiscover.svc":
			b := make([]byte, 4096)
			n, _ := r.Body.Read(b)
			if !strings.Contains(string(b[:n]), "<Domain>ex.test</Domain>") {
				http.Error(w, "bad", 400)
				return
			}
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><GetFederationInformationResponseMessage><Response><ErrorCode>NoError</ErrorCode><Domains><Domain>ex.test</Domain><Domain>EXAMPLE.onmicrosoft.com</Domain><Domain>example-group.test</Domain><Domain>ex.co.uk</Domain></Domains></Response></GetFederationInformationResponseMessage></s:Body></s:Envelope>`))
		default:
			http.NotFound(w, r)
		}
	}))
	oldL, oldA, oldMX, oldTXT := msLoginBase, msAutodiscover, dnsr.MX, dnsr.TXT
	msLoginBase, msAutodiscover = srv.URL, srv.URL+"/autodiscover/autodiscover.svc"
	dnsr.MX = func(context.Context, string) ([]*net.MX, error) { return []*net.MX{{Host: mx}}, nil }
	dnsr.TXT = func(context.Context, string) ([]string, error) { return nil, nil }
	t.Cleanup(func() { msLoginBase, msAutodiscover, dnsr.MX, dnsr.TXT = oldL, oldA, oldMX, oldTXT; srv.Close() })
	return &reqs
}

func TestTenantMapsDomainsAndGradesThemLikely(t *testing.T) {
	reqs := tenantServer(t, "ex-test.mail.protection.outlook.com.")
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	tenantJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got[0].Details
	if d["tenant ID"] != "3f2a1b4c-0000-4000-8000-123456789abc" || d["directory type"] != "Federated" || d["federation sign-in"] == "" || d["onmicrosoft.com name"] != "example.onmicrosoft.com" {
		t.Fatalf("%+v", d)
	}
	graded := models.GradeInfraLinks(linksOf(t, got))
	if len(graded) != 2 {
		t.Fatalf("own domain and the onmicrosoft name are no relations: %+v", graded)
	}
	for _, l := range graded {
		if l.Kind != "same-tenant" || l.Grade != models.GradeLikely || l.Key != "3f2a1b4c-0000-4000-8000-123456789abc" {
			t.Errorf("%+v", l)
		}
	}
	for _, r := range *reqs {
		if strings.Contains(strings.ToLower(r), "getcredentialtype") || strings.Contains(r, "@") && !strings.Contains(r, "check%40ex.test") && !strings.Contains(r, "check@ex.test") {
			t.Errorf("a user may have been probed: %s", r)
		}
	}
}

func TestTenantSendsNothingForOtherMailProviders(t *testing.T) {
	reqs := tenantServer(t, "aspmx.l.google.com.")
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	tenantJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 0 || len(*reqs) != 0 {
		t.Fatalf("Microsoft was contacted for a non-Microsoft domain: %v %v", got, *reqs)
	}
}

func TestOperatorFacts(t *testing.T) {
	mockWeb(t, map[string]map[string]string{"ex.test": {
		"": `<html><head><link rel="manifest" href="app.webmanifest"><script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":"Organization","name":"Ex","legalName":"Example Trading Ltd","vatID":"GB123456789","sameAs":["https://www.linkedin.com/company/ex"],"founder":{"@type":"Person","name":"Jane Roe"}}]}</script></head>
<body>text &copy; 2024 Example Trading Ltd. Registered in England, company no. 01234567. Bare number 99999999 here.</body></html>`,
		"app.webmanifest":       `{"name":"Ex App","related_applications":[{"platform":"play","id":"com.ex.app","url":"https://play.google.com/store/apps/details?id=com.ex.app"}]}`,
		"crossdomain.xml":       `<cross-domain-policy><allow-access-from domain="*"/><allow-access-from domain="*.partner.test"/><allow-access-from domain="static.cloudfront.net"/><allow-access-from domain="shop.ex.test"/></cross-domain-policy>`,
		"robots.txt":            "Sitemap: https://ex.test/map/sitemap_index.xml\n",
		"map/sitemap_index.xml": `<sitemapindex><sitemap><loc>https://ex.test/map/a.xml</loc></sitemap></sitemapindex>`,
		"map/a.xml":             `<urlset><url><loc>https://blog.ex.test/p1</loc></url><url><loc>https://ex.test/x</loc></url><url><loc>https://other.test/y</loc></url></urlset>`,
	}})
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	operatorJob(context.Background(), c, "ex.test", collect(&got))
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got[0].Details
	if !strings.Contains(d["organisation (structured data)"], "Example Trading Ltd · VAT GB123456789") || strings.Contains(d["organisation (structured data)"], "Jane") {
		t.Errorf("org: %q", d["organisation (structured data)"])
	}
	if d["company number (labelled in the page)"] != "01234567" || d["copyright holder"] != "Example Trading Ltd" {
		t.Errorf("legal footer: %+v", d)
	}
	if !strings.Contains(d["sitemap hosts"], "blog.ex.test (1)") || !strings.Contains(d["sitemap names other hosts"], "other.test") {
		t.Errorf("sitemap: %+v", d)
	}
	kinds := map[string]models.InfraLink{}
	for _, l := range linksOf(t, got) {
		kinds[l.Kind+"|"+l.B] = l
	}
	if _, ok := kinds["app-package|app:play:com.ex.app"]; !ok {
		t.Errorf("app link: %+v", kinds)
	}
	if l, ok := kinds["crossdomain-trust|partner.test"]; !ok || l.Weight != 0.3 {
		t.Errorf("crossdomain: %+v", kinds)
	}
	for k := range kinds {
		if strings.Contains(k, "cloudfront") || strings.Contains(k, "ex.test") && strings.HasPrefix(k, "crossdomain") {
			t.Errorf("platform or own host trusted: %s", k)
		}
	}
	if len(got[0].Entities) != 1 || got[0].Entities[0].Basis == "" || got[0].Entities[0].Type != models.EntOrg {
		t.Errorf("entities: %+v", got[0].Entities)
	}
}
