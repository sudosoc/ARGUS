// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestMailPolicyJob(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/resolve":
			_, _ = w.Write([]byte(`{"Answer":[{"type":257,"data":"0 issue \"letsencrypt.org\""},{"type":5,"data":"x"}]}`))
		case r.URL.Path == "/.well-known/mta-sts.txt":
			_, _ = w.Write([]byte("version: STSv1\nmode: enforce\nmx: mail.example.org\nmx: mail2.example.org\n"))
		}
	}))
	defer srv.Close()
	oT, oS, oD, oM := lookupTXT, lookupSRV, dohBase, mtaSTSBase
	defer func() { lookupTXT, lookupSRV, dohBase, mtaSTSBase = oT, oS, oD, oM }()
	dohBase = srv.URL + "/resolve"
	mtaSTSBase = func(string) string { return srv.URL }
	lookupTXT = func(_ context.Context, n string) []string {
		switch n {
		case "default._bimi.example.org":
			return []string{"v=BIMI1; l=https://example.org/logo.svg"}
		case "_mta-sts.example.org":
			return []string{"v=STSv1; id=1"}
		case "_smtp._tls.example.org":
			return []string{"v=TLSRPTv1; rua=mailto:tls@example.org"}
		}
		return nil
	}
	lookupSRV = func(_ context.Context, svc, _, _ string) []string {
		if svc == "xmpp-client" {
			return []string{"chat.example.org"}
		}
		return nil
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	mailPolicyJob(context.Background(), c, "example.org", func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 {
		t.Fatalf("findings: %v", got)
	}
	d := got[0].Details
	for k, want := range map[string]string{"MTA-STS mode": "enforce", "MTA-STS mail hosts": "mail.example.org", "Service records (SRV)": "XMPP chat: chat.example.org", "CAA (who may issue certificates)": "letsencrypt.org"} {
		if !strings.Contains(d[k], want) {
			t.Errorf("%s = %q, want %q", k, d[k], want)
		}
	}
	if d["BIMI"] == "" || d["TLS-RPT"] == "" || len(got[0].Entities) != 2 {
		t.Errorf("details %v entities %v", d, got[0].Entities)
	}
}
