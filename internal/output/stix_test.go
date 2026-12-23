// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

func stixSample() *models.Report {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return &models.Report{
		Tool: "argus", Version: "t", StartedAt: t0, FinishedAt: t0.Add(time.Minute),
		Target: models.Target{FullName: "Jane Roe", Username: "jroe", Email: "jane@example.com"},
		Entities: []models.Entity{{Type: models.EntEmail, Value: "jane@example.com", Strong: true}, {Type: models.EntDomain, Value: "Example.com"},
			{Type: models.EntIP, Value: "2001:db8::1"}, {Type: models.EntIP, Value: "192.0.2.7"}, {Type: models.EntUsername, Value: "jroe"}},
		Findings: []models.Finding{{Module: "profiles", Source: "GitHub", URL: "https://github.com/jroe", Status: models.StatusFound, Confidence: 0.9, EvidenceIDs: []string{"e1"}}},
		Evidence: []models.Evidence{{ID: "e1", URL: "https://api.github.com/users/jroe", FetchedAt: t0, Status: 200, Access: "ok", SHA256: strings.Repeat("ab", 32)}},
		Accounts: []models.Account{
			{Key: "github:jroe", Platform: "GitHub", Handle: "jroe", URL: "https://github.com/jroe", Name: "Jane Roe"},
			{Key: "gitlab:jroe", Platform: "GitLab", Handle: "jroe", URL: "https://gitlab.com/jroe"}},
		Correlations: []models.Correlation{{A: "github:jroe", B: "gitlab:jroe", Score: 0.72, Verdict: "likely", Caveat: "Similarity is not proof of identity.",
			Signals: []models.CorrSignal{{Kind: "cross-reference", Weight: 0.95, Source: "e1", Reason: "the GitHub bio links to the GitLab page"}}}},
		Identities: []models.Identity{{ID: 7, Label: "Jane Roe", Score: 0.88, Primary: true, Bio: "Writes code.",
			Emails:   []models.Fact{{Value: "jane@example.com", Confirmed: true}},
			Accounts: []models.AccountSummary{{Platform: "GitHub", Handle: "jroe"}, {Platform: "Mastodon", Handle: "jane@social.example"}}}},
	}
}

var (
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[45][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	tsRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)
)

var scoTypes = map[string]bool{"email-addr": true, "domain-name": true, "ipv4-addr": true, "ipv6-addr": true, "url": true, "user-account": true}

// validateSTIX checks a bundle against the parts of STIX 2.1 this writer relies on (see the comment in stix.go: written from memory
// of the specification, not checked against the published text).
func validateSTIX(t *testing.T, data []byte) map[string]map[string]any {
	t.Helper()
	var b struct {
		Type    string           `json:"type"`
		ID      string           `json:"id"`
		Spec    string           `json:"spec_version"`
		Objects []map[string]any `json:"objects"`
	}
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.Type != "bundle" || b.Spec != "" || !strings.HasPrefix(b.ID, "bundle--") || !uuidRe.MatchString(strings.TrimPrefix(b.ID, "bundle--")) {
		t.Fatalf("bad bundle header %q %q %q", b.Type, b.ID, b.Spec)
	}
	byID := map[string]map[string]any{}
	for _, o := range b.Objects {
		id, _ := o["id"].(string)
		typ, _ := o["type"].(string)
		if typ == "" || !strings.HasPrefix(id, typ+"--") || !uuidRe.MatchString(strings.TrimPrefix(id, typ+"--")) {
			t.Fatalf("bad id %q for type %q", id, typ)
		}
		if byID[id] != nil {
			t.Fatalf("duplicate id %s", id)
		}
		byID[id] = o
		if o["spec_version"] != "2.1" {
			t.Fatalf("%s: spec_version", id)
		}
	}
	str := func(o map[string]any, k string) string {
		s, _ := o[k].(string)
		return s
	}
	ref := func(id, k, v string) {
		if _, ok := byID[v]; !ok {
			t.Fatalf("%s: %s %q does not resolve inside the bundle", id, k, v)
		}
	}
	for id, o := range byID {
		typ := str(o, "type")
		if !scoTypes[typ] {
			for _, k := range []string{"created", "modified"} {
				if !tsRe.MatchString(str(o, k)) {
					t.Fatalf("%s: %s=%q", id, k, o[k])
				}
			}
			if str(o, "modified") < str(o, "created") {
				t.Fatalf("%s: modified before created", id)
			}
			if c, ok := o["confidence"]; ok {
				f, isNum := c.(float64)
				if !isNum || f != float64(int(f)) || f < 0 || f > 100 {
					t.Fatalf("%s: confidence %v", id, c)
				}
			}
			if v := str(o, "created_by_ref"); v != "" {
				ref(id, "created_by_ref", v)
			}
		}
		switch typ {
		case "identity":
			if str(o, "name") == "" {
				t.Fatalf("%s: name", id)
			}
		case "relationship":
			for _, k := range []string{"relationship_type", "source_ref", "target_ref"} {
				if str(o, k) == "" {
					t.Fatalf("%s: %s missing", id, k)
				}
			}
			ref(id, "source_ref", str(o, "source_ref"))
			ref(id, "target_ref", str(o, "target_ref"))
		case "report", "note":
			refs, _ := o["object_refs"].([]any)
			if len(refs) == 0 {
				t.Fatalf("%s: object_refs", id)
			}
			for _, v := range refs {
				ref(id, "object_refs", v.(string))
			}
			if typ == "report" && (str(o, "name") == "" || !tsRe.MatchString(str(o, "published"))) {
				t.Fatalf("%s: report name/published", id)
			}
			if typ == "note" && str(o, "content") == "" {
				t.Fatalf("%s: content", id)
			}
			for _, x := range func() []any { l, _ := o["external_references"].([]any); return l }() {
				m := x.(map[string]any)
				if str(m, "source_name") == "" {
					t.Fatalf("%s: external reference without source_name", id)
				}
				if h, ok := m["hashes"].(map[string]any); ok {
					if v, _ := h["SHA-256"].(string); len(v) != 64 {
						t.Fatalf("%s: bad hash %v", id, h)
					}
				}
			}
		case "user-account":
			if str(o, "account_login") == "" {
				t.Fatalf("%s: account_login", id)
			}
			if str(o, "account_type") != "" && str(o, "user_id") == "" {
				t.Fatalf("%s: account_type without user_id", id)
			}
			c := map[string]string{"account_login": str(o, "account_login")}
			if at := str(o, "account_type"); at != "" {
				c["account_type"], c["user_id"] = at, str(o, "user_id")
			}
			if want := scoID("user-account", c); want != id {
				t.Fatalf("user-account id %s is not the UUIDv5 of its contributing properties (%s)", id, want)
			}
		default:
			if scoTypes[typ] {
				if str(o, "value") == "" {
					t.Fatalf("%s: value", id)
				}
				if want := scoID(typ, map[string]string{"value": str(o, "value")}); want != id {
					t.Fatalf("%s: id is not the UUIDv5 of its value (%s)", id, want)
				}
			} else if typ != "report" {
				t.Fatalf("unexpected type %s", typ)
			}
		}
	}
	return byID
}

func TestSTIXKnownVector(t *testing.T) {
	// RFC 4122 appendix B gives UUIDv5 for the DNS namespace and "www.example.com"; any correct v5 implementation gives this value.
	if got := uuidV5("6ba7b810-9dad-11d1-80b4-00c04fd430c8", "www.example.com"); got != "2ed6657d-e927-568b-95e1-2665a8aea6a2" {
		t.Fatalf("uuidV5 = %s", got)
	}
}

func TestSTIXValid(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSTIX(&buf, stixSample()); err != nil {
		t.Fatal(err)
	}
	objs := validateSTIX(t, buf.Bytes())
	count := map[string]int{}
	for _, o := range objs {
		count[o["type"].(string)]++
	}
	for typ, min := range map[string]int{"report": 1, "relationship": 5, "note": 1, "identity": 2, "user-account": 3, "email-addr": 1, "domain-name": 1, "ipv4-addr": 1, "ipv6-addr": 1, "url": 2} {
		if count[typ] < min {
			t.Errorf("%s: %d objects, want >= %d (%v)", typ, count[typ], min, count)
		}
	}
	// The domain was typed with a capital: the SCO value is normalised so ids merge with other tools.
	for _, o := range objs {
		if o["type"] == "domain-name" && o["value"] != "example.com" {
			t.Fatalf("domain %v", o["value"])
		}
	}
	// A candidate person is linked by "related-to", never by an identity claim.
	if !strings.Contains(buf.String(), "not proof") || strings.Contains(buf.String(), `"same-as"`) {
		t.Fatal("caveat missing or identity claimed")
	}
	if !strings.Contains(buf.String(), `"SHA-256": "`+strings.Repeat("ab", 32)) {
		t.Fatal("evidence hash not carried")
	}
}

func TestSTIXDeterministic(t *testing.T) {
	var a, b bytes.Buffer
	writeSTIX(&a, stixSample())
	time.Sleep(1100 * time.Millisecond) // a different wall clock must not change anything
	r := stixSample()
	r.Entities[0], r.Entities[2] = r.Entities[2], r.Entities[0] // nor the order the input came in
	writeSTIX(&b, r)
	if a.String() != b.String() {
		t.Fatal("two exports of the same case differ")
	}
	r2 := stixSample()
	r2.Identities[0].ID = 99 // the per-run index of a person is not part of the id
	var c bytes.Buffer
	writeSTIX(&c, r2)
	if a.String() != c.String() {
		t.Fatal("ids depend on the per-run person index")
	}
}

func TestSTIXWithholdsProtected(t *testing.T) {
	r := stixSample()
	r.Identities[0].Bio = "Proud Muslim engineer"
	var buf bytes.Buffer
	writeSTIX(&buf, r)
	if strings.Contains(buf.String(), "Muslim") {
		t.Fatal("protected topic exported")
	}
	validateSTIX(t, buf.Bytes())
}

func TestSTIXEmptyReport(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSTIX(&buf, &models.Report{}); err != nil {
		t.Fatal(err)
	}
	validateSTIX(t, buf.Bytes())
	_ = fmt.Sprint()
}
