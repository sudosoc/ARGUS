// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
)

const maxSplits = 100

// handleIdentitySplit undoes (or restores) the merge between two records. The operator names the two records by key; they
// are never put in one person again for this case, and the people are resolved again from the findings the case already
// holds. Nothing is fetched. {"reset": true} forgets every undone merge.
func (s *Server) handleIdentitySplit(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	var req struct {
		A     string `json:"a"`
		B     string `json:"b"`
		Reset bool   `json:"reset"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	req.A, req.B = strings.TrimSpace(req.A), strings.TrimSpace(req.B)
	if !req.Reset && (req.A == "" || req.B == "" || req.A == req.B || len(req.A) > 600 || len(req.B) > 600) {
		writeErr(w, http.StatusBadRequest, "two different record keys are needed")
		return
	}
	sc.mu.Lock()
	rep := sc.report
	if rep == nil {
		sc.mu.Unlock()
		writeErr(w, http.StatusConflict, "merges can be undone when the scan has finished")
		return
	}
	switch {
	case req.Reset:
		rep.Splits = nil
	case len(rep.Splits) >= maxSplits:
		sc.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "too many undone merges")
		return
	default:
		rep.Splits = append(append([]models.Split(nil), rep.Splits...), models.Split{A: req.A, B: req.B})
	}
	res := identity.ResolveFindingsWith(rep.Findings, rep.Target, rep.Photos, identity.Options{Never: rep.Splits})
	rep.Identities, rep.Ambiguity = res.Identities, res.Note
	sc.idents = res.Identities
	splits := append([]models.Split(nil), rep.Splits...)
	err := s.cases.update(sc.caseID, rep)
	sc.refreshDoneLocked()
	sc.mu.Unlock()
	if err != nil { // the change is kept for this session; the saved file did not take it
		writeErr(w, http.StatusInternalServerError, "could not save the case: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": res.Identities, "ambiguity": res.Note, "splits": splits, "same_name": res.SameName})
}
