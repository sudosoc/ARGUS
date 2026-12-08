// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/selftest"
)

// selftestRunner runs one collector on its own engine, with the server's base options and without following leads.
func (s *Server) selftestRunner(ctx context.Context, module string, t models.Target) (*models.Report, error) {
	opts := s.cfg.Base
	opts.Modules = []string{module}
	opts.NoPivot = true
	built, err := app.Build(opts)
	if err != nil {
		return nil, err
	}
	return built.Engine.Run(ctx, t)
}

// handleSelfTest runs the self-test and streams one JSON object per collector, as each finishes. It is a POST because it
// sends requests to public services; it signs in nowhere and runs no opt-in collector.
func (s *Server) handleSelfTest(w http.ResponseWriter, r *http.Request) {
	if !s.selftestOn.CompareAndSwap(false, true) {
		writeErr(w, http.StatusTooManyRequests, "a self-test is already running")
		return
	}
	defer s.selftestOn.Store(false)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	run := s.selftestRun
	if run == nil {
		run = s.selftestRunner
	}
	selftest.Run(r.Context(), run, selftest.Cases(), func(res selftest.Result) {
		_ = enc.Encode(res)
		if fl != nil {
			fl.Flush()
		}
	})
}
