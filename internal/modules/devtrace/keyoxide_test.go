// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package devtrace

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/keyoxide"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/openpgp"
)

// A Keyoxide claim in one of the account's own GPG keys is checked: the claimed account shows the key back, so the proof is
// owner-stated and its account record carries the key.
func TestGPGKeyKeyoxideClaims(t *testing.T) {
	pkt := func(tag byte, b []byte) []byte { return append([]byte{0xC0 | tag, byte(len(b))}, b...) }
	body := []byte{4, 0x5E, 0x0B, 0xE1, 0x00, 22, 0, 0}
	k, _ := openpgp.Parse(pkt(6, body))
	fpr, _ := hex.DecodeString(k.Fingerprint)
	claim, name := "https://news.ycombinator.com/user?id=seif", "proof@ariadne.id"
	note := []byte{0x80, 0, 0, 0}
	note = binary.BigEndian.AppendUint16(note, uint16(len(name)))
	note = binary.BigEndian.AppendUint16(note, uint16(len(claim)))
	note = append(append(note, name...), claim...)
	hashed := append([]byte{byte(len(note) + 1), 20}, note...)
	unhashed := append([]byte{22, 33, 4}, fpr...)
	sig := binary.BigEndian.AppendUint16([]byte{4, 0x13, 22, 8}, uint16(len(hashed)))
	sig = append(sig, hashed...)
	sig = binary.BigEndian.AppendUint16(sig, uint16(len(unhashed)))
	sig = append(sig, unhashed...)
	raw := append(append(pkt(6, body), pkt(13, []byte("Seif <s@example.org>"))...), pkt(2, sig)...)
	armored := "-----BEGIN PGP PUBLIC KEY BLOCK-----\n\n" + base64.StdEncoding.EncodeToString(raw) + "\n-----END PGP PUBLIC KEY BLOCK-----\n"
	keysJSON, _ := json.Marshal([]map[string]any{{"key_id": "X", "raw_key": armored, "emails": []any{}}})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/seif/gpg_keys":
			_, _ = w.Write(keysJSON)
		case "/hacker-news.firebaseio.com/v0/user/seif.json":
			_, _ = w.Write([]byte(`{"id":"seif","about":"` + keyoxide.Token(k.Fingerprint) + `"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	defer func() { apiBase = "https://api.github.com" }()
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	old := keyoxide.Rewrite
	keyoxide.Rewrite = func(raw string) string { u, _ := url.Parse(raw); return srv.URL + "/" + u.Host + u.EscapedPath() }
	defer func() { keyoxide.Rewrite = old }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	gpgKeys(context.Background(), c, "seif", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || !strings.HasPrefix(got[0].Source, "Keyoxide claim: Hacker News") || got[0].Details["proof"] != keyoxide.Verified {
		t.Fatalf("%+v", got)
	}
	if got[0].Record == nil || got[0].Record.IDs[keyoxide.IDKind] != k.Fingerprint || !got[0].Entities[0].Strong {
		t.Errorf("%+v", got[0])
	}
}
