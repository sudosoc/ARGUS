// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package fetch

import "testing"

func TestToUTF8Windows1251(t *testing.T) {
	raw := []byte{'<', 't', 'i', 't', 'l', 'e', '>', 0xcf, 0xf0, 0xe8, 0xe2, 0xe5, 0xf2, '<', '/', 't', 'i', 't', 'l', 'e', '>'}
	got := string(toUTF8(raw, "text/html; charset=windows-1251"))
	if got != "<title>Привет</title>" {
		t.Fatalf("got %q", got)
	}
	meta := append([]byte(`<meta charset="windows-1251">`), 0xcf, 0xf0)
	if string(toUTF8(meta, "text/html")) != `<meta charset="windows-1251">Пр` {
		t.Fatalf("meta charset not used")
	}
	if string(toUTF8([]byte("already ok é"), "text/html; charset=windows-1251")) != "already ok é" {
		t.Fatal("valid UTF-8 must stay unchanged")
	}
}
