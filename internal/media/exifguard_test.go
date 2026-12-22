// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package media

import "testing"

func TestExifSaneRefusesBombs(t *testing.T) {
	huge := []byte("II*\x00\b\x00\x00\x00\x01\x00%\x88\x04\x00\x01\x00\x00\x80\x00\x00\x00\x00\x00\x00")
	if exifSane(huge) {
		t.Fatal("a tag count of 2^31 inside a 28-byte file must be refused")
	}
	// two directories that point at each other
	loop := []byte("II*\x00\b\x00\x00\x00\x00\x00\x12\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	loop[10], loop[11], loop[12], loop[13] = 8, 0, 0, 0 // next IFD = itself
	if exifSane(loop) {
		t.Fatal("a looping directory chain must be refused")
	}
	if !exifSane([]byte("not a tiff")) {
		t.Fatal("data without EXIF is fine")
	}
}
