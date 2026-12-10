// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keyoxide

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

const fpr = "0123456789ABCDEF0123456789ABCDEF01234567"

// serve sends every address this package reads to one local server, as /<host><path>.
func serve(t *testing.T, h http.HandlerFunc) *httpx.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	media.AllowPrivateHostsForTests(true)
	oldR, oldF, oldTTL, oldI := Rewrite, fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	rw := func(raw string) string {
		if strings.HasPrefix(raw, srv.URL) {
			return raw
		}
		u, err := url.Parse(raw)
		if err != nil {
			return raw
		}
		out := srv.URL + "/" + u.Host + u.EscapedPath()
		if u.RawQuery != "" {
			out += "?" + u.RawQuery
		}
		return out
	}
	Rewrite, fetch.Rewrite = rw, rw
	t.Cleanup(func() {
		Rewrite, fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval = oldR, oldF, oldTTL, oldI
		media.AllowPrivateHostsForTests(false)
	})
	c, err := httpx.New(httpx.Options{Retries: 0})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestShows(t *testing.T) {
	tok := Token(fpr)
	for _, c := range []struct {
		text string
		want bool
	}{
		{"my key: OPENPGP4FPR:" + fpr, true},
		{"<p>proof: <a href=\"x\">openpgp4fpr:" + strings.ToLower(fpr) + "</a></p>", true},
		{"fingerprint 0123 4567 89AB CDEF 0123  4567 89AB CDEF 0123 4567", true},
		{"key " + fpr + "FF", false}, // a longer hex string is another value
		{"nothing here", false},
	} {
		if got := Shows(c.text, tok); got != c.want {
			t.Errorf("Shows(%q) = %v", c.text, got)
		}
	}
	if !Shows("see aspe:keyoxide.org:ABCDEFGHIJ", "aspe:keyoxide.org:ABCDEFGHIJ") {
		t.Error("an aspe: proof")
	}
	if !hashed("$argon2id$v=19$m=64,t=512,p=2$abc$def") || hashed("plain text") {
		t.Error("hashed proofs")
	}
}

func TestParse(t *testing.T) {
	for _, c := range []struct{ uri, service, handle, profile, status string }{
		{"https://gist.github.com/jane/abc123", "GitHub", "jane", "https://github.com/jane", ""},
		{"https://gitlab.com/jane/gitlab_proof", "GitLab", "jane", "https://gitlab.com/jane", ""},
		{"https://git.example.org/jane/gitlab_proof", "GitLab", "jane@git.example.org", "https://git.example.org/jane", ""},
		{"https://codeberg.org/jane/gitea_proof", "Codeberg", "jane", "https://codeberg.org/jane", ""},
		{"https://forge.example/jane/forgejo_proof", "Forgejo", "jane@forge.example", "https://forge.example/jane", ""},
		{"https://news.ycombinator.com/user?id=jane", "Hacker News", "jane", "", ""},
		{"https://lobste.rs/u/jane", "Lobsters", "jane", "", ""},
		{"https://dev.to/jane/my-proof-1a2b", "DEV", "jane", "https://dev.to/jane", ""},
		{"https://fosstodon.org/@jane", "Fediverse", "jane@fosstodon.org", "", ""},
		{"https://pixelfed.social/users/jane", "Fediverse", "jane@pixelfed.social", "", ""},
		{"https://jane.example/about", "Web", "", "", ""},
		{"dns:jane.example?type=TXT", "DNS", "", "", ""},
		{"xmpp:jane@jabber.example?omemo-sid-1=x", "XMPP", "", "", Unchecked},
		{"matrix:u/jane:matrix.org?org.keyoxide.r=x", "Matrix", "", "", Unchecked},
		{"https://twitter.com/jane/status/1", "twitter.com", "", "", Unchecked},
		{"ftp://x", "unknown", "", "", Unchecked},
	} {
		cl := Parse(c.uri)
		if cl.Service != c.service || cl.Handle != c.handle || cl.Status != c.status || c.profile != "" && cl.Profile != c.profile {
			t.Errorf("Parse(%s) = %+v", c.uri, cl)
		}
	}
	if Parse("dns:jane.example?type=TXT").Domain != "jane.example" {
		t.Error("dns domain")
	}
}

func TestCheckServices(t *testing.T) {
	tok := Token(fpr)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.github.com/gists/abc":
			_, _ = w.Write([]byte(`{"owner":{"login":"Jane"},"files":{"openpgp.md":{"content":"This is an OpenPGP proof ` + tok + `"}}}`))
		case "/api.github.com/gists/other":
			_, _ = w.Write([]byte(`{"owner":{"login":"mallory"},"files":{"openpgp.md":{"content":"` + tok + `"}}}`))
		case "/gitlab.com/api/v4/projects/jane/gitlab_proof":
			_, _ = w.Write([]byte(`{"description":"[Verifying my OpenPGP key: ` + tok + `]","namespace":{"path":"jane"}}`))
		case "/codeberg.org/api/v1/repos/jane/gitea_proof":
			_, _ = w.Write([]byte(`{"description":"nothing yet","owner":{"login":"jane"}}`))
		case "/hacker-news.firebaseio.com/v0/user/jane.json":
			_, _ = w.Write([]byte(`{"id":"jane","about":"hello &lt;p&gt;` + tok + `"}`))
		case "/lobste.rs/u/jane.json":
			_, _ = w.Write([]byte(`{"username":"jane","about":"$argon2id$v=19$m=64,t=512,p=2$c2FsdA$aGFzaA"}`))
		case "/dev.to/api/articles/jane/proof-1":
			_, _ = w.Write([]byte(`{"body_markdown":"` + tok + `","user":{"username":"jane"}}`))
		case "/fosstodon.org/@jane":
			if !strings.Contains(r.Header.Get("Accept"), "activity+json") {
				t.Error("a fediverse account is read as ActivityPub JSON")
			}
			_, _ = w.Write([]byte(`{"id":"https://fosstodon.org/users/jane","type":"Person","summary":"<p>hi</p>","attachment":[{"type":"PropertyValue","name":"Keyoxide","value":"` + tok + `"}]}`))
		case "/secure.example/@jane":
			w.WriteHeader(401)
		case "/medium.com/@jane":
			_, _ = w.Write([]byte(`<html><body>` + tok + `</body></html>`))
		case "/jane.example/about":
			_, _ = w.Write([]byte(`<html><body>my key is ` + tok + `</body></html>`))
		default:
			w.WriteHeader(404)
		}
	})
	old := LookupTXT
	LookupTXT = func(_ context.Context, name string) ([]string, error) {
		switch name {
		case "jane.example":
			return []string{"v=spf1 -all", tok}, nil
		case "nokey.example":
			return []string{"v=spf1 -all"}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	defer func() { LookupTXT = old }()
	ctx := context.Background()
	for _, cs := range []struct{ uri, status string }{
		{"https://gist.github.com/jane/abc", Verified},
		{"https://gist.github.com/jane/other", NotShown}, // someone else's gist
		{"https://gitlab.com/jane/gitlab_proof", Verified},
		{"https://codeberg.org/jane/gitea_proof", NotShown},
		{"https://news.ycombinator.com/user?id=jane", Verified},
		{"https://lobste.rs/u/jane", Unchecked}, // hashed proof
		{"https://dev.to/jane/proof-1", Verified},
		{"https://fosstodon.org/@jane", Verified},
		{"https://secure.example/@jane", Unchecked}, // signed fetches only
		{"https://medium.com/@jane", Shown},         // not a fediverse server: read as a page
		{"https://jane.example/about", Shown},
		{"https://jane.example/?q=" + tok, Unchecked}, // the address carries the proof itself
		{"https://gone.example/@nobody", NotShown},
		{"dns:jane.example?type=TXT", Verified},
		{"dns:nokey.example?type=TXT", NotShown},
		{"dns:missing.example?type=TXT", NotShown},
		{"xmpp:jane@jabber.example", Unchecked},
	} {
		if cl := Check(ctx, c, cs.uri, tok); cl.Status != cs.status {
			t.Errorf("%s: %s (%s), want %s", cs.uri, cl.Status, cl.How, cs.status)
		}
	}
	got := CheckAll(ctx, c, []string{"https://gist.github.com/jane/abc", "dns:jane.example?type=TXT"}, tok)
	if len(got) != 2 || got[0].Status != Verified || got[1].Status != Verified {
		t.Errorf("CheckAll keeps the order: %+v", got)
	}
}

func TestFindingTrust(t *testing.T) {
	bound := Holder{Kind: "OpenPGP key", ID: fpr, From: "WKD", Bound: true}
	v := Claim{URI: "https://gist.github.com/jane/abc", Service: "GitHub", Platform: "GitHub", Handle: "jane", Profile: "https://github.com/jane", Status: Verified}
	f := Finding(bound, v)
	if f.Status != models.StatusFound || f.Record == nil || f.Record.IDs[IDKind] != fpr || f.Record.Usernames[0] != "github:jane" {
		t.Fatalf("a verified proof is an account record carrying the key: %+v", f)
	}
	strong := 0
	for _, e := range f.Entities {
		if e.Strong && e.Basis != "" {
			strong++
		}
	}
	if strong != 2 {
		t.Errorf("profile and handle are owner-stated leads: %+v", f.Entities)
	}
	loose := Finding(Holder{Kind: "OpenPGP key", ID: fpr, From: "keyserver", Why: "anyone can upload"}, v)
	for _, e := range loose.Entities {
		if e.Strong || e.Basis != "" {
			t.Errorf("a key not tied to the person gives no strong lead: %+v", e)
		}
	}
	if loose.Record == nil || loose.Confidence >= f.Confidence {
		t.Errorf("it still links the accounts the key proves, at a lower confidence: %+v", loose)
	}
	one := Finding(bound, Claim{URI: "https://jane.example/", Service: "Web", Profile: "https://jane.example/", Status: Shown})
	if one.Status != models.StatusUncertain || one.Record != nil || one.Entities[0].Strong {
		t.Errorf("a page that shows the key is a claim, not a proof: %+v", one)
	}
	dns := Finding(bound, Claim{URI: "dns:jane.example", Service: "DNS", Domain: "jane.example", Status: Verified})
	if len(dns.Entities) != 1 || dns.Entities[0].Type != models.EntDomain || !dns.Entities[0].Strong {
		t.Errorf("a verified DNS proof is a strong domain lead: %+v", dns.Entities)
	}
	if !strings.Contains(Summary([]Claim{v}), "(verified)") {
		t.Error("summary")
	}
}

func jws(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + enc([]byte(payload)) + "." + enc([]byte("sig"))
}

func TestSignatureProfile(t *testing.T) {
	const aspe = "aspe:keyoxide.org:ABCDEFGHIJKLMNOP"
	payload := `{"http://ariadne.id/version":0,"http://ariadne.id/type":"profile","http://ariadne.id/name":"Jane","http://ariadne.id/claims":["https://fosstodon.org/@jane","https://fosstodon.org/@jane","dns:jane.example?type=TXT"]}`
	p, err := DecodeProfile(jws(payload))
	if err != nil || p.Name != "Jane" || len(p.Claims) != 2 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := DecodeProfile("a.b"); err == nil {
		t.Error("not a JWS")
	}
	if _, err := DecodeProfile(jws(`{"http://ariadne.id/type":"request"}`)); err == nil {
		t.Error("only profiles")
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keyoxide.org/.well-known/aspe/id/ABCDEFGHIJKLMNOP" {
			_, _ = w.Write([]byte(jws(payload)))
			return
		}
		w.WriteHeader(404)
	})
	got, err := FetchProfile(context.Background(), c, "ASPE:Keyoxide.org:abcdefghijklmnop")
	if err != nil || got.URI != aspe || len(got.Claims) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := FetchProfile(context.Background(), c, "aspe:keyoxide.org:ZZZZZZZZZZ"); err == nil {
		t.Error("a missing profile is an error")
	}
	if _, err := FetchProfile(context.Background(), c, "nope"); err == nil {
		t.Error("not an aspe address")
	}
}

func TestRefs(t *testing.T) {
	s := "keys: https://keyoxide.org/" + strings.ToLower(fpr) + " and https://keyoxide.org/aspe:keyoxide.org:ABCDEFGHIJ, also aspe:keyoxide.org:abcdefghij and https://keyoxide.org/hkp/x"
	got := Refs(s)
	if len(got) != 2 || got[0] != fpr || got[1] != "aspe:keyoxide.org:ABCDEFGHIJ" {
		t.Errorf("Refs = %q", got)
	}
}
