// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/casesign"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/output"
	"github.com/sudosoc/argus/internal/privacyaudit"
	"github.com/sudosoc/argus/internal/settings"
)

// Trust endpoints (additive): what left this machine, a share-safe export, and the signed-case check.
func (s *Server) registerTrust(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/scans/{id}/privacy", s.handlePrivacy)
	mux.HandleFunc("GET /api/scans/{id}/share", s.handleShare)
	mux.HandleFunc("GET /api/cases/{id}/verify", s.handleCaseVerify)
	mux.HandleFunc("POST /api/cases/{id}/sign", s.handleCaseSign)
}

// scanReportCopy returns a consistent copy of a finished scan's report, or writes the error.
func (s *Server) scanReportCopy(w http.ResponseWriter, id string) *models.Report {
	sc, ok := s.mgr.get(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return nil
	}
	sc.mu.Lock()
	var rep *models.Report
	if sc.report != nil {
		cp := *sc.report
		rep = &cp
	}
	sc.mu.Unlock()
	if rep == nil {
		writeErr(w, http.StatusConflict, "scan has no report yet")
	}
	return rep
}

// handlePrivacy answers "what left this machine" for a finished scan: hosts, collectors, and which typed details each address carried.
func (s *Server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	rep := s.scanReportCopy(w, r.PathValue("id"))
	if rep == nil {
		return
	}
	a := privacyaudit.Build(rep)
	if r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(a.Markdown()))
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleShare renders one export format of a share-safe copy: pseudonyms for e-mails, phones, handles, names and IPs, no pictures,
// no raw tool output, no protected topics. ?mask=1 keeps a hint of each value instead of a numbered pseudonym.
func (s *Server) handleShare(w http.ResponseWriter, r *http.Request) {
	rep := s.scanReportCopy(w, r.PathValue("id"))
	if rep == nil {
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	ct, ext, ok := output.ContentType(format)
	if !ok {
		writeErr(w, http.StatusBadRequest, "format must be one of: "+output.Formats)
		return
	}
	var buf bytes.Buffer
	st, err := output.RenderRedacted(&buf, rep, format, output.RedactPolicy{Mask: r.URL.Query().Get("mask") == "1"})
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	w.Header().Set("Content-Type", ct+"; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="argus_`+r.PathValue("id")+`_shared.`+ext+`"`)
	w.Header().Set("X-Argus-Redaction", strings.NewReplacer("\n", " ", "\r", " ").Replace(st.Summary()))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) caseFilePath(id string) (string, bool) {
	if !caseIDRe.MatchString(id) || s.cases == nil || s.cases.dir == "" {
		return "", false
	}
	return filepath.Join(s.cases.dir, id+".json"), true
}

// handleCaseVerify checks a saved case against its signature file, naming the sections that changed.
func (s *Server) handleCaseVerify(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caseFilePath(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such case")
		return
	}
	res, err := casesign.VerifyFile(p, nil)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"signed": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"signed": true, "ok": res.OK, "summary": res.Summary(), "key_id": res.KeyID, "signed_at": res.SignedAt,
		"changed": res.Changed, "added": res.Added, "removed": res.Removed, "edited_by_design": res.Mutable,
		"meaning": "Unchanged since this computer's key signed it. It does not prove the content is true."})
}

// handleCaseSign signs a saved case with this computer's key (created on first use, never uploaded).
func (s *Server) handleCaseSign(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caseFilePath(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such case")
		return
	}
	if _, sig, err := casesign.SignFile(p, settings.DefaultDir(), time.Now()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
	} else {
		var m casesign.Manifest
		_ = json.Unmarshal(sig.Manifest, &m)
		writeJSON(w, http.StatusOK, map[string]any{"signed": true, "key_id": m.KeyID, "signed_at": m.CreatedAt})
	}
}
