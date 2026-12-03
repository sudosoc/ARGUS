// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package bundle

import (
	"bytes"
	"strings"
	"testing"
)

func TestSealOpenRoundTripAndWrongPassphrase(t *testing.T) {
	var sealed, out bytes.Buffer
	if err := Seal(&sealed, strings.NewReader(`{"case":1}`), "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Bytes(), []byte("case")) {
		t.Fatal("plaintext leaked")
	}
	if err := Open(&out, bytes.NewReader(sealed.Bytes()), "correct horse battery"); err != nil || out.String() != `{"case":1}` {
		t.Fatalf("%v %q", err, out.String())
	}
	if err := Open(&bytes.Buffer{}, bytes.NewReader(sealed.Bytes()), "wrong passphrase!!"); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
	if err := Seal(&bytes.Buffer{}, strings.NewReader("x"), "short"); err == nil {
		t.Fatal("short passphrase accepted")
	}
}
