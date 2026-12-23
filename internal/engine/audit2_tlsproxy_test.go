// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"testing"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/tlsdiag"
)

func TestTLSDiagnosisIsSkippedBehindAProxyAndKeepsThePort(t *testing.T) {
	err := `Get "https://ex.test:8443/u": tls: failed to verify certificate: x509: certificate signed by unknown authority`
	f := models.Failure{Module: "social", Source: "S", Error: err, Cause: models.CauseOf(err)}
	if h := tlsHostOf(f); h != "ex.test:8443" {
		t.Errorf("host %q", h)
	}
	called := false
	e := &Engine{cfg: Config{Proxied: true}, tlsDiagnose: func(context.Context, string) tlsdiag.Result { called = true; return tlsdiag.Result{} }}
	rep := &models.Report{Failures: []models.Failure{f}}
	e.tlsStage(context.Background(), rep)
	if called || len(rep.TLSHosts) != 0 {
		t.Error("the diagnosis dials directly: it must not run through a proxy setup")
	}
}
