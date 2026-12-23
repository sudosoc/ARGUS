// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sudosoc/argus/internal/models"
)

const (
	maxHyp      = 30
	maxHypProof = 40
)

// cleanHypotheses validates what the browser sent: sizes are bounded, unknown statuses and sides are refused, text is trimmed.
func cleanHypotheses(in []models.Hypothesis) ([]models.Hypothesis, bool) {
	if len(in) > maxHyp {
		return nil, false
	}
	out := make([]models.Hypothesis, 0, len(in))
	seen := map[string]bool{}
	for _, h := range in {
		h.Title = strings.TrimSpace(h.Title)
		if h.ID == "" || len(h.ID) > 40 || seen[h.ID] || len(h.Title) > 200 || len(h.Evidence) > maxHypProof {
			return nil, false
		}
		seen[h.ID] = true
		switch h.Status {
		case "open", "supported", "refuted":
		default:
			return nil, false
		}
		for i := range h.Evidence {
			e := &h.Evidence[i]
			e.Text, e.Ref = strings.TrimSpace(e.Text), strings.TrimSpace(e.Ref)
			if (e.Side != "for" && e.Side != "against") || len(e.Text) > 500 || len(e.Ref) > 300 || e.Text == "" {
				return nil, false
			}
		}
		if h.Title == "" && len(h.Evidence) == 0 {
			continue
		}
		out = append(out, h)
	}
	return out, true
}

// handleHypotheses replaces the case's hypothesis board. The board is the analyst's own notes: it is saved with the case and
// travels in the reports, but nothing is computed from it.
func (s *Server) handleHypotheses(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	var req struct {
		Hypotheses []models.Hypothesis `json:"hypotheses"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad hypotheses")
		return
	}
	clean, ok := cleanHypotheses(req.Hypotheses)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad hypotheses")
		return
	}
	sc.mu.Lock()
	rep := sc.report
	if rep == nil {
		sc.mu.Unlock()
		writeErr(w, http.StatusConflict, "the board can be edited when the scan has finished")
		return
	}
	old := rep.Hypotheses
	rep.Hypotheses = clean
	if err := s.cases.update(sc.caseID, rep); err != nil {
		rep.Hypotheses = old
		sc.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "could not save the case: "+err.Error())
		return
	}
	sc.refreshDoneLocked()
	sc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
