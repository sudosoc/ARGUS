// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
)

const maxDecisions = 2000

func decisionKey(d models.Decision) string { return d.Kind + "\x00" + d.Ref + "\x00" + d.Ref2 }

func okDecision(d *models.Decision) bool {
	d.Kind, d.Ref, d.Ref2, d.Note, d.Label = strings.TrimSpace(d.Kind), strings.TrimSpace(d.Ref), strings.TrimSpace(d.Ref2), strings.TrimSpace(d.Note), strings.TrimSpace(d.Label)
	switch d.Kind {
	case "account", "merge", "lead", "person":
	default:
		return false
	}
	switch d.Verdict {
	case models.VerdictConfirm, models.VerdictReject, models.VerdictApart, models.VerdictDefer:
	default:
		return false
	}
	if d.Verdict == models.VerdictApart && (d.Kind != "merge" || d.Ref2 == "" || d.Ref2 == d.Ref) {
		return false
	}
	return d.Ref != "" && len(d.Ref) <= 600 && len(d.Ref2) <= 600 && len(d.Note) <= 1000 && len(d.Label) <= 300
}

// handleDecisions records or withdraws the analyst's verdicts. {"add":[…],"remove":[{kind,ref,ref2}…]}. A decision on the
// same question replaces the earlier one. A "keep apart" verdict is also an identity split (so the people are resolved again
// from the findings the case already holds, nothing is fetched), and withdrawing it removes that split. Nothing here
// changes any confidence figure.
func (s *Server) handleDecisions(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	var req struct {
		Add    []models.Decision `json:"add"`
		Remove []models.Decision `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || len(req.Add) > 50 || len(req.Remove) > 50 {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	for i := range req.Add {
		if !okDecision(&req.Add[i]) {
			writeErr(w, http.StatusBadRequest, "bad decision")
			return
		}
	}
	sc.mu.Lock()
	rep := sc.report
	if rep == nil {
		sc.mu.Unlock()
		writeErr(w, http.StatusConflict, "decisions can be recorded when the scan has finished")
		return
	}
	oldD, oldS := rep.Decisions, rep.Splits
	gone := map[string]bool{}
	for _, d := range req.Remove {
		gone[decisionKey(d)] = true
	}
	for _, d := range req.Add {
		gone[decisionKey(d)] = true // replaced by the new verdict
	}
	var keep []models.Decision
	var splits []models.Split
	splits = append(splits, rep.Splits...)
	for _, d := range rep.Decisions {
		if gone[decisionKey(d)] {
			if d.Verdict == models.VerdictApart {
				splits = dropSplit(splits, d.Ref, d.Ref2)
			}
			continue
		}
		keep = append(keep, d)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, d := range req.Add {
		d.At = now
		keep = append(keep, d)
		if d.Verdict == models.VerdictApart {
			splits = dropSplit(splits, d.Ref, d.Ref2)
			splits = append(splits, models.Split{A: d.Ref, B: d.Ref2})
		}
	}
	if len(keep) > maxDecisions || len(splits) > maxSplits {
		sc.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "too many decisions")
		return
	}
	changed := len(splits) != len(oldS)
	for i := 0; !changed && i < len(splits); i++ {
		changed = splits[i] != oldS[i]
	}
	rep.Decisions, rep.Splits = keep, splits
	oldI, oldA := rep.Identities, rep.Ambiguity
	if changed { // only a split changes who is who; confirm and reject leave the people exactly as they were
		res := identity.ResolveFindingsWith(rep.Findings, rep.Target, rep.Photos, identity.Options{Never: rep.Splits})
		rep.Identities, rep.Ambiguity = res.Identities, res.Note
		sc.idents = res.Identities
	}
	if err := s.cases.update(sc.caseID, rep); err != nil {
		rep.Decisions, rep.Splits, rep.Identities, rep.Ambiguity = oldD, oldS, oldI, oldA
		sc.idents = oldI
		sc.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "could not save the case: "+err.Error())
		return
	}
	out := map[string]any{"decisions": append([]models.Decision(nil), keep...), "splits": append([]models.Split(nil), splits...), "identities": rep.Identities, "ambiguity": rep.Ambiguity}
	sc.refreshDoneLocked()
	sc.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func dropSplit(in []models.Split, a, b string) []models.Split {
	var out []models.Split
	for _, x := range in {
		if (x.A == a && x.B == b) || (x.A == b && x.B == a) {
			continue
		}
		out = append(out, x)
	}
	return out
}
