// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import "testing"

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
