// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import (
	"strings"
	"testing"
)

func TestCauseOf(t *testing.T) {
	cases := map[string]string{
		"Get \"https://x\": context deadline exceeded":                     CauseTimeout,
		"dial tcp: lookup x.example: no such host":                         CauseDNS,
		"tls: failed to verify certificate: x509: certificate has expired": CauseTLS,
		"read tcp: connection reset by peer":                               CauseConnection,
		"blocked: too many requests (HTTP 429)":                            CauseRateLimited,
		"blocked: server error (HTTP 503)":                                 CauseServer,
		"blocked by a bot check or login page":                             CauseBotCheck,
		"blocked: forbidden (HTTP 403)":                                    CauseForbidden,
		"the site asks visitors to sign in":                                CauseSignIn,
		"something odd":                                                    CauseOther,
	}
	for in, want := range cases {
		if got := CauseOf(in); got != want {
			t.Errorf("%q: got %s want %s", in, got, want)
		}
	}
	if Transient(CauseBotCheck) || Transient(CauseSignIn) || Transient(CauseForbidden) || !Transient(CauseTimeout) || !Transient(CauseRateLimited) {
		t.Error("only transient causes are retried; bot checks and sign-in walls never")
	}
}

// The real run: walls the site put up on purpose must not be counted with the failures worth a look.
func TestCoverageSeparatesWallsFromRealFailures(t *testing.T) {
	var fails []Failure
	add := func(n int, err string) {
		for i := 0; i < n; i++ {
			fails = append(fails, Failure{Error: err})
		}
	}
	add(8, "blocked by a bot check or login page")
	add(2, "blocked: forbidden (HTTP 403)")
	add(1, "the site asks visitors to sign in")
	add(3, "x509: certificate signed by unknown authority")
	add(2, "context deadline exceeded")
	add(2, "dial tcp: lookup a.example: no such host")
	add(1, "dead definition: gone.example no longer exists")
	add(1, "blocked: server error (HTTP 503)")
	c := CoverageOf(100, fails)
	if c.Failed != 20 || c.ByDesign != 11 || c.Dead != 1 || c.Real != 8 {
		t.Errorf("by design / dead / real = %d/%d/%d of %d", c.ByDesign, c.Dead, c.Real, c.Failed)
	}
	if c.Causes[CauseTLS] != 3 || c.Causes[CauseBotCheck] != 8 {
		t.Errorf("causes: %v", c.Causes)
	}
}

func TestTLSDetailNamesTheProblem(t *testing.T) {
	for in, want := range map[string]string{
		"tls: failed to verify certificate: x509: certificate has expired or is not yet valid": "expired",
		"x509: certificate is valid for a.example, not b.example":                              "another name",
		"x509: certificate signed by unknown authority":                                        "not trusted",
		"remote error: tls: protocol version not supported":                                    "old or unusual TLS",
	} {
		if got := TLSDetail(in); !strings.Contains(got, want) {
			t.Errorf("%q -> %q, want it to mention %q", in, got, want)
		}
	}
}
