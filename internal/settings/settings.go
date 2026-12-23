// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package settings stores API keys and the LLM choice. Keys live in an
// AES-256-GCM encrypted file under the user's config directory, never in the
// front end, never in reports or cases. Environment variables are also read,
// and win when no key was stored.
//
// The encryption key is a random 32-byte file next to the settings (0600), or
// derived from the passphrase in ARGUS_SETTINGS_KEY when set (scrypt with a
// random salt stored in the file; files written by older versions, which used
// a bare SHA-256 of the passphrase, are still read and are upgraded on open).
// This protects the file from being read by accident (backups, a stray commit,
// a copied directory); it does not protect against someone who can already
// read the key file as the same user.
package settings

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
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
	"sync"

	"golang.org/x/crypto/scrypt"
)

// Provider describes one API the tool can use.
type Provider struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Kind         string `json:"kind"`    // "llm" or "tool"
	EnvVar       string `json:"env_var"` // variable tools receive, and the one read as a fallback
	NeedsKey     bool   `json:"needs_key"`
	DefaultModel string `json:"default_model,omitempty"`
	DefaultBase  string `json:"default_base,omitempty"`
	Help         string `json:"help,omitempty"`
}

// Providers is the fixed list shown on the settings page.
var Providers = []Provider{
	{ID: "anthropic", Label: "Anthropic (Claude)", Kind: "llm", EnvVar: "ANTHROPIC_API_KEY", NeedsKey: true, DefaultModel: "claude-sonnet-5-5", Help: "console.anthropic.com → API keys"},
	{ID: "openai", Label: "OpenAI", Kind: "llm", EnvVar: "OPENAI_API_KEY", NeedsKey: true, DefaultModel: "gpt-4o-mini", Help: "platform.openai.com → API keys"},
	{ID: "gemini", Label: "Google Gemini", Kind: "llm", EnvVar: "GEMINI_API_KEY", NeedsKey: true, DefaultModel: "gemini-1.5-flash", Help: "aistudio.google.com → Get API key"},
	{ID: "local", Label: "Local model (Ollama or any OpenAI-compatible server)", Kind: "llm", EnvVar: "", NeedsKey: false, DefaultModel: "llama3", DefaultBase: "http://127.0.0.1:11434", Help: "no key; give the server address"},
	{ID: "shodan", Label: "Shodan", Kind: "tool", EnvVar: "SHODAN_API_KEY", NeedsKey: true, Help: "account.shodan.io → API key; sends the IP you typed to Shodan"},
	{ID: "censys", Label: "Censys (Search API v2: API-ID:SECRET)", Kind: "tool", EnvVar: "CENSYS_API_KEY", NeedsKey: true, Help: "search.censys.io/account/api → write the key as API-ID:SECRET; sends the IP you typed to Censys"},
	{ID: "securitytrails", Label: "SecurityTrails", Kind: "tool", EnvVar: "SECURITYTRAILS_API_KEY", NeedsKey: true, Help: "securitytrails.com → API; sends the domain you typed"},
	{ID: "virustotal", Label: "VirusTotal", Kind: "tool", EnvVar: "VT_API_KEY", NeedsKey: true, Help: "virustotal.com → profile → API key; sends the domain or IP you typed"},
	{ID: "hunter", Label: "Hunter", Kind: "tool", EnvVar: "HUNTER_API_KEY", NeedsKey: true, Help: "hunter.io → API; sends the domain you typed"},
	{ID: "hibp", Label: "Have I Been Pwned", Kind: "tool", EnvVar: "HIBP_API_KEY", NeedsKey: true, Help: "haveibeenpwned.com/API/Key; sends the e-mail address you typed"},
	{ID: "greynoise", Label: "GreyNoise (full context)", Kind: "tool", EnvVar: "GREYNOISE_API_KEY", NeedsKey: true, Help: "viz.greynoise.io → account; sends the IP you typed"},
	{ID: "companieshouse", Label: "Companies House (UK)", Kind: "tool", EnvVar: "COMPANIES_HOUSE_API_KEY", NeedsKey: true, Help: "developer.company-information.service.gov.uk → a free REST key; sends the company or person name you typed"},
	{ID: "opencorporates", Label: "OpenCorporates", Kind: "tool", EnvVar: "OPENCORPORATES_API_KEY", NeedsKey: true, Help: "opencorporates.com/api_accounts/new; sends the company name you typed"},
	{ID: "google", Label: "Google API key (used by The 3rd Eye)", Kind: "tool", EnvVar: "GOOGLE_API_KEY", NeedsKey: true, Help: "console.cloud.google.com → Credentials"},
}

// ProviderByID looks a provider up.
func ProviderByID(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Entry is what is stored for one provider.
type Entry struct {
	Enabled bool   `json:"enabled"`
	Key     string `json:"key,omitempty"`
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
}

// LLMChoice is the selected provider and exact model name.
type LLMChoice struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type fileData struct {
	Entries map[string]Entry `json:"entries"`
	LLM     LLMChoice        `json:"llm"`
}

// Store reads and writes the encrypted settings file. The zero value is not usable; call Open.
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	pass string // ARGUS_SETTINGS_KEY when it is the source of the key
	salt []byte // scrypt salt of the current file (passphrase mode only)
	data fileData
	env  func(string) string
}

// v2Magic starts a file whose key is derived from a passphrase with scrypt; 16 bytes of salt follow it.
var v2Magic = []byte("ARGUSv2\x00")

const saltLen = 16

func deriveKey(pass string, salt []byte) ([]byte, error) {
	return scrypt.Key([]byte(pass), salt, 1<<15, 8, 1, 32)
}

// DefaultDir is where settings live: $ARGUS_SETTINGS_DIR or <user config dir>/argus.
func DefaultDir() string {
	if d := os.Getenv("ARGUS_SETTINGS_DIR"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "argus")
	}
	return ""
}

// Open loads the store from dir (created 0700). An empty dir gives an in-memory store.
func Open(dir string) (*Store, error) {
	s := &Store{env: os.Getenv, data: fileData{Entries: map[string]Entry{}}}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s.path = filepath.Join(dir, "settings.enc")
	s.pass = os.Getenv("ARGUS_SETTINGS_KEY")
	if s.pass == "" {
		if _, err := os.Stat(s.path); err == nil {
			if _, kerr := os.Stat(filepath.Join(dir, "settings.key")); errors.Is(kerr, os.ErrNotExist) {
				return nil, errors.New("settings.key is missing: restore it, or delete settings.enc to start again")
			}
		}
		key, err := loadKey(dir)
		if err != nil {
			return nil, err
		}
		s.key = key
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.prepareSalt(nil)
	}
	if err != nil {
		return nil, err
	}
	plain, err := s.open(raw)
	if err != nil {
		return nil, errors.New("settings file could not be decrypted (wrong ARGUS_SETTINGS_KEY or a damaged file)")
	}
	if err := json.Unmarshal(plain, &s.data); err != nil {
		return nil, err
	}
	if s.data.Entries == nil {
		s.data.Entries = map[string]Entry{}
	}
	if s.pass != "" && !bytes.HasPrefix(raw, v2Magic) {
		// written by an older version with a bare SHA-256 of the passphrase: upgrade it now
		if err := s.prepareSalt(nil); err != nil {
			return nil, err
		}
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// reload reads settings.enc again, so a change made by another ARGUS server on the same folder is not overwritten by this one's
// older copy. A missing or unreadable file leaves the data as it is. The caller holds s.mu and the folder lock.
func (s *Store) reload() {
	if s.path == "" {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	plain, err := s.open(raw)
	if err != nil {
		return
	}
	var d fileData
	if json.Unmarshal(plain, &d) != nil {
		return
	}
	if d.Entries == nil {
		d.Entries = map[string]Entry{}
	}
	s.data = d
}

// prepareSalt makes the key for passphrase mode, with the given salt or a new random one.
func (s *Store) prepareSalt(salt []byte) error {
	if s.pass == "" {
		return nil
	}
	if salt == nil {
		salt = make([]byte, saltLen)
		if _, err := rand.Read(salt); err != nil {
			return err
		}
	}
	k, err := deriveKey(s.pass, salt)
	if err != nil {
		return err
	}
	s.salt, s.key = salt, k
	return nil
}

// open decrypts a settings file in any of its formats.
func (s *Store) open(raw []byte) ([]byte, error) {
	if s.pass == "" {
		return decrypt(s.key, raw)
	}
	if bytes.HasPrefix(raw, v2Magic) {
		if len(raw) < len(v2Magic)+saltLen {
			return nil, errors.New("short")
		}
		salt := raw[len(v2Magic) : len(v2Magic)+saltLen]
		k, err := deriveKey(s.pass, salt)
		if err != nil {
			return nil, err
		}
		plain, err := decrypt(k, raw[len(v2Magic)+saltLen:])
		if err != nil {
			return nil, err
		}
		s.salt, s.key = append([]byte(nil), salt...), k
		return plain, nil
	}
	sum := sha256.Sum256([]byte(s.pass)) // legacy format
	return decrypt(sum[:], raw)
}

// loadKey reads the random key file, creating it (0600, never over an existing file) on first use.
func loadKey(dir string) ([]byte, error) {
	p := filepath.Join(dir, "settings.key")
	b, err := os.ReadFile(p)
	if err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			_ = os.Chmod(p, 0o600) // a key file that was copied or restored with looser rights is tightened
			return k, nil
		}
		return nil, errors.New("settings.key is damaged")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("settings.key cannot be read: %w", err) // never replace a key that exists but could not be read
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) { // another process created it a moment ago
		return loadKey(dir)
	}
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString(hex.EncodeToString(k)); err != nil {
		f.Close()
		os.Remove(p)
		return nil, err
	}
	if err := f.Close(); err != nil {
		os.Remove(p)
		return nil, err
	}
	return k, nil
}

func encrypt(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return append(nonce, g.Seal(nil, nonce, plain, []byte("argus-settings-v1"))...), nil
}

func decrypt(key, raw []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	if len(raw) < g.NonceSize() {
		return nil, errors.New("short")
	}
	return g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], []byte("argus-settings-v1"))
}

func (s *Store) save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	enc, err := encrypt(s.key, b)
	if err != nil {
		return err
	}
	if s.pass != "" {
		enc = append(append(append([]byte(nil), v2Magic...), s.salt...), enc...)
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(enc)
	if err == nil {
		err = f.Chmod(0o600)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, s.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// Update changes one provider. A nil key leaves the stored key as it is; an empty string clears it.
func (s *Store) Update(id string, enabled *bool, key *string, model, baseURL *string) error {
	p, ok := ProviderByID(id)
	if !ok {
		return errors.New("unknown provider")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock := s.lock()
	defer unlock()
	s.reload()
	prev := s.data.Entries[p.ID]
	hadPrev := false
	if _, ok := s.data.Entries[p.ID]; ok {
		hadPrev = true
	}
	e := prev
	if enabled != nil {
		e.Enabled = *enabled
	}
	if key != nil {
		k := strings.TrimSpace(*key)
		if len(k) > 400 || strings.ContainsAny(k, "\r\n\x00") {
			return errors.New("that does not look like an API key")
		}
		e.Key = k
	}
	if model != nil {
		e.Model = strings.TrimSpace(*model)
		if len(e.Model) > 120 || strings.ContainsAny(e.Model, "\r\n\x00") {
			return errors.New("that does not look like a model name")
		}
	}
	if baseURL != nil {
		e.BaseURL = strings.TrimSpace(*baseURL)
		if len(e.BaseURL) > 300 || strings.ContainsAny(e.BaseURL, "\r\n\x00") {
			return errors.New("that does not look like a server address")
		}
	}
	s.data.Entries[p.ID] = e
	if err := s.save(); err != nil { // a failed save must not leave the new key in use
		if hadPrev {
			s.data.Entries[p.ID] = prev
		} else {
			delete(s.data.Entries, p.ID)
		}
		return err
	}
	return nil
}

// SetLLM records the chosen provider and model.
func (s *Store) SetLLM(c LLMChoice) error {
	if _, ok := ProviderByID(c.Provider); !ok {
		return errors.New("unknown provider")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock := s.lock()
	defer unlock()
	s.reload()
	old := s.data.LLM
	s.data.LLM = c
	if err := s.save(); err != nil {
		s.data.LLM = old
		return err
	}
	return nil
}

// View is one provider as the front end sees it: the key itself never leaves the server.
type View struct {
	Provider
	Enabled   bool   `json:"enabled"`
	HasKey    bool   `json:"has_key"`
	KeyHint   string `json:"key_hint,omitempty"`
	KeySource string `json:"key_source,omitempty"` // "stored" or "env"
	Model     string `json:"model,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
}

func hint(k string) string {
	if len(k) <= 8 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}

// Views lists every provider, masked.
func (s *Store) Views() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]View, 0, len(Providers))
	for _, p := range Providers {
		e := s.data.Entries[p.ID]
		v := View{Provider: p, Enabled: e.Enabled, Model: e.Model, BaseURL: e.BaseURL}
		switch {
		case e.Key != "":
			v.HasKey, v.KeyHint, v.KeySource = true, hint(e.Key), "stored"
		case p.EnvVar != "" && s.env(p.EnvVar) != "":
			v.HasKey, v.KeyHint, v.KeySource = true, hint(s.env(p.EnvVar)), "env"
		}
		out = append(out, v)
	}
	return out
}

// LLM returns the chosen provider and model.
func (s *Store) LLM() LLMChoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LLM
}

// Resolve returns the key to use for a provider and whether the provider is enabled.
// A stored key wins over the environment variable.
func (s *Store) Resolve(id string) (key string, enabled bool) {
	p, ok := ProviderByID(id)
	if !ok {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.data.Entries[id]
	key = e.Key
	if key == "" && p.EnvVar != "" {
		key = s.env(p.EnvVar)
	}
	return key, e.Enabled
}

// Entry returns the stored entry (including the key) for server-side use only.
func (s *Store) Entry(id string) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Entries[id]
}

// IDs lists provider ids in display order.
func IDs() []string {
	ids := make([]string, 0, len(Providers))
	for _, p := range Providers {
		ids = append(ids, p.ID)
	}
	sort.Strings(ids)
	return ids
}
