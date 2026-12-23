// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package docmeta

import (
	"fmt"
	"strings"
	"testing"
)

func realPDF(info string) []byte {
	objs := []string{"<< /Type /Catalog /Pages 2 0 R /Outlines << /Title (Chapter 1) >> >>", "<< /Type /Pages /Kids [] /Count 0 >>", info}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offs := []int{}
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 4\n0000000000 65535 f \n")
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 4 /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", x)
	return []byte(b.String())
}

func TestPDFMetaSafeHexOctalAndBookmark(t *testing.T) {
	m := pdfMetaSafe(realPDF("<< /Author <FEFF004A0061006E006500200044006F0065> /Title (Real title) >>"))
	if m.Author != "Jane Doe" || m.Title != "Real title" {
		t.Fatalf("%+v", m)
	}
	m = pdfMetaSafe(realPDF(`<< /Author (\376\377\000J\000a\000n\000e) >>`))
	if m.Author != "Jane" {
		t.Fatalf("%+v", m)
	}
}

func TestPDFMetaSafeEncryptedGivesNothing(t *testing.T) {
	m := pdfMetaSafe([]byte("%PDF-1.4 << /Encrypt 5 0 R /Author (\\001\\002garbage) >>"))
	if m.Author != "" {
		t.Fatalf("%+v", m)
	}
}
