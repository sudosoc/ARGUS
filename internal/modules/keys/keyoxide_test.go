// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keys

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/keyoxide"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/openpgp"
)

func pkt(tag byte, b []byte) []byte { return append([]byte{0xC0 | tag, byte(len(b))}, b...) }

func sub(typ byte, data []byte) []byte { return append([]byte{byte(len(data) + 1), typ}, data...) }

// proofKey is a v4 key whose user ID is self-certified with the given Keyoxide claims (the signature itself is not real:
// ARGUS reads what a key states and checks the claims, it does not verify signatures).
func proofKey(t *testing.T, claims ...string) ([]byte, string) {
	t.Helper()
	body := []byte{4, 0x5E, 0x0B, 0xE1, 0x00, 22, 0, 0}
	k, err := openpgp.Parse(pkt(6, body))
	if err != nil {
		t.Fatal(err)
	}
	fpr, _ := hex.DecodeString(k.Fingerprint)
	var hashed []byte
	for _, c := range claims {
		n := "proof@ariadne.id"
		d := []byte{0x80, 0, 0, 0}
		d = binary.BigEndian.AppendUint16(d, uint16(len(n)))
		d = binary.BigEndian.AppendUint16(d, uint16(len(c)))
		hashed = append(hashed, sub(20, append(append(d, n...), c...))...)
	}
	unhashed := sub(33, append([]byte{4}, fpr...))
	sig := []byte{4, 0x13, 22, 8}
	sig = binary.BigEndian.AppendUint16(sig, uint16(len(hashed)))
	sig = append(sig, hashed...)
	sig = binary.BigEndian.AppendUint16(sig, uint16(len(unhashed)))
	sig = append(sig, unhashed...)
	var out []byte
	out = append(out, pkt(6, body)...)
	out = append(out, pkt(13, []byte("Jane Public <jane@example.org>"))...)
	out = append(out, pkt(2, sig)...)
	return out, k.Fingerprint
}

func armor(b []byte) string {
	return "-----BEGIN PGP PUBLIC KEY BLOCK-----\n\n" + base64.StdEncoding.EncodeToString(b) + "\n-----END PGP PUBLIC KEY BLOCK-----\n"
}

// claimServer serves the key, a GitHub gist that shows it back and a fediverse account that does not.
func claimServer(t *testing.T, key []byte, fpr string) (*httpx.Client, string) {
	t.Helper()
	tok := keyoxide.Token(fpr)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/keys.openpgp.org/vks/v1/by-fingerprint/"+fpr):
			_, _ = w.Write([]byte(armor(key)))
		case r.URL.Path == "/api.github.com/gists/g1":
			_, _ = w.Write([]byte(`{"owner":{"login":"jane"},"files":{"openpgp.md":{"content":"` + tok + `"}}}`))
		case r.URL.Path == "/fosstodon.org/@jane":
			_, _ = w.Write([]byte(`{"id":"https://fosstodon.org/users/jane","type":"Person","summary":"no key here"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	media.AllowPrivateHostsForTests(true)
	old := keyoxide.Rewrite
	keyoxide.Rewrite = func(raw string) string {
		u, _ := url.Parse(raw)
		return srv.URL + "/" + u.Host + u.EscapedPath()
	}
	t.Cleanup(func() { keyoxide.Rewrite = old; media.AllowPrivateHostsForTests(false) })
	c, _ := httpx.New(httpx.Options{Retries: 0})
	return c, srv.URL
}

func TestKeyClaimsAreCheckedBothWays(t *testing.T) {
	key, fpr := proofKey(t, "https://gist.github.com/jane/g1", "https://fosstodon.org/@jane")
	c, base := claimServer(t, key, fpr)
	k, ok := fetch(context.Background(), c, base+"/keys.openpgp.org/vks/v1/by-fingerprint/"+fpr)
	if !ok || len(k.Proofs()) != 2 {
		t.Fatalf("%v %+v", ok, k)
	}
	claims := checkProofs(context.Background(), c, k)
	if len(claims) != 2 || claims[0].Status != keyoxide.Verified || claims[1].Status != keyoxide.NotShown {
		t.Fatalf("%+v", claims)
	}
	wkd := holder(lookup{label: "Web Key Directory (direct)"}, k)
	f := keyoxide.Finding(wkd, claims[0])
	if f.Record == nil || f.Record.IDs[keyoxide.IDKind] != fpr || !f.Entities[0].Strong {
		t.Errorf("a key published for the address makes the proof owner-stated: %+v", f)
	}
	ks := holder(lookup{label: "keyserver.ubuntu.com (unverified)", unverified: true}, k)
	if g := keyoxide.Finding(ks, claims[0]); g.Entities[0].Strong {
		t.Errorf("a key anyone could upload is not tied to the address: %+v", g.Entities)
	}
}

func TestEnricherReadsLinkedKeyoxideProfiles(t *testing.T) {
	key, fpr := proofKey(t, "https://gist.github.com/jane/g1")
	c, base := claimServer(t, key, fpr)
	old := vksBase
	vksBase = base + "/keys.openpgp.org"
	defer func() { vksBase = old }()
	rep := &models.Report{Findings: []models.Finding{
		{Module: "profilecard", Source: "Mastodon profile card", Status: models.StatusFound, Details: map[string]string{"links": "https://keyoxide.org/" + strings.ToLower(fpr)}},
		{Module: "profilecard", Source: "Other card", Status: models.StatusFound, Details: map[string]string{"bio": "same key https://keyoxide.org/" + fpr}},
	}}
	refs, where := keyoxideRefs(rep)
	if len(refs) != 1 || where[refs[0]] != "Mastodon profile card" {
		t.Fatalf("%q %v", refs, where)
	}
	var mu sync.Mutex
	var got []models.Finding
	enrichKeyoxide(context.Background(), c, rep, func(f models.Finding) { mu.Lock(); got = append(got, f); mu.Unlock() })
	if len(got) != 2 || got[0].Category != "pgp" || got[1].Details["proof"] != keyoxide.Verified {
		t.Fatalf("%+v", got)
	}
	for _, e := range got[1].Entities {
		if e.Strong {
			t.Errorf("a key linked from a page is not tied to the person searched for: %+v", e)
		}
	}
	if got[1].Record == nil || got[1].Record.IDs[keyoxide.IDKind] != fpr {
		t.Errorf("the accounts it proves are still linked by the key: %+v", got[1].Record)
	}
	// a key the address lookup already read is not read again
	rep.Findings = append(rep.Findings, models.Finding{Module: "keys", Status: models.StatusFound, Details: map[string]string{"fingerprint": fpr}})
	if refs, _ := keyoxideRefs(rep); len(refs) != 0 {
		t.Errorf("already read: %q", refs)
	}
}
