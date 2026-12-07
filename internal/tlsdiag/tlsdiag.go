// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package tlsdiag explains why a host's certificate was refused. It is a diagnosis only: the handshake it opens sends no request and its
// outcome is never used to read a page, so ARGUS's own requests keep full certificate verification. The one question it answers that
// Go's error text cannot is whether the server merely forgot to send its intermediate certificate (which browsers repair by fetching the
// issuer from the certificate's own "Authority Information Access" address) or whether the chain really is untrusted.
package tlsdiag

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/sudosoc/argus/internal/media"
)

// Classes of outcome.
const (
	Misconfigured = "server_misconfigured" // verifies once the issuer is fetched from the certificate's AIA address: the server did not send its intermediate
	SelfSigned    = "self_signed"
	Untrusted     = "untrusted_chain" // chain does not end at a trusted root, and AIA did not help
	Expired       = "expired"
	WrongName     = "wrong_name"
	Verifies      = "verifies"    // the chain the server sent verifies: the earlier failure was transient or protocol-level
	Unreachable   = "unreachable" // the handshake could not even start
	Other         = "other"
)

// Result is the diagnosis of one host.
type Result struct {
	Host   string `json:"host"`
	Class  string `json:"class"`
	Detail string `json:"detail"`
	Issuer string `json:"issuer,omitempty"`
	Count  int    `json:"count,omitempty"` // how many failed checks named this host
}

// Options lets tests point the diagnosis at a private root and a local port; production leaves both zero.
type Options struct {
	Roots   *x509.CertPool // nil: the system's roots
	Timeout time.Duration
	Fetch   func(ctx context.Context, url string) ([]byte, error) // nil: public hosts only, 64 KB, 5 s
}

// Diagnose handshakes with hostport (host or host:port; port 443 by default) and says why verification failed.
func Diagnose(ctx context.Context, hostport string, opt Options) Result {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, "443"
	}
	res := Result{Host: host}
	if opt.Timeout <= 0 {
		opt.Timeout = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()
	if err := media.CheckURL(ctx, "https://"+net.JoinHostPort(host, port)); err != nil {
		res.Class, res.Detail = Unreachable, "not a public host: "+err.Error()
		return res
	}
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		res.Class, res.Detail = Unreachable, err.Error()
		return res
	}
	defer raw.Close()
	// Inspection only: the certificates are read and the connection is closed without sending anything. Verification is done below by hand
	// against the system roots, and no page is ever read over this connection.
	conn := tls.Client(raw, &tls.Config{ServerName: host, InsecureSkipVerify: true}) //nolint:gosec // inspection handshake, see above
	_ = conn.SetDeadline(time.Now().Add(opt.Timeout))
	if err := conn.HandshakeContext(ctx); err != nil {
		res.Class, res.Detail = Unreachable, "the handshake failed before a certificate was sent: "+err.Error()
		return res
	}
	certs := conn.ConnectionState().PeerCertificates
	_ = conn.Close()
	if len(certs) == 0 {
		res.Class, res.Detail = Other, "the server sent no certificate"
		return res
	}
	leaf := certs[0]
	res.Issuer = leaf.Issuer.CommonName
	pool := x509.NewCertPool()
	for _, c := range certs[1:] {
		pool.AddCert(c)
	}
	verify := func() error {
		_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: opt.Roots, Intermediates: pool, CurrentTime: time.Now()})
		return err
	}
	err = verify()
	if err == nil {
		res.Class, res.Detail = Verifies, "the chain the server sends verifies against the system roots"
		return res
	}
	var unknown x509.UnknownAuthorityError
	var host_ x509.HostnameError
	var inv x509.CertificateInvalidError
	switch {
	case errors.As(err, &host_):
		res.Class, res.Detail = WrongName, "the certificate is issued for other names"
		return res
	case errors.As(err, &inv) && inv.Reason == x509.Expired:
		res.Class, res.Detail = Expired, "the certificate is outside its validity period"
		return res
	case errors.As(err, &unknown):
	default:
		res.Class, res.Detail = Other, err.Error()
		return res
	}
	if leaf.Subject.String() == leaf.Issuer.String() && len(certs) == 1 {
		res.Class, res.Detail = SelfSigned, "the certificate is self-signed"
		return res
	}
	// Does it verify once the issuer is fetched from the certificate's own AIA address? Fetched issuers are used for this verification
	// only, and they must still chain to a trusted root.
	fetch := opt.Fetch
	if fetch == nil {
		fetch = fetchIssuer
	}
	cur := leaf
	for hops := 0; hops < 3 && len(cur.IssuingCertificateURL) > 0; hops++ {
		var next *x509.Certificate
		for _, u := range cur.IssuingCertificateURL {
			if b, err := fetch(ctx, u); err == nil {
				if c, err := x509.ParseCertificate(b); err == nil {
					next = c
					break
				}
			}
		}
		if next == nil {
			break
		}
		pool.AddCert(next)
		cur = next
		if verify() == nil {
			res.Class = Misconfigured
			res.Detail = "the server does not send its intermediate certificate; it verifies when the issuer is fetched from the certificate's own address (a server fault, not an untrusted site)"
			return res
		}
	}
	res.Class, res.Detail = Untrusted, "the chain does not end at a trusted root, also after looking for the issuer"
	return res
}

func fetchIssuer(ctx context.Context, url string) ([]byte, error) {
	if err := media.CheckURL(ctx, url); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	cl := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, errors.New(r.Status)
	}
	return io.ReadAll(io.LimitReader(r.Body, 64<<10))
}
