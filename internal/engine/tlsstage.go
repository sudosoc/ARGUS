// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/tlsdiag"
)

const maxTLSHosts = 10

var tlsHostRe = regexp.MustCompile(`https?://([a-zA-Z0-9.-]+(?::\d+)?)`)

// tlsStage names the hosts behind the certificate failures and says why each was refused. The checks themselves stay failed (verification is
// never relaxed); the diagnosis only tells a server that forgot its intermediate certificate apart from one that is untrusted, expired,
// self-signed or answering for another name. Only the ten hosts with the most failures are looked at, once each.
func (e *Engine) tlsStage(ctx context.Context, rep *models.Report) {
	counts := map[string]int{}
	for _, f := range rep.Failures {
		if f.Cause != models.CauseTLS {
			continue
		}
		if h := tlsHostOf(f); h != "" {
			counts[h]++
		}
	}
	if len(counts) == 0 || ctx.Err() != nil {
		return
	}
	if e.cfg.Proxied {
		// The diagnosis dials the host itself, which would send the operator's own address around the proxy they chose.
		rep.Skipped = append(rep.Skipped, "tls: certificate failures were not diagnosed, because the diagnosis connects directly and a proxy is configured")
		return
	}
	hosts := make([]string, 0, len(counts))
	for h := range counts {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if counts[hosts[i]] != counts[hosts[j]] {
			return counts[hosts[i]] > counts[hosts[j]]
		}
		return hosts[i] < hosts[j]
	})
	if len(hosts) > maxTLSHosts {
		hosts = hosts[:maxTLSHosts]
	}
	diagnose := e.tlsDiagnose
	if diagnose == nil {
		diagnose = func(ctx context.Context, h string) tlsdiag.Result { return tlsdiag.Diagnose(ctx, h, tlsdiag.Options{}) }
	}
	out := make([]models.TLSHost, len(hosts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := diagnose(ctx, h)
			out[i] = models.TLSHost{Host: h, Count: counts[h], Class: r.Class, Detail: r.Detail, Issuer: r.Issuer}
		}()
	}
	wg.Wait()
	rep.TLSHosts = out
	byHost := map[string]models.TLSHost{}
	for _, t := range out {
		byHost[t.Host] = t
	}
	for i := range rep.Failures {
		f := &rep.Failures[i]
		if f.Cause != models.CauseTLS {
			continue
		}
		if h := tlsHostOf(*f); h != "" {
			if t, ok := byHost[h]; ok && t.Detail != "" && t.Class != tlsdiag.Unreachable && t.Class != tlsdiag.Verifies {
				f.Detail = t.Detail
			}
		}
	}
}

// tlsHostOf names the host a certificate failure was about: the address in the error text, else the address the collector
// asked, else the failure's source when that is an address (picture downloads).
func tlsHostOf(f models.Failure) string {
	for _, s := range []string{f.Error, f.URL, f.Source} {
		if m := tlsHostRe.FindStringSubmatch(s); m != nil {
			return strings.ToLower(m[1])
		}
	}
	return ""
}
