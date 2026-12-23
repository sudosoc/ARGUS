// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package activity

import (
	"context"
	"fmt"
	"sync"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// A refused (403/429), failing (5xx) or unreachable source says nothing about the account's activity: it is a gap, not "no events".

type refusalKey struct{}

type refusalNote struct {
	mu   sync.Mutex
	code int
	set  bool
}

func noteRefusal(ctx context.Context, code int) {
	n, _ := ctx.Value(refusalKey{}).(*refusalNote)
	if n == nil || ctx.Err() != nil {
		return
	}
	if code == -1 || code == 0 || code == 403 || code == 429 || code >= 500 {
		n.mu.Lock()
		if !n.set {
			n.set, n.code = true, code
		}
		n.mu.Unlock()
	}
}

func getJSON(ctx context.Context, c *httpx.Client, u string, out any, opts ...util.GetOption) bool {
	code, ok := util.GetJSONStatus(ctx, c, u, out, opts...)
	if !ok {
		if code == 200 {
			code = -1 // answered 200 but the body was not what was expected
		}
		noteRefusal(ctx, code)
	}
	return ok
}

func (n *refusalNote) gap(source, handle string) (models.Finding, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.set {
		return models.Finding{}, false
	}
	what := "did not answer (timeout or network error)"
	switch {
	case n.code == 403 || n.code == 429:
		what = fmt.Sprintf("HTTP %d: refused or rate limited", n.code)
	case n.code == -1:
		what = "answered with something unreadable"
	case n.code >= 500:
		what = fmt.Sprintf("HTTP %d: the service failed", n.code)
	}
	return models.Finding{Source: source + " activity hours (not read)", Category: "activity", Status: models.StatusError,
		Details: map[string]string{"handle": handle, "source": source, "error": what + "; this says nothing about the account's activity"}}, true
}
