// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package scanner defines the contract every reconnaissance module implements.
// The engine depends only on this package, so new modules can be added by
// implementing Scanner and registering it in main — no engine changes needed.
package scanner

import (
	"context"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
)

// Deps are the shared services the engine hands to every module.
type Deps struct {
	HTTP *httpx.Client
	Pool *pool.Pool
	// Progress may be nil. Modules call it as they complete units of work.
	Progress func(module string, done, total int)
	// Phase may be nil. A module that works in stages names the one it is in ("scan", "retry", "finish"), how many units it holds and,
	// for a stage with a time limit, when that limit ends (zero otherwise), so the interface can say what a long-running collector is doing.
	Phase func(phase string, n int, until time.Time)
	// Timing may be nil. A collector that checks many sites one by one reports each check's start, duration and outcome
	// (StartMS counted from when its Scan began), so the run timeline can draw them. It must be safe for concurrent use.
	Timing func(models.SiteTime)
}

// Scanner is a pluggable reconnaissance module.
type Scanner interface {
	// Name is the short unique identifier used by the -modules flag.
	Name() string
	// Description is a one-line human description.
	Description() string
	// CanRun lets the intelligence engine decide, from the supplied inputs,
	// whether the module is applicable.
	CanRun(t models.Target) bool
	// Scan performs the work. It must honour ctx cancellation, run its
	// concurrent work on d.Pool, and report results through emit (which is
	// safe for concurrent use). It must not call emit after returning.
	Scan(ctx context.Context, t models.Target, d Deps, emit func(models.Finding)) error
}
