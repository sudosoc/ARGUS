// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestExportWritesFilesPrivatelyAndKeepsToolOutputInsideDir(t *testing.T) {
	r := sample()
	r.ToolRuns = []models.ToolRun{{Tool: "../../evil/tool", Output: "out", Stderr: "err", Command: "x"}}
	root := t.TempDir()
	dir := filepath.Join(root, "reports")
	paths, err := Export(r, dir, "case1", []string{"JSON", " md ", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 3 {
		t.Fatalf("paths: %v", paths)
	}
	for _, p := range paths {
		rel, _ := filepath.Rel(dir, p)
		if strings.HasPrefix(rel, "..") {
			t.Fatalf("%s escaped %s", p, dir)
		}
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 || fi.Size() == 0 {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "evil")); err == nil {
		t.Fatal("tool name created a directory outside the report dir")
	}
}

func TestExportUnknownFormatReportsWhatWasWritten(t *testing.T) {
	paths, err := Export(sample(), t.TempDir(), "c", []string{"json", "bogus", "csv"})
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("err=%v", err)
	}
	if len(paths) < 1 {
		t.Fatalf("nothing written before the bad format: %v", paths)
	}
}

func TestContentTypeCoversEveryListedFormat(t *testing.T) {
	for _, f := range strings.Split(Formats, ", ") {
		if m, e, ok := ContentType(f); !ok || m == "" || e == "" {
			t.Errorf("format %q is listed in Formats but ContentType says %q %q %v", f, m, e, ok)
		}
	}
	if _, _, ok := ContentType("exe"); ok {
		t.Fatal("unknown format accepted")
	}
}
