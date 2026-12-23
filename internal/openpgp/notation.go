// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package openpgp

import (
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// Signature types this package reads (RFC 4880 5.2.1, RFC 9580 5.2.1).
const (
	sigCertLow   = 0x10 // generic … positive certification of a user ID (0x10-0x13)
	sigCertHigh  = 0x13
	sigDirectKey = 0x1F
	sigCertRevoc = 0x30
	sigKeyRevoc  = 0x20 // key revocation (signs the primary key itself)
)

// Subpacket types.
const (
	subCreated   = 2
	subIssuerID  = 16
	subNotation  = 20
	subIssuerFpr = 33
)

// ProofNotations are the notation names Keyoxide reads identity claims from: the current one and the older one.
var ProofNotations = []string{"proof@ariadne.id", "proof@metacode.biz"}

// sigInfo is what is kept of one signature: who made it, when, and the notations in its hashed area.
type sigInfo struct {
	typ       byte
	created   uint32
	issuerID  string // upper-case hex
	issuerFpr string // upper-case hex
	notes     []Notation
}

// uidSig is one signature and the user ID it follows (-1: the key itself).
type uidSig struct {
	uid int
	s   sigInfo
}

// selfSigs collects the signatures that follow the primary key and its user IDs. Nothing is verified: what they state is
// kept as published, and the caller treats it as a claim.
type selfSigs struct{ raw []uidSig }

func (ss *selfSigs) add(uid int, body []byte) {
	s, ok := parseSig(body)
	if !ok {
		return
	}
	if len(ss.raw) >= 200 { // a key with thousands of signatures (a busy key server copy) gets no more attention than this
		return
	}
	ss.raw = append(ss.raw, uidSig{uid, s})
}

// notations returns the notations of the newest non-revoked self-certification of each user ID, then of the newest
// direct-key signature. Signatures made by another key (third-party certifications a key server kept) are ignored.
func (ss *selfSigs) notations(k *Key) []Notation {
	newest, revoked := map[int]sigInfo{}, map[int]bool{}
	for _, r := range ss.raw {
		if !selfIssued(k, r.s) {
			continue
		}
		if r.s.typ == sigKeyRevoc && r.uid == -1 {
			return nil // the owner revoked the whole key: what it once claimed is no longer claimed
		}
		switch {
		case r.s.typ == sigCertRevoc && r.uid >= 0:
			revoked[r.uid] = true
		case r.s.typ >= sigCertLow && r.s.typ <= sigCertHigh && r.uid >= 0, r.s.typ == sigDirectKey && r.uid == -1:
			if cur, ok := newest[r.uid]; !ok || r.s.created >= cur.created {
				newest[r.uid] = r.s
			}
		}
	}
	var out []Notation
	for i := range k.UserIDs {
		s, ok := newest[i]
		if !ok || revoked[i] {
			continue
		}
		for _, n := range s.notes {
			n.UserID = k.UserIDs[i]
			out = append(out, n)
		}
	}
	if s, ok := newest[-1]; ok {
		out = append(out, s.notes...)
	}
	return out
}

// selfIssued reports whether the signature names the key itself as its issuer (by fingerprint, or by key ID: the low 64 bits
// of a v4 fingerprint, the high 64 bits of a v6 one).
func selfIssued(k *Key, s sigInfo) bool {
	fpr := k.Fingerprint
	switch {
	case fpr == "":
		return false
	case s.issuerFpr != "":
		return s.issuerFpr == fpr
	case s.issuerID != "" && k.Version == 4 && len(fpr) == 40:
		return s.issuerID == fpr[24:]
	case s.issuerID != "" && len(fpr) == 64:
		return s.issuerID == fpr[:16]
	}
	return false
}

// parseSig reads a v4 or v6 signature packet's type, and its subpackets: notations only from the hashed area (anyone can add
// unhashed ones), the issuer from either.
func parseSig(b []byte) (sigInfo, bool) {
	var s sigInfo
	if len(b) < 4 {
		return s, false
	}
	ver := b[0]
	s.typ = b[1]
	p := b[4:]
	var hashed, unhashed []byte
	switch ver {
	case 4:
		n, rest, ok := area(p, 2)
		if !ok {
			return s, false
		}
		hashed = n
		unhashed, _, _ = area(rest, 2)
	case 6:
		n, rest, ok := area(p, 4)
		if !ok {
			return s, false
		}
		hashed = n
		unhashed, _, _ = area(rest, 4)
	default:
		return s, false
	}
	readSubpackets(hashed, &s, true)
	readSubpackets(unhashed, &s, false)
	return s, true
}

// area splits a length-prefixed subpacket area (two or four length octets) off the front of b.
func area(b []byte, lenBytes int) (body, rest []byte, ok bool) {
	if len(b) < lenBytes {
		return nil, nil, false
	}
	var n int
	if lenBytes == 2 {
		n = int(binary.BigEndian.Uint16(b))
	} else {
		n = int(binary.BigEndian.Uint32(b))
	}
	b = b[lenBytes:]
	if n < 0 || n > len(b) {
		return nil, nil, false
	}
	return b[:n], b[n:], true
}

func readSubpackets(b []byte, s *sigInfo, hashed bool) {
	for len(b) > 0 {
		var n, hdr int
		switch l := int(b[0]); {
		case l < 192:
			n, hdr = l, 1
		case l < 255:
			if len(b) < 2 {
				return
			}
			n, hdr = (l-192)<<8+int(b[1])+192, 2
		default:
			if len(b) < 5 {
				return
			}
			n, hdr = int(binary.BigEndian.Uint32(b[1:5])), 5
		}
		if n < 1 || hdr+n > len(b) {
			return
		}
		typ, data := b[hdr]&0x7f, b[hdr+1:hdr+n]
		b = b[hdr+n:]
		switch typ {
		case subCreated:
			if hashed && len(data) == 4 {
				s.created = binary.BigEndian.Uint32(data)
			}
		case subIssuerID:
			if len(data) == 8 {
				s.issuerID = strings.ToUpper(hex.EncodeToString(data))
			}
		case subIssuerFpr:
			if len(data) >= 21 {
				s.issuerFpr = strings.ToUpper(hex.EncodeToString(data[1:]))
			}
		case subNotation:
			if hashed && len(s.notes) < 50 {
				if nt, ok := parseNotation(data); ok {
					s.notes = append(s.notes, nt)
				}
			}
		}
	}
}

// parseNotation reads a notation subpacket: four flag octets, the name and value lengths, the name, the value. Only
// human-readable notations are kept.
func parseNotation(d []byte) (Notation, bool) {
	if len(d) < 8 || d[0]&0x80 == 0 {
		return Notation{}, false
	}
	nl, vl := int(binary.BigEndian.Uint16(d[4:6])), int(binary.BigEndian.Uint16(d[6:8]))
	if 8+nl+vl > len(d) || nl == 0 {
		return Notation{}, false
	}
	return Notation{Name: string(d[8 : 8+nl]), Value: string(d[8+nl : 8+nl+vl])}, true
}

// Proofs returns the identity claims the key holder stated in the key (Keyoxide notations), deduplicated, in key order.
func (k *Key) Proofs() []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range k.Notations {
		isProof := false
		for _, name := range ProofNotations {
			isProof = isProof || strings.EqualFold(n.Name, name)
		}
		v := strings.TrimSpace(n.Value)
		if !isProof || v == "" || seen[v] || len(out) >= 40 {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
