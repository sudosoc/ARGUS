// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package openpgp

import (
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func subpacket(typ byte, data []byte) []byte {
	return append([]byte{byte(len(data) + 1), typ}, data...)
}

func notationSub(name, value string, readable bool) []byte {
	d := []byte{0, 0, 0, 0, 0, 0, 0, 0}
	if readable {
		d[0] = 0x80
	}
	binary.BigEndian.PutUint16(d[4:6], uint16(len(name)))
	binary.BigEndian.PutUint16(d[6:8], uint16(len(value)))
	d = append(d, name...)
	return subpacket(subNotation, append(d, value...))
}

func created(t uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, t)
	return subpacket(subCreated, b)
}

// sigPacket builds a v4 signature packet with the given hashed and unhashed subpackets (no real signature: nothing is verified).
func sigPacket(typ byte, hashed, unhashed []byte) []byte {
	b := []byte{4, typ, 22, 8}
	b = binary.BigEndian.AppendUint16(b, uint16(len(hashed)))
	b = append(b, hashed...)
	b = binary.BigEndian.AppendUint16(b, uint16(len(unhashed)))
	b = append(b, unhashed...)
	b = append(b, 0xAB, 0xCD) // hash prefix; the signature MPIs are left out
	return packet(2, b)
}

func keyBody() []byte { return []byte{4, 0x5E, 0x0B, 0xE1, 0x00, 22, 0, 0} }

func fprOf(t *testing.T) []byte {
	k, err := Parse(packet(6, keyBody()))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := hex.DecodeString(k.Fingerprint)
	return b
}

func TestNotationsFromSelfCertificationsOnly(t *testing.T) {
	fpr := fprOf(t)
	self := subpacket(subIssuerFpr, append([]byte{4}, fpr...))
	other := subpacket(subIssuerFpr, append([]byte{4}, make([]byte, 20)...))
	var k []byte
	k = append(k, packet(6, keyBody())...)
	k = append(k, packet(13, []byte("Jane <jane@example.org>"))...)
	// an older self-certification, superseded by the newer one below
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://old.example/@jane", true)...), self)...)
	k = append(k, sigPacket(0x13, append(append(created(200), notationSub("proof@ariadne.id", "https://fosstodon.org/@jane", true)...), notationSub("proof@metacode.biz", "dns:jane.example?type=TXT", true)...), self)...)
	// a third party's certification and an unhashed notation are not the key holder's statements
	k = append(k, sigPacket(0x10, append(created(300), notationSub("proof@ariadne.id", "https://evil.example/@x", true)...), other)...)
	k = append(k, sigPacket(0x13, created(150), append(self, notationSub("proof@ariadne.id", "https://unhashed.example/@x", true)...))...)
	// a binary notation is not a claim
	k = append(k, packet(13, []byte("Jane Work <jane@work.example>"))...)
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://bin.example/@x", false)...), self)...)
	// a revoked user ID's claims no longer stand
	k = append(k, packet(13, []byte("Old <old@example.org>"))...)
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://revoked.example/@x", true)...), self)...)
	k = append(k, sigPacket(0x30, created(120), self)...)
	// a subkey's binding signature is not about the user IDs
	k = append(k, packet(14, keyBody())...)
	k = append(k, sigPacket(0x18, append(created(400), notationSub("proof@ariadne.id", "https://subkey.example/@x", true)...), self)...)

	key, err := Parse(k)
	if err != nil {
		t.Fatal(err)
	}
	got := key.Proofs()
	want := []string{"https://fosstodon.org/@jane", "dns:jane.example?type=TXT"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("proofs = %q, want %q", got, want)
	}
	if key.Notations[0].UserID != "Jane <jane@example.org>" {
		t.Errorf("a notation names the user ID it certifies: %+v", key.Notations[0])
	}
}

func TestIssuerByKeyIDAndDirectKeySignature(t *testing.T) {
	fpr := fprOf(t)
	keyID := subpacket(subIssuerID, fpr[12:])
	var k []byte
	k = append(k, packet(6, keyBody())...)
	k = append(k, sigPacket(0x1F, append(created(10), notationSub("proof@ariadne.id", "https://lobste.rs/u/jane", true)...), keyID)...)
	k = append(k, packet(13, []byte("jane@example.org"))...)
	key, err := Parse(k)
	if err != nil {
		t.Fatal(err)
	}
	if p := key.Proofs(); len(p) != 1 || p[0] != "https://lobste.rs/u/jane" {
		t.Errorf("a direct-key signature by key ID: %q", p)
	}
}

func TestV6FingerprintAndBrokenSignatures(t *testing.T) {
	body := []byte{6, 0, 0, 0, 1, 27, 0, 0, 0, 32}
	body = append(body, make([]byte, 32)...)
	k, err := Parse(packet(6, body))
	if err != nil || len(k.Fingerprint) != 64 {
		t.Fatalf("v6 fingerprint: %v %+v", err, k)
	}
	// truncated or unknown signatures are skipped, never a reason to fail
	var raw []byte
	raw = append(raw, packet(6, keyBody())...)
	raw = append(raw, packet(13, []byte("x@example.org"))...)
	raw = append(raw, packet(2, []byte{4, 0x13, 22, 8, 0xFF, 0xFF})...)
	raw = append(raw, packet(2, []byte{3, 0x13})...)
	if key, err := Parse(raw); err != nil || len(key.Proofs()) != 0 {
		t.Errorf("broken signatures: %v %+v", err, key)
	}
}

// A key server answer holding two keys must still give the first key's notations (Parse used to return before reading them).
func TestNotationsKeptWhenASecondPrimaryKeyFollows(t *testing.T) {
	fpr := fprOf(t)
	self := subpacket(subIssuerFpr, append([]byte{4}, fpr...))
	var k []byte
	k = append(k, packet(6, keyBody())...)
	k = append(k, packet(13, []byte("Jane <jane@example.org>"))...)
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://fosstodon.org/@jane", true)...), self)...)
	k = append(k, packet(6, []byte{4, 0x5E, 0x0B, 0xE1, 0x01, 22, 0, 0})...) // a second, different primary key
	k = append(k, packet(13, []byte("Other <other@example.org>"))...)
	key, err := Parse(k)
	if err != nil {
		t.Fatal(err)
	}
	if p := key.Proofs(); len(p) != 1 || p[0] != "https://fosstodon.org/@jane" {
		t.Errorf("first key's proofs lost: %q", p)
	}
}

// A revoked key's claims no longer stand, whatever its self-certifications say.
func TestRevokedKeyHasNoProofs(t *testing.T) {
	fpr := fprOf(t)
	self := subpacket(subIssuerFpr, append([]byte{4}, fpr...))
	var k []byte
	k = append(k, packet(6, keyBody())...)
	k = append(k, sigPacket(0x20, created(500), self)...)
	k = append(k, packet(13, []byte("Jane <jane@example.org>"))...)
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://fosstodon.org/@jane", true)...), self)...)
	key, err := Parse(k)
	if err != nil {
		t.Fatal(err)
	}
	if p := key.Proofs(); len(p) != 0 {
		t.Errorf("a revoked key still claims: %q", p)
	}
	// a revocation made by another key proves nothing
	other := subpacket(subIssuerFpr, append([]byte{4}, make([]byte, 20)...))
	k = nil
	k = append(k, packet(6, keyBody())...)
	k = append(k, sigPacket(0x20, created(500), other)...)
	k = append(k, packet(13, []byte("Jane <jane@example.org>"))...)
	k = append(k, sigPacket(0x13, append(created(100), notationSub("proof@ariadne.id", "https://fosstodon.org/@jane", true)...), self)...)
	key, _ = Parse(k)
	if p := key.Proofs(); len(p) != 1 {
		t.Errorf("a foreign revocation must be ignored: %q", p)
	}
}
