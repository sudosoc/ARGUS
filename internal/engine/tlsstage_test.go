// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"fmt"
	"testing"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/tlsdiag"
)

func TestTLSStageNamesTopHostsAndKeepsChecksFailed(t *testing.T) {
	rep := &models.Report{}
	add := func(host string, n int) {
		for i := 0; i < n; i++ {
			err := fmt.Sprintf(`Get "https://%s/u/x": tls: failed to verify certificate: x509: certificate signed by unknown authority`, host)
			rep.Failures = append(rep.Failures, models.Failure{Module: "social", Source: "S", Error: err, Cause: models.CauseOf(err)})
		}
	}
	add("a.example", 5)
	add("b.example", 2)
	for i := 0; i < 12; i++ {
		add(fmt.Sprintf("h%d.example", i), 1)
	}
	e := &Engine{tlsDiagnose: func(_ context.Context, h string) tlsdiag.Result {
		if h == "a.example" {
			return tlsdiag.Result{Host: h, Class: tlsdiag.Misconfigured, Detail: "no intermediate sent"}
		}
		return tlsdiag.Result{Host: h, Class: tlsdiag.Expired, Detail: "expired"}
	}}
	e.tlsStage(context.Background(), rep)
	if len(rep.TLSHosts) != 10 {
		t.Fatalf("want the 10 worst hosts, got %d", len(rep.TLSHosts))
	}
	if h := rep.TLSHosts[0]; h.Host != "a.example" || h.Count != 5 || h.Class != tlsdiag.Misconfigured {
		t.Errorf("worst host: %+v", h)
	}
	n := 0
	for _, f := range rep.Failures {
		if f.Cause != models.CauseTLS {
			t.Fatalf("a failure lost its cause: %+v", f)
		}
		if f.Detail == "no intermediate sent" {
			n++
		}
	}
	if n != 5 {
		t.Errorf("the diagnosis should reach the 5 failures of the host, got %d", n)
	}
}

// The error text of some collectors names no address (Go reports only the x509 reason); the failure's own address is used then.
func TestTLSStageUsesTheFailureAddressWhenTheErrorNamesNone(t *testing.T) {
	err := "tls: failed to verify certificate: x509: certificate has expired or is not yet valid"
	rep := &models.Report{Failures: []models.Failure{
		{Module: "social", Source: "Site", Error: err, Cause: models.CauseOf(err), URL: "https://old.example/u/x"},
		{Module: "photos", Source: "https://pics.example/a.png", Error: err, Cause: models.CauseOf(err)},
	}}
	e := &Engine{tlsDiagnose: func(_ context.Context, h string) tlsdiag.Result {
		return tlsdiag.Result{Host: h, Class: tlsdiag.Expired}
	}}
	e.tlsStage(context.Background(), rep)
	if len(rep.TLSHosts) != 2 {
		t.Fatalf("hosts: %+v", rep.TLSHosts)
	}
}
