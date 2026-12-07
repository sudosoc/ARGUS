// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestStoreEncryptedRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update("openai", ptr(true), ptr("sk-secret-1234567890"), ptr("gpt-4o"), nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "settings.enc"))
	if strings.Contains(string(raw), "sk-secret") {
		t.Fatal("key is stored in clear text")
	}
	if fi, _ := os.Stat(filepath.Join(dir, "settings.enc")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", fi.Mode().Perm())
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	k, en := s2.Resolve("openai")
	if k != "sk-secret-1234567890" || !en {
		t.Fatalf("resolve: %q %v", k, en)
	}
	for _, v := range s2.Views() {
		if v.ID == "openai" && (v.KeyHint != "••••7890" || v.KeySource != "stored") {
			t.Fatalf("view: %+v", v)
		}
	}
}

func TestWrongKeyFails(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_SETTINGS_KEY", "one")
	s, _ := Open(dir)
	_ = s.Update("openai", ptr(true), ptr("k"), nil, nil)
	t.Setenv("ARGUS_SETTINGS_KEY", "two")
	if _, err := Open(dir); err == nil {
		t.Fatal("expected a decryption error")
	}
}

func TestEnvFallbackAndClear(t *testing.T) {
	s, _ := Open("")
	s.env = func(k string) string {
		if k == "GOOGLE_API_KEY" {
			return "env-key-abcdef"
		}
		return ""
	}
	if k, _ := s.Resolve("google"); k != "env-key-abcdef" {
		t.Fatalf("env fallback: %q", k)
	}
	_ = s.Update("google", ptr(true), ptr("stored-key-xyz"), nil, nil)
	if k, _ := s.Resolve("google"); k != "stored-key-xyz" {
		t.Fatalf("stored should win: %q", k)
	}
	_ = s.Update("google", nil, ptr(""), nil, nil)
	if k, _ := s.Resolve("google"); k != "env-key-abcdef" {
		t.Fatalf("after clear: %q", k)
	}
	if err := s.Update("google", nil, ptr("a\nb"), nil, nil); err == nil {
		t.Fatal("newline in key accepted")
	}
}

func TestLLMConnectionProviders(t *testing.T) {
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization") + r.Header.Get("x-api-key") + r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		if strings.Contains(gotAuth, "bad") {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key bad-key provided"}}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	if err := testLLM(ctx, "openai", "good", "m", srv.URL); err != nil || gotPath != "/v1/chat/completions" || gotAuth != "Bearer good" {
		t.Fatalf("openai: %v %s %s", err, gotPath, gotAuth)
	}
	if err := testLLM(ctx, "anthropic", "good", "m", srv.URL); err != nil || gotPath != "/v1/messages" || gotAuth != "good" {
		t.Fatalf("anthropic: %v %s %s", err, gotPath, gotAuth)
	}
	if err := testLLM(ctx, "gemini", "good", "gemini-x", srv.URL); err != nil || !strings.HasSuffix(gotPath, ":generateContent") {
		t.Fatalf("gemini: %v %s", err, gotPath)
	}
	if err := testLLM(ctx, "local", "", "llama3", srv.URL); err != nil || gotPath != "/v1/models" {
		t.Fatalf("local: %v %s", err, gotPath)
	}
	err := testLLM(ctx, "openai", "bad-key", "m", srv.URL)
	if err == nil || strings.Contains(err.Error(), "bad-key") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("error should mention 401 and hide the key: %v", err)
	}
	if err := testLLM(ctx, "openai", "", "m", srv.URL); err == nil {
		t.Fatal("empty key accepted")
	}
	if err := testLLM(ctx, "google", "k", "m", srv.URL); err == nil {
		t.Fatal("non-LLM provider accepted")
	}
}

func TestPassphraseFileIsSaltedAndLegacyIsUpgraded(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_SETTINGS_KEY", "a passphrase")

	// a file as older versions wrote it: AES-GCM under a bare SHA-256 of the passphrase
	legacyKey := sha256.Sum256([]byte("a passphrase"))
	plain, _ := json.Marshal(fileData{Entries: map[string]Entry{"openai": {Enabled: true, Key: "sk-legacy-1234"}}})
	enc, err := encrypt(legacyKey[:], plain)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "settings.enc")
	if err := os.WriteFile(path, enc, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatalf("legacy file should still open: %v", err)
	}
	if k, _ := s.Resolve("openai"); k != "sk-legacy-1234" {
		t.Fatalf("legacy content lost: %q", k)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.HasPrefix(raw, v2Magic) {
		t.Fatal("the legacy file was not upgraded to the salted format")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.key")); err == nil {
		t.Fatal("a key file is not needed when a passphrase is given")
	}
	// reopen and save again: still readable, and a second file with the same content has a different salt
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := s2.Resolve("openai"); k != "sk-legacy-1234" {
		t.Fatalf("v2 round trip: %q", k)
	}
	if err := s2.Update("openai", nil, ptr("sk-new-5678"), nil, nil); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	o, _ := Open(other)
	_ = o.Update("openai", ptr(true), ptr("sk-legacy-1234"), nil, nil)
	r1, _ := os.ReadFile(path)
	r2, _ := os.ReadFile(filepath.Join(other, "settings.enc"))
	if bytes.Equal(r1[len(v2Magic):len(v2Magic)+saltLen], r2[len(v2Magic):len(v2Magic)+saltLen]) {
		t.Fatal("two files share a salt")
	}
	t.Setenv("ARGUS_SETTINGS_KEY", "wrong")
	if _, err := Open(dir); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
}

func TestKeyFileIsNeverReplacedAndIsTightened(t *testing.T) {
	t.Setenv("ARGUS_SETTINGS_KEY", "")
	dir := t.TempDir()
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	kp := filepath.Join(dir, "settings.key")
	before, _ := os.ReadFile(kp)
	if err := os.Chmod(kp, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(kp); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", fi.Mode().Perm())
	}
	after, _ := os.ReadFile(kp)
	if !bytes.Equal(before, after) {
		t.Fatal("the key file was replaced")
	}
	// a damaged key file is an error, never silently replaced
	if err := os.WriteFile(kp, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("damaged key accepted")
	}
	if b, _ := os.ReadFile(kp); string(b) != "garbage" {
		t.Fatal("damaged key file was overwritten")
	}
}

func TestUpdateRejectsOversizedFields(t *testing.T) {
	s, _ := Open("")
	if err := s.Update("local", nil, nil, ptr(strings.Repeat("m", 500)), nil); err == nil {
		t.Fatal("long model accepted")
	}
	if err := s.Update("local", nil, nil, nil, ptr("http://x\nHost: y")); err == nil {
		t.Fatal("newline in address accepted")
	}
}
