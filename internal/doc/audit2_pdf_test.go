// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package doc

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

// buildPDF writes a classic PDF with a correct xref table; trailerExtra is added to the trailer dictionary.
func buildPDF(objs []string, trailerExtra string, prevSelf bool) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	prev := ""
	if prevSelf {
		prev = fmt.Sprintf(" /Prev %d", xref)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R%s%s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, prev, trailerExtra, xref)
	return b.Bytes()
}

const goodPage = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>"

func goodObjs(extra ...string) []string {
	stream := "BT /F1 12 Tf 20 100 Td (Hello Curriculum Vitae) Tj ET"
	o := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		goodPage,
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	return append(o, extra...)
}

func hostilePDFs() map[string][]byte {
	stream := "BT /F1 12 Tf 20 100 Td (x) Tj ET"
	content := fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)
	return map[string][]byte{
		"xref stream with an object stream inside itself": []byte("%PDF-1.5\n1 0 obj\n<< /Type /ObjStm /N 1 /First 4 /Length 8 >>\nstream\n1 0 <<>>\nendstream\nendobj\n" +
			"2 0 obj\n<< /Type /XRef /Size 3 /W [1 1 1] /Root 1 0 R /Length 9 /Index [0 3] >>\nstream\n\x00\x00\xff\x02\x01\x00\x01\x01\x00\nendstream\nendobj\nstartxref\n120\n%%EOF\n"),
		"trailer /Prev points at its own xref": buildPDF(goodObjs(), "", true),
		"page /Parent is itself, no Resources": buildPDF([]string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 3 0 R /MediaBox [0 0 9 9] /Contents 4 0 R >>", content}, "", false),
		"/Pages lists itself as its kid": buildPDF([]string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [2 0 R] /Count 1 >>", goodPage, content}, "", false),
	}
}

func TestPDFTextReadsAGoodPDF(t *testing.T) {
	got, err := PDFText(buildPDF(goodObjs(), "", false))
	if err != nil || !strings.Contains(got, "Hello Curriculum Vitae") {
		t.Fatalf("got %q err %v", got, err)
	}
}

// Each hostile file used to hang or end the whole process; now each must come back as an error within the limit and the
// test process must still be alive afterwards.
func TestPDFTextContainsHostileFiles(t *testing.T) {
	old := childLimit
	childLimit = 6 * time.Second
	defer func() { childLimit = old }()
	for name, data := range hostilePDFs() {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := PDFText(data)
			if d := time.Since(start); d > 10*time.Second {
				t.Fatalf("took %v", d)
			}
			_ = err
		})
	}
}

func TestPDFTextTimeLimit(t *testing.T) {
	old := childLimit
	childLimit = time.Nanosecond
	defer func() { childLimit = old }()
	_, err := PDFText(buildPDF(goodObjs(), "", false))
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("want a time-limit error, got %v", err)
	}
}

// The hostile files must not parse "successfully" in the parent either: each is an error.
func TestPDFTextHostileAreErrors(t *testing.T) {
	for name, data := range hostilePDFs() {
		if _, err := PDFText(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestPDFInfoDecodesStrings(t *testing.T) {
	info := "<< /Author <FEFF004A0061006E006500200044006F0065> /Title (A \\(b\\)) /Creator (\\376\\377\\000J\\000a) >>"
	objs := goodObjs(info)
	data := buildPDF(objs, " /Info 6 0 R", false)
	m, err := PDFInfo(data)
	if err != nil {
		t.Fatal(err)
	}
	if m["Author"] != "Jane Doe" || m["Title"] != "A (b)" || m["Creator"] != "Ja" {
		t.Fatalf("%v", m)
	}
}

func TestPDFInfoIgnoresBookmarkTitle(t *testing.T) {
	// a bookmark /Title that appears earlier in the file is not the document's title
	objs := goodObjs("<< /Title (Real) >>")
	objs[0] = "<< /Type /Catalog /Pages 2 0 R /Outlines << /Title (Chapter 1) >> >>"
	m, err := PDFInfo(buildPDF(objs, " /Info 6 0 R", false))
	if err != nil || m["Title"] != "Real" {
		t.Fatalf("%v %v", m, err)
	}
}
