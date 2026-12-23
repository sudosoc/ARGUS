// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sudosoc/argus/internal/casesign"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/output"
	"github.com/sudosoc/argus/internal/privacyaudit"
	"github.com/sudosoc/argus/internal/settings"
)

// Trust flags: signing and checking a saved case, the "what left this machine" list, and share-safe exports. They are declared here so
// main.go only needs two calls (trustCommands after the flags are read, trustPrepare before the files are written).
var (
	trustSign    = flag.String("sign", "", "sign a saved case file (JSON report): writes FILE.argus-sig with an Ed25519 signature over per-section hashes; the key is created next to the settings and never leaves this machine; then exit")
	trustVerify  = flag.String("verify-case", "", "check a case file against FILE.argus-sig offline and say exactly which section changed, then exit (exit code 1 when it fails)")
	trustPubkey  = flag.String("pubkey", "", "with -verify-case: the signer's public key (a hex key file or a .argus-sig file) the signature must come from")
	trustAudit   = flag.String("privacy-audit", "", "list what left this machine in a saved case file: hosts, collectors and which typed details each address carried (no values), then exit")
	trustRedact  = flag.Bool("redact", false, "with -o: write share-safe copies (e-mails, phones, handles, names and IPs replaced by consistent pseudonyms; no pictures, raw tool output, notes or protected topics)")
	trustMask    = flag.Bool("redact-mask", false, "with -redact: keep a hint of each value (j***@example.org) instead of a numbered pseudonym")
	trustKeyFile = flag.String("redact-key", "", "with -redact: write the pseudonym-to-value table to this file (0600). Keep it private: it undoes the redaction")
)

// trustCommands runs the trust commands that replace a scan. ok is false when none was asked for.
func trustCommands() (code int, ok bool) {
	switch {
	case *trustSign != "":
		sp, sig, err := casesign.SignFile(*trustSign, settings.DefaultDir(), time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2, true
		}
		var m casesign.Manifest
		_ = json.Unmarshal(sig.Manifest, &m)
		fmt.Printf("signed %s: %d sections, key %s\nwrote %s\n", *trustSign, len(m.Sections), m.KeyID, sp)
		fmt.Println("This proves the file is unchanged since this computer's key signed it. It does not prove the content is true.")
		return 0, true
	case *trustVerify != "":
		var pub []byte
		if *trustPubkey != "" {
			b, err := os.ReadFile(*trustPubkey)
			if err == nil {
				pub, err = casesign.ParsePublicKey(b)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "error: public key:", err)
				return 2, true
			}
		}
		res, err := casesign.VerifyFile(*trustVerify, pub)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2, true
		}
		fmt.Println(res.Summary())
		if res.Problem == "" && *trustPubkey == "" {
			fmt.Println("The key inside the signature identifies a key, not a person: pass -pubkey to check it is the one you expect.")
		}
		if !res.OK {
			return 1, true
		}
		return 0, true
	case *trustAudit != "":
		data, err := os.ReadFile(*trustAudit)
		var rep models.Report
		if err == nil {
			err = json.Unmarshal(data, &rep)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2, true
		}
		fmt.Print(privacyaudit.Build(&rep).Markdown())
		return 0, true
	}
	return 0, false
}

// trustPrepare returns the report to export: the share-safe copy when -redact is on, otherwise the report itself.
func trustPrepare(rep *models.Report) *models.Report {
	if !*trustRedact {
		return rep
	}
	cp, st := output.Redact(rep, output.RedactPolicy{Mask: *trustMask})
	fmt.Fprintln(os.Stderr, "redacted copy:", st.Summary())
	if *trustKeyFile != "" {
		if err := os.MkdirAll(filepath.Dir(*trustKeyFile), 0o700); err == nil {
			err = os.WriteFile(*trustKeyFile, st.RedactionKeyJSON(), 0o600)
			if err != nil {
				fmt.Fprintln(os.Stderr, "could not write the redaction key:", err)
			}
		}
	}
	return cp
}
