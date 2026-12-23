// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package secretscan

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRepoNameAllowsLongAndDotted(t *testing.T) {
	for _, n := range []string{"a", "my.repo_name", "x" + string(make([]byte, 0)) + "yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy"} {
		if !repoName.MatchString(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "a b", "a/b"} {
		if repoName.MatchString(n) {
			t.Errorf("%q accepted", n)
		}
	}
}

// Stop must end git's helper processes, not wait for them.
func TestScanRepoCancelKillsHelpers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "git")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 20 &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := gitBin
	gitBin = fake
	defer func() { gitBin = old }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, err := scanRepo(ctx, "someone", "repo")
	if err == nil {
		t.Fatal("expected an error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("scanRepo took %s after cancel", d)
	}
}
