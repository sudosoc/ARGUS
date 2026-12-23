// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package casesign

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const rep = `{"tool":"argus","version":"t","target":{"username":"jroe"},"findings":[{"module":"a"},{"module":"b"}],"evidence":[{"id":"e1"}],"identities":[{"label":"Jane"}],"notes":{"identity":"hi"}}`

func setup(t *testing.T) (dir, file string) {
	dir = t.TempDir()
	file = filepath.Join(dir, "case.json")
	if err := os.WriteFile(file, []byte(rep), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func TestSignVerifyOK(t *testing.T) {
	dir, file := setup(t)
	if _, _, err := SignFile(file, filepath.Join(dir, "keys"), time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "keys", KeyFile))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", err, st)
	}
	r, err := VerifyFile(file, nil)
	if err != nil || !r.OK {
		t.Fatalf("%v %+v", err, r)
	}
	if r.Findings != 2 || r.Evidence != 1 || !strings.HasPrefix(r.Summary(), "OK: ") {
		t.Fatalf("summary %q", r.Summary())
	}
}

func TestReindentAndReorderAreNotChanges(t *testing.T) {
	dir, file := setup(t)
	SignFile(file, dir, time.Now())
	re := `{
  "notes": {"identity":"hi"},
  "evidence": [ {"id": "e1"} ],
  "identities": [{"label": "Jane"}],
  "findings": [{"module":"a"}, {"module":"b"}],
  "target": {"username":"jroe"}, "version":"t","tool":"argus"}`
	os.WriteFile(file, []byte(re), 0o600)
	if r, _ := VerifyFile(file, nil); !r.OK {
		t.Fatal(r.Summary())
	}
}

func TestTamperNamesTheSection(t *testing.T) {
	dir, file := setup(t)
	SignFile(file, dir, time.Now())
	os.WriteFile(file, []byte(strings.Replace(rep, `"label":"Jane"`, `"label":"Joan"`, 1)), 0o600)
	r, _ := VerifyFile(file, nil)
	if r.OK || len(r.Changed) != 1 || r.Changed[0] != "identities" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Summary(), `section "identities" changed`) {
		t.Fatal(r.Summary())
	}
}

func TestNotesEditIsNotAFailure(t *testing.T) {
	dir, file := setup(t)
	SignFile(file, dir, time.Now())
	os.WriteFile(file, []byte(strings.Replace(rep, `"hi"`, `"edited"`, 1)), 0o600)
	r, _ := VerifyFile(file, nil)
	if !r.OK || len(r.Mutable) != 1 || !strings.Contains(r.Summary(), "notes") {
		t.Fatalf("%+v", r)
	}
}

func TestAddedAndRemovedSections(t *testing.T) {
	dir, file := setup(t)
	SignFile(file, dir, time.Now())
	os.WriteFile(file, []byte(`{"tool":"argus","version":"t","target":{"username":"jroe"},"findings":[{"module":"a"},{"module":"b"}],"accounts":[{}],"identities":[{"label":"Jane"}],"notes":{"identity":"hi"}}`), 0o600)
	r, _ := VerifyFile(file, nil)
	if r.OK || len(r.Added) != 1 || len(r.Removed) != 1 || r.Removed[0] != "evidence" {
		t.Fatalf("%+v", r)
	}
}

func TestWrongKeyAndEditedSignature(t *testing.T) {
	dir, file := setup(t)
	SignFile(file, dir, time.Now())
	other, _, _ := ed25519.GenerateKey(nil)
	if r, _ := VerifyFile(file, other); r.OK || r.Problem == "" {
		t.Fatal("pinned wrong key accepted")
	}
	sb, _ := os.ReadFile(file + SigSuffix)
	edited := strings.Replace(string(sb), `"findings": 2`, `"findings": 9`, 1)
	if edited == string(sb) {
		t.Fatal("test did not edit the manifest")
	}
	os.WriteFile(file+SigSuffix, []byte(edited), 0o644)
	if r, _ := VerifyFile(file, nil); r.OK {
		t.Fatal("edited manifest accepted")
	}
	os.WriteFile(file+SigSuffix, sb[:len(sb)/2], 0o644) // truncated
	if r, _ := VerifyFile(file, nil); r == nil || r.OK || r.Problem == "" {
		t.Fatal("truncated signature accepted")
	}
}

func TestKeyNeverSilentlyReplaced(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, KeyFile), []byte("garbage"), 0o600)
	if _, err := LoadOrCreateKey(dir); err == nil {
		t.Fatal("damaged key replaced")
	}
	d2 := t.TempDir()
	a, _ := LoadOrCreateKey(d2)
	b, _ := LoadOrCreateKey(d2)
	if !a.Equal(b) {
		t.Fatal("key changed between calls")
	}
}

func TestNoSignatureFile(t *testing.T) {
	_, file := setup(t)
	if _, err := VerifyFile(file, nil); err == nil {
		t.Fatal("expected error")
	}
}
