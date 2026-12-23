// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTwoStoresOnOneFolderKeepEachOthersKeys(t *testing.T) {
	t.Setenv("ARGUS_SETTINGS_KEY", "")
	dir := t.TempDir()
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ka, kb := "shodankey12345", "hunterkey12345"
	if err := a.Update("shodan", nil, &ka, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Update("hunter", nil, &kb, nil, nil); err != nil {
		t.Fatal(err)
	}
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.data.Entries["shodan"].Key != ka || c.data.Entries["hunter"].Key != kb {
		t.Fatalf("a key was erased: %+v", c.data.Entries)
	}
}

func TestMissingKeyFileIsNotReplaced(t *testing.T) {
	t.Setenv("ARGUS_SETTINGS_KEY", "")
	dir := t.TempDir()
	s, _ := Open(dir)
	k := "shodankey12345"
	if err := s.Update("shodan", nil, &k, nil, nil); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "settings.key"))
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "settings.key is missing") {
		t.Fatalf("want a missing-key error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.key")); err == nil {
		t.Fatal("a new key file was created over the real cause")
	}
}

func TestFailedSaveKeepsTheOldKey(t *testing.T) {
	t.Setenv("ARGUS_SETTINGS_KEY", "")
	dir := t.TempDir()
	s, _ := Open(dir)
	old := "oldkey1234567"
	if err := s.Update("shodan", nil, &old, nil, nil); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(dir, "no-such-dir", "settings.enc") // saving now fails
	nk := "newkey1234567"
	if err := s.Update("shodan", nil, &nk, nil, nil); err == nil {
		t.Fatal("expected a save error")
	}
	if s.data.Entries["shodan"].Key != old {
		t.Fatalf("the unsaved key is in use: %q", s.data.Entries["shodan"].Key)
	}
}

func TestLLMTestDoesNotFollowRedirects(t *testing.T) {
	hit := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer other.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer src.Close()
	_ = testLLM(context.Background(), "local", "SECRETKEY", "", src.URL)
	if hit {
		t.Fatal("the redirect was followed")
	}
}
