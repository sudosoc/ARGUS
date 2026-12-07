// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package tlsdiag

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/media"
)

type pki struct {
	root, inter       *x509.Certificate
	rootDER, interDER []byte
	interKey          *ecdsa.PrivateKey
}

func mk(t *testing.T, tpl, parent *x509.Certificate, pub *ecdsa.PublicKey, signer *ecdsa.PrivateKey) (*x509.Certificate, []byte) {
	t.Helper()
	tpl.SerialNumber = big.NewInt(time.Now().UnixNano())
	tpl.NotBefore, tpl.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
	if parent == nil {
		parent = tpl
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, parent, pub, signer)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c, der
}

// A server that sends only its leaf, whose issuer is published at the certificate's AIA address, is "misconfigured"; one whose chain
// ends nowhere trusted is "untrusted"; neither is ever fetched over with verification relaxed.
func TestDiagnoseMissingIntermediateAndUntrusted(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	rk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ik, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	lk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	root, _ := mk(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Test Root"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, nil, &rk.PublicKey, rk)
	inter, interDER := mk(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Test Intermediate"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, root, &ik.PublicKey, rk)

	aia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(interDER) }))
	defer aia.Close()
	leaf, leafDER := mk(t, &x509.Certificate{Subject: pkix.Name{CommonName: "127.0.0.1"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IssuingCertificateURL: []string{aia.URL}}, inter, &lk.PublicKey, ik)
	_ = leaf
	serve := func(chain ...[]byte) string {
		ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: chain, PrivateKey: lk}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
			}
		}()
		return ln.Addr().String()
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	ctx := context.Background()

	if r := Diagnose(ctx, serve(leafDER), Options{Roots: roots}); r.Class != Misconfigured {
		t.Errorf("leaf only, issuer at AIA: %+v", r)
	}
	if r := Diagnose(ctx, serve(leafDER, interDER), Options{Roots: roots}); r.Class != Verifies {
		t.Errorf("full chain: %+v", r)
	}
	if r := Diagnose(ctx, serve(leafDER), Options{Roots: x509.NewCertPool()}); r.Class != Untrusted {
		t.Errorf("a root nobody trusts: %+v", r)
	}
	if r := Diagnose(ctx, "127.0.0.1:1", Options{Timeout: time.Second}); r.Class != Unreachable {
		t.Errorf("closed port: %+v", r)
	}
}

func TestDiagnoseSelfSignedAndRefusesPrivateHosts(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	r := Diagnose(context.Background(), srv.Listener.Addr().String(), Options{Roots: x509.NewCertPool()})
	media.AllowPrivateHostsForTests(false)
	if r.Class != SelfSigned && r.Class != Untrusted {
		t.Errorf("httptest certificate: %+v", r)
	}
	if r := Diagnose(context.Background(), srv.Listener.Addr().String(), Options{}); r.Class != Unreachable {
		t.Errorf("a loopback host must be refused outside tests: %+v", r)
	}
}
