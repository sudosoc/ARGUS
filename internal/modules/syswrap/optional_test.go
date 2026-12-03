// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// The socialscan sample has the shape of a real run (see optional.go): strings "True"/"False", and success "False" on a failed check.
const socialscanSample = `{"nobody": [
 {"platform":"Instagram","query":"nobody","available":"False","valid":"True","success":"True","message":""},
 {"platform":"Reddit","query":"nobody","available":"True","valid":"True","success":"True","message":""},
 {"platform":"Tumblr","query":"nobody","available":"False","valid":"False","success":"False","message":"ClientConnectorDNSError"}]}`

func TestSocialscanCountsOnlyChecksThatWorked(t *testing.T) {
	fs := parseSocialscan(Inputs{Username: "nobody"}, socialscanSample)
	if len(fs) != 1 {
		t.Fatalf("one finding expected, got %d", len(fs))
	}
	d := fs[0].Details
	if d["taken"] != "Instagram (nobody)" || d["free"] != "Reddit (nobody)" || d["not checked"] != "1" {
		t.Errorf("a failed check must not count as taken: %+v", d)
	}
	if got := parseSocialscan(Inputs{}, `{"x":[{"platform":"A","query":"x","available":"False","success":"False"}]}`); got != nil {
		t.Errorf("only failed checks must give nothing, got %+v", got)
	}
}

func TestGalleryDlErrorBecomesAGap(t *testing.T) {
	out := `[[-1, {"error": "HttpError", "message": " ProxyError: 403 Forbidden"}]]`
	fs := parseGalleryDl(Inputs{Username: "x"}, []string{"-j", "https://imgur.com/user/x"}, out)
	if len(fs) != 1 || fs[0].Status != models.StatusError || !strings.Contains(fs[0].Details["error"], "403") {
		t.Errorf("an error message must be reported as a gap, got %+v", fs)
	}
}

func TestGalleryDlListsFilesWithoutDownloading(t *testing.T) {
	out := `[[2, {"category":"flickr","username":"ann"}], [3, "https://live.example/a.jpg", {"category":"flickr","username":"ann","date":"2025-03-01 10:00:00"}],
 [3, "https://live.example/b.jpg", {"category":"flickr","date":"2026-01-02 09:00:00"}]]`
	fs := parseGalleryDl(Inputs{Username: "ann"}, []string{"https://www.flickr.com/photos/ann"}, out)
	if len(fs) != 1 || fs[0].Details["files listed"] != "2" || fs[0].Details["dates"] != "2025-03-01 → 2026-01-02" {
		t.Errorf("unexpected: %+v", fs)
	}
}

func TestGalleryDlPicturesBecomeImageEntitiesWithACap(t *testing.T) {
	var b strings.Builder
	b.WriteString(`[[2, {"category":"flickr"}]`)
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, `, [3, "https://live.example/%d.jpg?x=1", {"category":"flickr"}]`, i)
	}
	b.WriteString(`, [3, "http://insecure.example/z.jpg", {}], [3, "https://live.example/v.mp4", {}]]`)
	fs := parseGalleryDl(Inputs{Username: "ann"}, []string{"https://www.flickr.com/photos/ann"}, b.String())
	if len(fs) != 1 || len(fs[0].Entities) != galleryPictures || fs[0].Entities[0].Type != models.EntImage {
		t.Fatalf("expected %d capped https picture entities: %+v", galleryPictures, fs)
	}
	for _, e := range fs[0].Entities {
		if strings.HasPrefix(e.Value, "http://") || strings.HasSuffix(e.Value, ".mp4") {
			t.Fatalf("unexpected entity %s", e.Value)
		}
	}
}

func TestYtdlpChannelCard(t *testing.T) {
	out := `{"title":"Ann - Videos","channel":"Ann","channel_id":"UC1","channel_url":"https://www.youtube.com/channel/UC1","channel_follower_count":1200,
 "entries":[{"id":"v1","title":"First","url":"https://www.youtube.com/watch?v=v1"}]}`
	fs := parseYtdlp(Inputs{Username: "ann"}, []string{"https://www.youtube.com/@ann"}, out)
	if len(fs) != 1 || fs[0].Details["subscribers"] != "1200" || !strings.Contains(fs[0].Details["videos"], "First") {
		t.Errorf("unexpected: %+v", fs)
	}
}

func TestDiscoveryParsers(t *testing.T) {
	in := Inputs{Domain: "example.org"}
	if fs := parseDnsx(in, nil, `{"host":"example.org","a":["93.184.216.34"],"mx":["mail.example.org"]}`); len(fs) != 1 || fs[0].Details["A"] != "93.184.216.34" {
		t.Errorf("dnsx: %+v", fs)
	}
	if fs := parseDnsx(in, nil, `{"host":"other.org","a":["1.1.1.1"]}`); fs != nil {
		t.Errorf("dnsx must ignore other hosts: %+v", fs)
	}
	if fs := parseHttpx(in, nil, `{"url":"https://example.org","title":"Home","status_code":200,"webserver":"nginx","tech":["Nginx"],"a":["93.184.216.34"]}`); len(fs) != 1 || fs[0].Details["server"] != "nginx" {
		t.Errorf("httpx: %+v", fs)
	}
	out := "https://example.org/\nhttps://example.org/a.pdf\nhttps://evil.test/x\nhttps://example.org/a.pdf\n"
	fs := parseKatana(in, nil, out)
	if len(fs) != 1 || fs[0].Details["addresses"] != "2" || fs[0].Details["files found"] != "1" {
		t.Errorf("katana must keep this host only, once each: %+v", fs)
	}
}

func TestRobotsClosesAll(t *testing.T) {
	if !robotsClosesAll("User-agent: *\nDisallow: /\n") {
		t.Error("a full disallow for everyone closes the site")
	}
	for _, ok := range []string{"User-agent: *\nDisallow: /admin\n", "User-agent: Googlebot\nDisallow: /\n", "User-agent: *\nDisallow:\n"} {
		if robotsClosesAll(ok) {
			t.Errorf("must not read as closed: %q", ok)
		}
	}
}

func TestOptionalToolsAreSeparate(t *testing.T) {
	def, opt := Split([]string{"whois", "yt-dlp", "socialscan"})
	if len(def) != 1 || len(opt) != 2 {
		t.Errorf("split: %v %v", def, opt)
	}
	s, err := New(Config{Optional: true})
	if err != nil || !s.OptIn() || s.Name() != OptInModule {
		t.Fatalf("the opt-in module must be opt-in and named %s: %v", OptInModule, err)
	}
}

func TestParseAmassTakesNamesUnderTheDomainOnly(t *testing.T) {
	in := Inputs{Domain: "example.org"}
	out := "www.example.org (FQDN) --> a_record --> 93.184.216.34 (IPAddress)\nmail.example.org (FQDN) --> mx_record --> mx.other.net (FQDN)\nexample.org\nevilexample.org (FQDN)\nWWW.example.org\n"
	fs := parseAmass(in, nil, out)
	if len(fs) != 1 || fs[0].Details["count"] != "3" || fs[0].Details["subdomains"] != "example.org, mail.example.org, www.example.org" {
		t.Fatalf("%+v", fs)
	}
	if parseAmass(in, nil, "nothing here\n") != nil {
		t.Fatal("no names must give no finding")
	}
}

func TestParseLinkookKeepsAddressesAndEmailsAsLowConfidenceLeads(t *testing.T) {
	text := "Scanning for username: ann\nFound: https://code.example/ann\n  related https://blog.example/@ann, mail Ann.Lee@Example.org.\nFound: https://code.example/ann\n"
	fs := parseLinkook(Inputs{Username: "ann"}, text)
	if len(fs) != 1 || fs[0].Details["count"] != "2" || fs[0].Details["related e-mails"] != "ann.lee@example.org" || fs[0].Status != models.StatusUncertain || fs[0].Confidence > 0.5 {
		t.Fatalf("%+v", fs)
	}
	if len(fs[0].Entities) != 3 {
		t.Fatalf("entities: %+v", fs[0].Entities)
	}
	if parseLinkook(Inputs{Username: "ann"}, "Finished all scans. Found 0 accounts on 0 sites\n") != nil {
		t.Fatal("no addresses: no finding")
	}
}

func TestParseXtfProfileAndFailure(t *testing.T) {
	in := Inputs{Username: "ann"}
	fs := parseXtf(in, nil, "[router] x\n"+`{"username":"ann","display_name":"Ann","bio":"hi","tweets_count":10,"followers":5,"following":2,"joined":"Mon Jan 01 2018"}`)
	if len(fs) != 1 || fs[0].Details["followers"] != "5" || fs[0].Details["name"] != "Ann" {
		t.Fatalf("%+v", fs)
	}
	fs = parseXtf(in, nil, `{"username":"ann","error":"all backends failed","error_code":"all_backends_failed"}`)
	if len(fs) != 1 || fs[0].Status != models.StatusError || fs[0].Details["error"] == "" {
		t.Fatalf("a failure must be a gap: %+v", fs)
	}
	if parseXtf(in, nil, "garbage") != nil {
		t.Fatal("no JSON: no finding")
	}
}
