// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"fmt"
	"sync"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// A refused (403/429), failing (5xx) or unreachable source says nothing about the account: "not read" is not "no such
// account". getJSON reports what it saw to the reader's refusal note so Scan can say so once per reader.

type refusalKey struct{}

type refusalNote struct {
	mu   sync.Mutex
	code int
	url  string
	set  bool
}

func (n *refusalNote) add(u string, code int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.set {
		n.set, n.code, n.url = true, code, u
	}
}

// noteRefusal records a status that means "could not read" rather than "does not exist".
func noteRefusal(ctx context.Context, u string, code int) {
	n, _ := ctx.Value(refusalKey{}).(*refusalNote)
	if n == nil || ctx.Err() != nil {
		return
	}
	if code == 0 || code == 403 || code == 429 || code >= 500 {
		n.add(u, code)
	}
}

// getJSON is util.GetJSON that remembers refusals, outages and timeouts for the reader that asked.
func getJSON(ctx context.Context, c *httpx.Client, u string, out any, opts ...util.GetOption) bool {
	code, ok := util.GetJSONStatus(ctx, c, u, out, opts...)
	if !ok {
		noteRefusal(ctx, u, code)
	}
	return ok
}

// refusalFinding is the one gap line for a reader whose request was refused or never answered.
func refusalFinding(reader, user string, n *refusalNote) (models.Finding, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.set {
		return models.Finding{}, false
	}
	what := "did not answer (timeout or network error)"
	switch {
	case n.code == 403 || n.code == 429:
		what = fmt.Sprintf("HTTP %d: refused or rate limited", n.code)
	case n.code >= 500:
		what = fmt.Sprintf("HTTP %d: the service failed", n.code)
	}
	return models.Finding{Source: reader + " (not read)", Category: "profile", Status: models.StatusError,
		Details: map[string]string{"handle": user, "error": what + "; this says nothing about whether the account exists"}}, true
}

// fetchFailed reports whether a direct request gave no usable 200 answer, noting refusals and outages for the reader.
func fetchFailed(ctx context.Context, u string, resp *httpx.Response, err error) bool {
	if err != nil {
		noteRefusal(ctx, u, 0)
		return true
	}
	if resp.StatusCode != 200 {
		noteRefusal(ctx, u, resp.StatusCode)
		return true
	}
	return false
}
