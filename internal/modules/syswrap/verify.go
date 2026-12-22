// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/sensitive"
)

// A hit an outside tool (sherlock, maigret…) reports is a claim. Until ARGUS's own check agrees it is capped here and labelled.
const (
	unverifiedCap  = 0.45
	verifyMaxHits  = 400
	verifyParallel = 8
	// Detail keys read by the engine and the UI.
	VerificationKey = "verification" // "verified by ARGUS: …" | "tool claim, not verified by ARGUS: …"
	SensitiveKey    = "sensitive category"
)

var verifyPage = func(ctx context.Context, hc *httpx.Client, u string) fetch.Page {
	if hc == nil {
		return fetch.Page{Access: "network"}
	}
	return fetch.For(hc).Get(ctx, u, fetch.Options{Timeout: 8 * time.Second, MaxBody: 512 << 10, Module: "syswrap"})
}

func canaryName() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "zq" + hex.EncodeToString(b)
}

// verifyHit asks the page itself. Verified means: the profile page is served for the handle, and either a random handle is NOT
// served at that address (so the site tells existing from missing names), or the page names the handle while the random one is
// not named. A site that answers every name, or a page that cannot be read, stays a tool claim.
func verifyHit(ctx context.Context, hc *httpx.Client, f models.Finding, username string) (bool, string) {
	if username == "" || f.URL == "" {
		return false, "no way to check this address"
	}
	u, err := url.Parse(f.URL)
	if err != nil || !strings.Contains(strings.ToLower(f.URL), strings.ToLower(username)) {
		return false, "the address does not contain the handle, so no random name can be tried"
	}
	pg := verifyPage(ctx, hc, f.URL)
	if pg.Access != "ok" || pg.Status != 200 {
		return false, "the page was not readable (" + pg.Access + ")"
	}
	named := strings.Contains(strings.ToLower(string(pg.Body)), strings.ToLower(username))
	canary := canaryName()
	cu := replaceFold(f.URL, username, canary)
	if cu == f.URL || u == nil {
		return false, "no random name could be tried"
	}
	cp := verifyPage(ctx, hc, cu)
	switch {
	case cp.Status == 404 || cp.Status == 410 || cp.Access == "not_found":
		return true, "a random handle is not served at this address"
	case cp.Access == "ok" && cp.Status == 200:
		if named && !strings.Contains(strings.ToLower(string(cp.Body)), canary) {
			return true, "the page names the handle and not a random one"
		}
		return false, "the site answers any name, so the page does not show the account exists"
	}
	return false, "the random-name check was not conclusive (" + cp.Access + ")"
}

func replaceFold(s, old, new string) string {
	i := strings.Index(strings.ToLower(s), strings.ToLower(old))
	if i < 0 {
		return s
	}
	return s[:i] + new + s[i+len(old):]
}

// vetWrapped checks the username hits of a tool run with ARGUS's own requests. An unchecked or failed hit is capped and labelled,
// carries no strong entities (nothing is followed from it), and one on a sensitive kind of site loses its entities altogether.
func vetWrapped(ctx context.Context, hc *httpx.Client, in Inputs, fs []models.Finding) []models.Finding {
	out := make([]models.Finding, len(fs))
	copy(out, fs)
	sem := make(chan struct{}, verifyParallel)
	var wg sync.WaitGroup
	checked := 0
	for i := range out {
		f := out[i]
		if f.Category != "social" || f.URL == "" || f.Status != models.StatusFound {
			continue
		}
		user := f.Details["username"]
		if user == "" {
			user = in.Username
		}
		if user == "" {
			continue
		}
		checked++
		wg.Add(1)
		go func(i int, user string, doCheck bool) {
			defer wg.Done()
			f := out[i]
			ok, why := false, "not checked: too many hits for one run"
			if doCheck {
				sem <- struct{}{}
				ok, why = verifyHit(ctx, hc, f, user)
				<-sem
			}
			d := make(map[string]string, len(f.Details)+3)
			for k, v := range f.Details {
				d[k] = v
			}
			kind := sensitive.SiteKind(f.Source, hostOnly(f.URL), d["tags"])
			if ok {
				d[VerificationKey] = "verified by ARGUS: " + why
			} else {
				d[VerificationKey] = "tool claim, not verified by ARGUS: " + why
				if f.Confidence > unverifiedCap {
					f.Confidence = unverifiedCap
				}
				ents := make([]models.Entity, 0, len(f.Entities))
				for _, e := range f.Entities {
					if kind == "" {
						e.Strong = false
						ents = append(ents, e)
					}
				}
				f.Entities = ents
			}
			if kind != "" {
				d[SensitiveKey] = kind
			}
			f.Details = d
			out[i] = f
		}(i, user, checked <= verifyMaxHits)
	}
	wg.Wait()
	return out
}

// hostOnly is the host of a URL: the typed handle inside the path must not decide what kind of site it is.
func hostOnly(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}
