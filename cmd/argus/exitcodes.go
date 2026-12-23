// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"

	"github.com/sudosoc/argus/internal/models"
)

// Exit codes. Without -exit-codes (or ARGUS_EXIT_CODES=1) a finished run exits 0, as before; 130 for an interrupted one stays
// either way. With them a script can tell a clean run from one where sources were blocked or several people match.
const (
	exitOK          = 0
	exitFailed      = 1   // the run could not start or an export failed
	exitInput       = 2   // bad input or flags
	exitGaps        = 3   // finished, but some checks failed for real reasons (timeouts, DNS, TLS, 429/5xx): worth another try
	exitAmbiguous   = 4   // finished, but several people plausibly match what was typed
	exitInterrupted = 130 // stopped by Ctrl-C or a signal; results are partial
)

// exitCodesOn reports whether the stable exit codes were asked for.
func exitCodesOn(flagSet bool) bool { return flagSet || os.Getenv("ARGUS_EXIT_CODES") == "1" }

// exitFor is the exit code of a finished run. The order is interrupted, then gaps, then ambiguity: a partial result matters most,
// then missing coverage, then a question the operator still has to answer. Walls the sites put up on purpose (bot checks,
// sign-in pages, 403) are not gaps: they are reported as "by design" and ARGUS never gets past them.
func exitFor(rep *models.Report, on bool) int {
	if rep.Interrupted {
		return exitInterrupted
	}
	if !on {
		return exitOK
	}
	if rep.Coverage != nil && rep.Coverage.Real > 0 {
		return exitGaps
	}
	if rep.Ambiguity != "" {
		return exitAmbiguous
	}
	return exitOK
}
