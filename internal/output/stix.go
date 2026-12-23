// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // RFC 4122 UUIDv5 is defined over SHA-1; it is an identifier, not a security control
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// STIX 2.1 writer.
//
// Spec points this file relies on, written from memory of OASIS STIX 2.1 (docs.oasis-open.org/cti/stix/v2.1) because the specification
// could not be fetched when this was written: UNVERIFIED against the published text, and checked only by the self-validator in
// stix_test.go (which encodes the same understanding):
//   - SCO ids are UUIDv5 over the canonical JSON (RFC 8785) of the id-contributing properties, in the namespace
//     00abedb4-aa42-466c-9c01-fed23315a9b7. Contributing properties used here: email-addr/domain-name/ipv4-addr/ipv6-addr/url: value;
//     user-account: account_type, user_id, account_login.
//   - SDOs and SROs carry spec_version, created, modified (RFC 3339, UTC, "Z"); confidence is an integer 0-100.
//   - relationship needs relationship_type, source_ref, target_ref; report needs name, published, object_refs; note needs content, object_refs.
//   - external_references need source_name; hashes use the key "SHA-256".
//   - a bundle has type and id but no spec_version.
// SDO and SRO ids use UUIDv5 under an ARGUS namespace so that a re-run of the same case gives the same ids (the spec lets producers
// choose v4 or v5 for these).

const (
	stixNamespace = "00abedb4-aa42-466c-9c01-fed23315a9b7" // fixed namespace for SCO ids
	argusNS       = "6f1a8b52-3c0d-5d7e-9a41-53a1c0de0a60" // ARGUS's own namespace for SDO/SRO ids (any fixed value will do)
)

func uuidBytes(s string) []byte {
	var b []byte
	for _, c := range strings.ReplaceAll(s, "-", "") {
		var n byte
		switch {
		case c >= '0' && c <= '9':
			n = byte(c - '0')
		case c >= 'a' && c <= 'f':
			n = byte(c-'a') + 10
		}
		b = append(b, n)
	}
	out := make([]byte, 16)
	for i := range out {
		out[i] = b[2*i]<<4 | b[2*i+1]
	}
	return out
}

// uuidV5 is RFC 4122 section 4.3: SHA-1 of namespace bytes followed by the name, with the version and variant bits set.
func uuidV5(ns, name string) string {
	h := sha1.New() //nolint:gosec
	h.Write(uuidBytes(ns))
	h.Write([]byte(name))
	s := h.Sum(nil)[:16]
	s[6] = s[6]&0x0f | 0x50
	s[8] = s[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", s[0:4], s[4:6], s[6:8], s[8:10], s[10:16])
}

// jcs is the canonical JSON of a flat string map: sorted keys, no spaces, no HTML escaping (RFC 8785 for strings).
func jcs(m map[string]string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(m)
	return strings.ReplaceAll(strings.TrimRight(b.String(), "\n"), `\u2028`, "\u2028")
}

// sco returns the deterministic id of a cyber-observable of the given type from its id-contributing properties.
func scoID(typ string, contrib map[string]string) string {
	return typ + "--" + uuidV5(stixNamespace, jcs(contrib))
}

func stixTime(t time.Time) string {
	if t.IsZero() {
		t = time.Unix(0, 0)
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

type stixBuilder struct {
	objs     map[string]map[string]any
	ts       string
	creator  string
	identity map[string]string
}

func (b *stixBuilder) put(o map[string]any) string {
	id := o["id"].(string)
	if _, ok := b.objs[id]; !ok {
		b.objs[id] = o
	}
	return id
}

func (b *stixBuilder) sdo(typ, key string, props map[string]any) string {
	id := typ + "--" + uuidV5(argusNS, typ+"|"+key)
	o := map[string]any{"type": typ, "spec_version": "2.1", "id": id, "created": b.ts, "modified": b.ts}
	if b.creator != "" { // the tool's own identity is created first, with no creator
		o["created_by_ref"] = b.creator
	}
	for k, v := range props {
		o[k] = v
	}
	return b.put(o)
}

func (b *stixBuilder) rel(src, typ, dst, desc string, conf int) string {
	p := map[string]any{"relationship_type": typ, "source_ref": src, "target_ref": dst}
	if desc != "" {
		p["description"] = desc
	}
	if conf >= 0 {
		p["confidence"] = conf
	}
	return b.sdo("relationship", src+"|"+typ+"|"+dst, p)
}

func (b *stixBuilder) observable(typ, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	var stype string
	switch typ {
	case models.EntEmail:
		stype = "email-addr"
	case models.EntDomain:
		stype = "domain-name"
		val = strings.ToLower(val)
	case models.EntIP:
		stype = "ipv4-addr"
		if strings.Contains(val, ":") {
			stype = "ipv6-addr"
		}
	case models.EntURL, models.EntImage:
		stype = "url"
	default:
		return ""
	}
	id := scoID(stype, map[string]string{"value": val})
	return b.put(map[string]any{"type": stype, "spec_version": "2.1", "id": id, "value": val})
}

func (b *stixBuilder) account(platform, handle, display string) string {
	handle = strings.TrimSpace(handle)
	if handle == "" {
		return ""
	}
	contrib := map[string]string{"account_login": handle}
	o := map[string]any{"type": "user-account", "spec_version": "2.1", "account_login": handle}
	if platform != "" {
		pl := strings.ToLower(strings.TrimSpace(platform))
		contrib["account_type"], contrib["user_id"] = pl, handle
		o["account_type"], o["user_id"] = pl, handle
	}
	if display != "" {
		o["display_name"] = display
	}
	o["id"] = scoID("user-account", contrib)
	return b.put(o)
}

func clampPct(f float64) int {
	n := int(f*100 + 0.5)
	return min(max(n, 0), 100)
}

// cloneScrubbed copies a report through JSON and removes anything that touches a protected category, so exports never carry it.
func cloneScrubbed(r *models.Report) *models.Report {
	cp, _ := cloneScrubbedN(r)
	return cp
}

// cloneScrubbedN is cloneScrubbed that also says how many texts were withheld.
func cloneScrubbedN(r *models.Report) (*models.Report, int) {
	raw, err := json.Marshal(r)
	cp := &models.Report{}
	if err != nil || json.Unmarshal(raw, cp) != nil {
		return r, 0
	}
	t := cp.Target
	return cp, sensitive.Scrub(cp, t.FullName, t.Username, t.Alias, t.Email, t.Company, t.Location)
}

// writeSTIX emits a STIX 2.1 bundle: observables with spec ids, a candidate person (identity) per resolved person, relationships
// with confidence, notes carrying the reasons of every account correlation, and one report object that holds everything and lists
// the evidence (address, time, SHA-256). Ids and timestamps depend only on the report, so exporting twice gives identical bytes.
func writeSTIX(w io.Writer, r0 *models.Report) error {
	r := cloneScrubbed(r0)
	when := r.FinishedAt
	if when.IsZero() {
		when = r.StartedAt
	}
	b := &stixBuilder{objs: map[string]map[string]any{}, ts: stixTime(when)}
	b.creator = b.sdo("identity", "tool", map[string]any{"name": "SUDOSOC ARGUS", "identity_class": "system",
		"description": "Public-data OSINT tool. Everything in this bundle was read from public sources without signing in."})

	for _, e := range r.Entities {
		if e.Type == models.EntUsername {
			b.account("", e.Value, "")
			continue
		}
		b.observable(e.Type, e.Value)
	}
	for _, f := range r.Hits() {
		if f.URL != "" {
			b.observable(models.EntURL, f.URL)
		}
	}
	acctID := map[string]string{} // lower-case "platform:handle" -> user-account id
	for _, a := range r.Accounts {
		id := b.account(a.Platform, a.Handle, a.Name)
		if id == "" {
			continue
		}
		acctID[strings.ToLower(a.Key)] = id
		if a.URL != "" {
			if u := b.observable(models.EntURL, a.URL); u != "" {
				b.rel(id, "related-to", u, "profile page of this account", -1)
			}
		}
	}
	const caveat = "Candidate person assembled by ARGUS from public records. Similarity is not proof of identity."
	for _, id := range r.Identities {
		if id.Weak {
			continue
		}
		key := id.Label
		var emails []string
		for _, f := range id.Emails {
			emails = append(emails, strings.ToLower(f.Value))
		}
		sort.Strings(emails)
		key += "|" + strings.Join(emails, ",")
		var handles []string
		for _, s := range id.Accounts {
			handles = append(handles, strings.ToLower(s.Platform+":"+s.Handle))
		}
		sort.Strings(handles)
		key += "|" + strings.Join(handles, ",")
		conf := clampPct(id.Score)
		props := map[string]any{"name": id.Label, "identity_class": "individual", "confidence": conf, "labels": []string{"argus-candidate"}}
		desc := caveat
		if id.Bio != "" {
			desc = id.Bio + "\n\n" + caveat
		}
		props["description"] = desc
		var contact []string
		for _, f := range id.Emails {
			contact = append(contact, "email:"+f.Value)
		}
		for _, f := range id.Phones {
			contact = append(contact, "phone:"+f.Value)
		}
		if len(contact) > 0 {
			props["contact_information"] = strings.Join(contact, "; ")
		}
		pid := b.sdo("identity", "person|"+key, props)
		for _, f := range id.Emails {
			if eid := b.observable(models.EntEmail, f.Value); eid != "" {
				d := "address listed for this candidate"
				if f.Confirmed {
					d += " (confirmed by more than one source)"
				}
				b.rel(pid, "related-to", eid, d, conf)
			}
		}
		for _, s := range id.Accounts {
			aid := acctID[strings.ToLower(s.Platform+":"+s.Handle)]
			if aid == "" {
				aid = b.account(s.Platform, s.Handle, s.Name)
			}
			if aid != "" {
				b.rel(pid, "related-to", aid, "account among this candidate's records; a lead, not proof", conf)
			}
		}
	}
	for _, c := range r.Correlations {
		a, bb := acctID[strings.ToLower(c.A)], acctID[strings.ToLower(c.B)]
		if a == "" || bb == "" || c.Verdict == "weak" {
			continue
		}
		var reasons []string
		for _, s := range c.Signals {
			reasons = append(reasons, fmt.Sprintf("- %s (weight %.2f, %s): %s", s.Kind, s.Weight, s.Source, s.Reason))
		}
		rid := b.rel(a, "related-to", bb, fmt.Sprintf("accounts that may belong to one person (%s, %d%%); similarity is not proof of identity", c.Verdict, clampPct(c.Score)), clampPct(c.Score))
		b.sdo("note", c.A+"|"+c.B, map[string]any{"abstract": "Why ARGUS relates these two accounts", "content": strings.Join(reasons, "\n") + "\n\n" + c.Caveat,
			"authors": []string{"SUDOSOC ARGUS"}, "object_refs": []string{rid, a, bb}})
	}

	var refs []string
	for id := range b.objs {
		refs = append(refs, id)
	}
	sort.Strings(refs)
	var ext []map[string]any
	for _, ev := range r.Evidence {
		if ev.URL == "" {
			continue
		}
		x := map[string]any{"source_name": "argus-evidence " + ev.ID, "url": ev.URL,
			"description": fmt.Sprintf("read %s, status %d, access %s", ev.FetchedAt.UTC().Format(time.RFC3339), ev.Status, ev.Access)}
		if len(ev.SHA256) == 64 {
			x["hashes"] = map[string]string{"SHA-256": strings.ToLower(ev.SHA256)}
		}
		ext = append(ext, x)
	}
	t := r.Target
	name := strings.TrimSpace(t.FullName + " " + t.Username + " " + t.Email + " " + t.Domain)
	rp := map[string]any{"name": "ARGUS case: " + name, "published": b.ts, "report_types": []string{"identity"}, "object_refs": refs,
		"description": "Public-data OSINT case exported by ARGUS " + r.Version + ". Persons are candidates; similarity is not proof of identity."}
	if len(ext) > 0 {
		rp["external_references"] = ext
	}
	b.sdo("report", fmt.Sprintf("%s|%s|%s", name, stixTime(r.StartedAt), r.Tool), rp)

	ids := make([]string, 0, len(b.objs))
	for id := range b.objs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	objs := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		objs = append(objs, b.objs[id])
	}
	bundle := map[string]any{"type": "bundle", "id": "bundle--" + uuidV5(argusNS, "bundle|"+strings.Join(ids, ",")), "objects": objs}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(bundle)
}
