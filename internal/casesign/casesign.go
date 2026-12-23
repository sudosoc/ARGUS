// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package casesign makes a saved case file tamper-evident. Every top-level section of the report JSON is hashed (SHA-256, over the
// bytes as they stand in the file, whitespace removed), the hashes are listed in a manifest and the manifest is signed with an
// Ed25519 key that lives next to the settings store and never leaves the machine. Verification needs no network: it recomputes
// the section hashes and says exactly which section changed.
//
// What a signature proves: this file is unchanged since the holder of that key signed it. It does not prove that the content is
// true, and the public key inside the signature file identifies a key, not a person (pass -pubkey to pin the expected key).
package casesign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Schema names the manifest layout.
const Schema = "argus.manifest/1"

// SigSuffix is appended to a case file's name to give its signature file.
const SigSuffix = ".argus-sig"

// KeyFile is the private key's file name inside the key directory.
const KeyFile = "case-signing.key"

// Mutable sections are edited legitimately after a run (analyst notes, the hypothesis board, undone merges). A change in one is
// reported, but does not fail the verification.
var Mutable = map[string]bool{"notes": true, "hypotheses": true, "identity_splits": true}

// Manifest is what gets signed.
type Manifest struct {
	Schema    string            `json:"schema"`
	Tool      string            `json:"tool,omitempty"`
	Version   string            `json:"version,omitempty"`
	CreatedAt string            `json:"created_at"`
	KeyID     string            `json:"key_id"`
	Sections  map[string]string `json:"sections"` // top-level report field -> SHA-256 of its compacted JSON
	Root      string            `json:"root"`     // SHA-256 over the sorted "name:hash" lines of the sections that are not mutable
	Counts    map[string]int    `json:"counts,omitempty"`
}

// Signature is the content of a .argus-sig file. Manifest holds the exact bytes that were signed.
type Signature struct {
	Schema    string          `json:"schema"`
	Manifest  json.RawMessage `json:"manifest"`
	PublicKey string          `json:"public_key"` // hex Ed25519
	Signature string          `json:"signature"`  // hex, over the manifest bytes
	Note      string          `json:"note"`
}

const sigNote = "Proves the file is unchanged since the holder of this key signed it. It does not prove the content is true, and a key is not a person."

// KeyID is the first 16 hex characters of the SHA-256 of the public key.
func KeyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

// KeyDir returns dir, or the settings directory when dir is empty.
func keyPath(dir string) string { return filepath.Join(dir, KeyFile) }

// LoadOrCreateKey reads the signing key in dir, creating it (0600, never overwritten) when there is none. A file that exists but
// cannot be read as a key is an error: it is never silently replaced, because old signatures would stop verifying under it.
func LoadOrCreateKey(dir string) (ed25519.PrivateKey, error) {
	if dir == "" {
		return nil, errors.New("no settings directory for the signing key (set ARGUS_SETTINGS_DIR)")
	}
	p := keyPath(dir)
	if b, err := os.ReadFile(p); err == nil {
		return parseKey(b)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) { // created by a concurrent run: use that one
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return nil, rerr
			}
			return parseKey(b)
		}
		return nil, err
	}
	_, werr := f.WriteString(hex.EncodeToString(priv.Seed()) + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, werr
	}
	return priv, nil
}

func parseKey(b []byte) (ed25519.PrivateKey, error) {
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("the signing key file is damaged; it was not replaced (move it away yourself if you want a new key; old signatures will then need the old public key)")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// sections splits a report file into its top-level fields, each hashed over compacted bytes so that re-indenting the file is not a change.
func sections(data []byte) (map[string]string, map[string]int, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, fmt.Errorf("not a JSON report: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil, errors.New("the file has no sections")
	}
	hashes := make(map[string]string, len(raw))
	counts := map[string]int{}
	for k, v := range raw {
		var buf bytes.Buffer
		if err := json.Compact(&buf, v); err != nil {
			return nil, nil, err
		}
		h := sha256.Sum256(buf.Bytes())
		hashes[k] = hex.EncodeToString(h[:])
		var arr []json.RawMessage
		if json.Unmarshal(v, &arr) == nil {
			counts[k] = len(arr)
		}
	}
	return hashes, counts, nil
}

func root(sec map[string]string) string {
	var lines []string
	for k, v := range sec {
		if !Mutable[k] {
			lines = append(lines, k+":"+v)
		}
	}
	sort.Strings(lines)
	h := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(h[:])
}

// Sign builds and signs the manifest of a report file's bytes.
func Sign(data []byte, priv ed25519.PrivateKey, now time.Time) (*Signature, error) {
	sec, counts, err := sections(data)
	if err != nil {
		return nil, err
	}
	var meta struct {
		Tool    string `json:"tool"`
		Version string `json:"version"`
	}
	_ = json.Unmarshal(data, &meta)
	pub := priv.Public().(ed25519.PublicKey)
	m := Manifest{Schema: Schema, Tool: meta.Tool, Version: meta.Version, CreatedAt: now.UTC().Format(time.RFC3339), KeyID: KeyID(pub),
		Sections: sec, Root: root(sec), Counts: counts}
	mb, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return &Signature{Schema: Schema, Manifest: mb, PublicKey: hex.EncodeToString(pub), Signature: hex.EncodeToString(ed25519.Sign(priv, mb)), Note: sigNote}, nil
}

// Result is what Verify found.
type Result struct {
	OK        bool     // the signature is genuine and no fixed section changed
	KeyID     string   // the signer's key
	SignedAt  string   // when
	Changed   []string // fixed sections whose hash differs
	Added     []string // sections present now that the manifest does not list
	Removed   []string // sections the manifest lists that are gone
	Mutable   []string // editable sections (notes…) that differ: reported, not a failure
	Problem   string   // why the signature itself is not good (bad signature, wrong key…)
	Sections  int
	Findings  int
	Evidence  int
	Details   map[string][2]string // section -> expected, got (hex)
	Signature *Signature
}

// Verify checks data against sig. When pinned is not empty it must equal the signer's public key (hex).
func Verify(data []byte, sig *Signature, pinned ed25519.PublicKey) *Result {
	res := &Result{Details: map[string][2]string{}, Signature: sig}
	pub, err := hex.DecodeString(sig.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		res.Problem = "the signature file has no valid public key"
		return res
	}
	res.KeyID = KeyID(pub)
	if len(pinned) > 0 && !bytes.Equal(pinned, pub) {
		res.Problem = fmt.Sprintf("signed by key %s, not the key you named", res.KeyID)
		return res
	}
	sb, err := hex.DecodeString(sig.Signature)
	var mc bytes.Buffer // the file may be re-indented; the signed bytes are the compact form
	if err != nil || json.Compact(&mc, sig.Manifest) != nil || !ed25519.Verify(pub, mc.Bytes(), sb) {
		res.Problem = "the signature does not match the manifest (the signature file was edited or is not from this key)"
		return res
	}
	var m Manifest
	if err := json.Unmarshal(sig.Manifest, &m); err != nil || m.Schema != Schema {
		res.Problem = "unknown manifest layout"
		return res
	}
	res.SignedAt = m.CreatedAt
	res.Sections = len(m.Sections)
	res.Findings, res.Evidence = m.Counts["findings"], m.Counts["evidence"]
	cur, _, err := sections(data)
	if err != nil {
		res.Problem = err.Error()
		return res
	}
	for k, want := range m.Sections {
		got, ok := cur[k]
		switch {
		case !ok:
			if Mutable[k] {
				res.Mutable = append(res.Mutable, k)
			} else {
				res.Removed = append(res.Removed, k)
			}
		case got != want:
			res.Details[k] = [2]string{want, got}
			if Mutable[k] {
				res.Mutable = append(res.Mutable, k)
			} else {
				res.Changed = append(res.Changed, k)
			}
		}
	}
	for k := range cur {
		if _, ok := m.Sections[k]; !ok {
			if Mutable[k] {
				res.Mutable = append(res.Mutable, k)
			} else {
				res.Added = append(res.Added, k)
			}
		}
	}
	sort.Strings(res.Changed)
	sort.Strings(res.Added)
	sort.Strings(res.Removed)
	sort.Strings(res.Mutable)
	res.OK = len(res.Changed)+len(res.Added)+len(res.Removed) == 0
	return res
}

// Summary is the one-line (or few-line) text for a result, as the CLI prints it.
func (r *Result) Summary() string {
	if r.Problem != "" {
		return "FAILED: " + r.Problem
	}
	if !r.OK {
		var b strings.Builder
		b.WriteString("FAILED: the file changed since it was signed.\n")
		for _, k := range r.Changed {
			d := r.Details[k]
			fmt.Fprintf(&b, "  section %q changed (expected sha256 %s…, got %s…)\n", k, short(d[0]), short(d[1]))
		}
		for _, k := range r.Added {
			fmt.Fprintf(&b, "  section %q was added after signing\n", k)
		}
		for _, k := range r.Removed {
			fmt.Fprintf(&b, "  section %q was removed after signing\n", k)
		}
		return strings.TrimRight(b.String(), "\n")
	}
	s := fmt.Sprintf("OK: %d sections, %d findings, %d evidence items, signed by key %s on %s", r.Sections, r.Findings, r.Evidence, r.KeyID, r.SignedAt)
	if len(r.Mutable) > 0 {
		s += "\n  edited since signing, by design (analyst work): " + strings.Join(r.Mutable, ", ")
	}
	return s
}

func short(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

// ParsePublicKey reads a public key file: the hex key, or a .argus-sig file (the key inside it).
func ParsePublicKey(b []byte) (ed25519.PublicKey, error) {
	t := strings.TrimSpace(string(b))
	if strings.HasPrefix(t, "{") {
		var s Signature
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, err
		}
		t = s.PublicKey
	}
	pub, err := hex.DecodeString(t)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("not an Ed25519 public key (expected 64 hex characters)")
	}
	return pub, nil
}

// SignFile signs the case file at path and writes path+SigSuffix (0644: it holds only hashes and the public key, never
// anything private). An existing signature file is replaced.
func SignFile(path, keyDir string, now time.Time) (string, *Signature, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	priv, err := LoadOrCreateKey(keyDir)
	if err != nil {
		return "", nil, err
	}
	sig, err := Sign(data, priv, now)
	if err != nil {
		return "", nil, err
	}
	out, err := json.MarshalIndent(sig, "", "  ")
	if err != nil {
		return "", nil, err
	}
	sp := path + SigSuffix
	tmp := sp + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o644); err != nil {
		return "", nil, err
	}
	return sp, sig, os.Rename(tmp, sp)
}

// VerifyFile verifies path against path+SigSuffix.
func VerifyFile(path string, pinned ed25519.PublicKey) (*Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sb, err := os.ReadFile(path + SigSuffix)
	if err != nil {
		return nil, fmt.Errorf("no signature file %s%s (sign the case first with -sign)", filepath.Base(path), SigSuffix)
	}
	var sig Signature
	if err := json.Unmarshal(sb, &sig); err != nil {
		return &Result{Problem: "the signature file is not valid JSON (truncated?)"}, nil
	}
	return Verify(data, &sig, pinned), nil
}
