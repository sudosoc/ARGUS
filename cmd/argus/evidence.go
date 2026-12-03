// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/bundle"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/snapshot"
)

// passphrase comes from ARGUS_BUNDLE_PASSPHRASE or, failing that, the first line of standard input: never from a flag, which
// would show up in the process list and the shell history.
func passphrase() (string, error) {
	if p := os.Getenv("ARGUS_BUNDLE_PASSPHRASE"); p != "" {
		return p, nil
	}
	fmt.Fprintln(os.Stderr, "passphrase (12+ characters; or set ARGUS_BUNDLE_PASSPHRASE): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no passphrase given")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// runBundle seals (seal=true) or opens a case file. The output is written next to the input unless -bundle-out is given.
func runBundle(seal bool, in, out string) int {
	if out == "" {
		if seal {
			out = in + ".age"
		} else {
			out = strings.TrimSuffix(in, ".age") + ".opened"
		}
	}
	pass, err := passphrase()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	src, err := os.Open(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	defer src.Close()
	dst, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err, "(an existing file is never overwritten)")
		return 2
	}
	if seal {
		err = bundle.Seal(dst, src, pass)
	} else {
		err = bundle.Open(dst, src, pass)
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out)
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Println(out)
	return 0
}

// runSnapshot keeps a dated copy of one public page the operator names.
func runSnapshot(rawURL, dir string, shot bool, ex snapshot.Extra) int {
	if dir == "" {
		dir = "snapshots"
	}
	c, err := httpx.New(httpx.Options{Timeout: 30 * time.Second, Retries: 1})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	m, err := snapshot.Take(context.Background(), c, rawURL, dir, shot, engine.Version, ex)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Printf("%s → HTTP %d (%s), read %s\n", m.URL, m.Status, m.Access, m.FetchedAt.Format(time.RFC3339))
	for _, f := range m.Files {
		fmt.Printf("  %s  sha256 %s (%d bytes)\n", f.Name, f.SHA256, f.Bytes)
	}
	if m.Archive != "" {
		fmt.Println("  Internet Archive:", m.Archive)
	}
	for _, n := range m.Notes {
		fmt.Println("  note:", n)
	}
	return 0
}
