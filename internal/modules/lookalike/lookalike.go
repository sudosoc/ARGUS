// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package lookalike finds domains that imitate the target's domain: typos,
// look-alike characters (including IDN homographs), bit flips and phishing
// style keywords. Only names that actually resolve are reported, with the
// addresses they point at and whether they receive mail. This is the check a
// brand or an employer runs to see who is impersonating them.
package lookalike

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

// maxCandidates bounds how many names are resolved per run.
const maxCandidates = 1500

// resolveHost and hasMX are variables so tests can run offline.
var (
	resolveHost = func(ctx context.Context, h string) ([]string, error) { return net.DefaultResolver.LookupHost(ctx, h) }
	hasMX       = func(ctx context.Context, h string) bool {
		mx, err := net.DefaultResolver.LookupMX(ctx, h)
		return err == nil && mxAccepts(mx)
	}
)

// mxAccepts is true when some MX record names a real host: a null MX ("0 .",
// RFC 7505) says the domain accepts no mail, which is what defensive
// registrations publish.
func mxAccepts(mx []*net.MX) bool {
	for _, m := range mx {
		if strings.Trim(m.Host, ".") != "" {
			return true
		}
	}
	return false
}

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

// New returns the module.
func New() *Scanner { return &Scanner{} }

func (s *Scanner) Name() string { return "lookalike" }
func (s *Scanner) Description() string {
	return "registered look-alike domains of the target domain (typos, homographs, keyword phishing names)"
}

func (s *Scanner) CanRun(t models.Target) bool {
	d, ok := intel.NormalizeDomain(t.Domain)
	return ok && !intel.IsFreeMail(d)
}

type hit struct {
	c     Candidate
	addrs []string
	mx    bool
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	domain, _ := intel.NormalizeDomain(t.Domain)
	sld, tld, ok := Split(domain)
	if !ok {
		return nil
	}
	root := sld + "." + tld
	cands := Generate(root, maxCandidates)

	// A resolver that answers every name (ISP NXDOMAIN rewriting, captive
	// portal, catch-all zone) would make every candidate look registered: learn
	// each suffix's answer for a random name and ignore hits that match it.
	catchAll := map[string]map[string]bool{}
	for _, c := range cands {
		_, sfx, ok := Split(c.Domain)
		if !ok || catchAll[sfx] != nil {
			continue
		}
		catchAll[sfx] = map[string]bool{}
		rb := make([]byte, 10)
		_, _ = rand.Read(rb)
		probe := "zz" + hex.EncodeToString(rb) + "." + sfx
		pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		if addrs, err := resolveHost(pctx, probe); err == nil {
			for _, a := range addrs {
				catchAll[sfx][a] = true
			}
		}
		cancel()
	}
	ignored := 0

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		hits []hit
		done int
	)
	for _, c := range cands {
		wg.Add(1)
		err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			addrs, err := resolveHost(rctx, c.Domain)
			mu.Lock()
			done++
			n := done
			mu.Unlock()
			if d.Progress != nil {
				d.Progress(s.Name(), n, len(cands))
			}
			if err != nil || len(addrs) == 0 {
				return
			}
			_, sfx, _ := Split(c.Domain)
			if onlyIn(addrs, catchAll[sfx]) {
				mu.Lock()
				ignored++
				mu.Unlock()
				return
			}
			h := hit{c: c, addrs: addrs, mx: hasMX(rctx, c.Domain)}
			mu.Lock()
			hits = append(hits, h)
			mu.Unlock()
		})
		if err != nil {
			wg.Done()
			break
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].mx != hits[j].mx {
			return hits[i].mx // mail-capable look-alikes are the dangerous ones
		}
		return hits[i].c.Domain < hits[j].c.Domain
	})
	if len(hits) == 0 {
		nf := map[string]string{"checked": strconv.Itoa(len(cands)), "domain": root}
		if ignored > 0 {
			nf["note"] = strconv.Itoa(ignored) + " names resolved only through catch-all DNS (the resolver or zone answers any name) and were ignored"
		}
		emit(models.Finding{Source: "Look-alike domains", Category: "lookalike", Status: models.StatusNotFound, Details: nf})
		return nil
	}
	var lines []string
	var ents []models.Entity
	withMail := 0
	for _, h := range hits {
		line := h.c.Display
		if h.c.Display != h.c.Domain {
			line += " (" + h.c.Domain + ")"
		}
		line += " [" + h.c.Technique + "] → " + strings.Join(util.ClipList(h.addrs, 2), ", ")
		if h.mx {
			line += " + mail"
			withMail++
		}
		lines = append(lines, line)
		if len(ents) < 10 && h.mx {
			ents = append(ents, models.Entity{Type: models.EntDomain, Value: h.c.Domain})
		}
	}
	d1 := map[string]string{
		"domain": root, "checked": strconv.Itoa(len(cands)), "registered look-alikes": strconv.Itoa(len(hits)),
		"able to receive mail": strconv.Itoa(withMail), "look-alikes": strings.Join(util.ClipList(lines, 60), "\n"),
		"note": "a look-alike that resolves is not necessarily hostile (defensive registrations are common); check registration date, content and mail setup",
	}
	if ignored > 0 {
		d1["note"] += "; " + strconv.Itoa(ignored) + " more names resolved only through catch-all DNS and were ignored"
	}
	conf := 0.7
	if withMail > 0 {
		conf = 0.8
	}
	emit(models.Finding{Source: "Look-alike domains", Category: "lookalike", Status: models.StatusFound, Confidence: conf, Details: d1, Entities: ents})
	return nil
}

// onlyIn is true when addrs is non-empty and every address is in set.
func onlyIn(addrs []string, set map[string]bool) bool {
	if len(set) == 0 || len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		if !set[a] {
			return false
		}
	}
	return true
}
