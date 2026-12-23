// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Saved cases: every finished scan is stored as a JSON report (0600) so a
// person can be re-opened later and two runs compared to see what changed.

var caseIDRe = regexp.MustCompile(`^\d{8}_\d{6}_[0-9a-f]{8}$`)

type caseStore struct {
	dir string

	mu    sync.Mutex
	index map[string]indexed // case file path -> summary read when the file had this mtime and size
}

// indexed is one cached list row; it is reused only while the file's mtime and size are unchanged.
type indexed struct {
	mtime time.Time
	size  int64
	info  caseInfo
}

// DefaultCaseDir picks the per-user data directory for saved cases.
func DefaultCaseDir() string {
	if d := os.Getenv("ARGUS_CASES"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "argus", "cases")
	}
	return ""
}

func (c *caseStore) save(rep *models.Report) string {
	if c == nil || c.dir == "" {
		return ""
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "[!] cases:", err)
		return ""
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	id := rep.StartedAt.Format("20060102_150405") + "_" + hex.EncodeToString(b)
	data, err := json.Marshal(rep)
	if err != nil {
		return ""
	}
	if err := writeFileAtomic(filepath.Join(c.dir, id+".json"), data); err != nil {
		fmt.Fprintln(os.Stderr, "[!] cases:", err)
		return ""
	}
	return id
}

// writeFileAtomic writes next to the target and renames, so a crash or a second writer never leaves a half-written case (0600).
func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".case-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0o600)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// update rewrites an existing case (used when notes change). The caller holds the scan's lock, so the report is not
// changing while it is written. A case that was deleted in the meantime is not brought back.
func (c *caseStore) update(id string, rep *models.Report) error {
	if c == nil || c.dir == "" || id == "" {
		return nil // saving is off for this run: nothing to rewrite
	}
	if !caseIDRe.MatchString(id) {
		return fmt.Errorf("bad case id")
	}
	path := filepath.Join(c.dir, id+".json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("the saved case is gone: %w", err)
	}
	data, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// SaveCase stores a report as a new case in dir and returns its id (used by the demo command).
func SaveCase(dir string, rep *models.Report) string { return (&caseStore{dir: dir}).save(rep) }

type caseInfo struct {
	ID         string   `json:"id"`
	At         string   `json:"at"`
	Title      string   `json:"title"`
	Findings   int      `json:"findings"`
	Identities int      `json:"identities"`
	Best       string   `json:"best,omitempty"`
	Size       int64    `json:"size,omitempty"`
	Kinds      []string `json:"kinds,omitempty"`
}

// targetKinds names which kinds of identifier a case was started from.
func targetKinds(t models.Target) []string {
	var k []string
	add := func(v, name string) {
		if v != "" {
			k = append(k, name)
		}
	}
	add(t.FullName, "name")
	add(t.Username, "username")
	add(t.Alias, "alias")
	add(t.Email, "e-mail")
	add(t.Phone, "phone")
	add(t.Domain, "domain")
	add(t.IP, "IP")
	add(t.ASN, "ASN")
	add(t.Wallet, "wallet")
	add(t.Company, "company")
	return k
}

func targetTitle(t models.Target) string {
	var parts []string
	for _, v := range []string{t.FullName, t.Username, t.Email, t.Phone, t.Domain, t.IP, t.Company, t.Alias, t.ASN, t.Wallet} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " · ")
}

func (c *caseStore) list() []caseInfo {
	out := []caseInfo{}
	if c == nil || c.dir == "" {
		return out
	}
	ents, err := os.ReadDir(c.dir)
	if err != nil {
		return out
	}
	type entry struct {
		id string
		e  os.DirEntry
	}
	names := []entry{}
	for _, e := range ents {
		if n := strings.TrimSuffix(e.Name(), ".json"); !e.IsDir() && n != e.Name() && caseIDRe.MatchString(n) {
			names = append(names, entry{n, e})
		}
	}
	sort.Slice(names, func(i, j int) bool { return names[i].id > names[j].id })
	if len(names) > 2000 {
		names = names[:2000]
	}
	c.mu.Lock()
	old := c.index
	c.mu.Unlock()
	fresh := make(map[string]indexed, len(names))
	for _, n := range names {
		path := filepath.Join(c.dir, n.id+".json")
		st, err := n.e.Info()
		if err != nil {
			continue
		}
		if ix, ok := old[path]; ok && ix.size == st.Size() && ix.mtime.Equal(st.ModTime()) {
			fresh[path] = ix
			out = append(out, ix.info)
			continue
		}
		rep, err := c.load(n.id)
		if err != nil {
			continue
		}
		ci := caseInfo{ID: n.id, At: rep.StartedAt.Format(time.RFC3339), Title: targetTitle(rep.Target), Findings: len(rep.Hits()), Identities: len(rep.Identities), Kinds: targetKinds(rep.Target), Size: st.Size()}
		if len(rep.Identities) > 0 {
			ci.Best = rep.Identities[0].Label
		}
		fresh[path] = indexed{mtime: st.ModTime(), size: st.Size(), info: ci}
		out = append(out, ci)
	}
	c.mu.Lock()
	c.index = fresh // entries of deleted or renamed files drop out here
	c.mu.Unlock()
	return out
}

func (c *caseStore) load(id string) (*models.Report, error) {
	if !caseIDRe.MatchString(id) {
		return nil, fmt.Errorf("bad case id")
	}
	data, err := os.ReadFile(filepath.Join(c.dir, id+".json"))
	if err != nil {
		return nil, err
	}
	var rep models.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

func (c *caseStore) remove(id string) error {
	if !caseIDRe.MatchString(id) {
		return fmt.Errorf("bad case id")
	}
	return os.Remove(filepath.Join(c.dir, id+".json"))
}

func (s *Server) handleCases(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.cases.list())
}

func (s *Server) handleCaseGet(w http.ResponseWriter, r *http.Request) {
	rep, err := s.cases.load(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such case")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleCaseDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.cases.remove(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusNotFound, "no such case")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleNotes stores one analyst note on a finished scan and rewrites the saved
// case, so notes travel with the case and appear in the reports.
func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	var req struct {
		Key  string `json:"key"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || req.Key == "" || len(req.Key) > 300 || len(req.Text) > 4000 {
		writeErr(w, http.StatusBadRequest, "bad note")
		return
	}
	sc.mu.Lock()
	rep := sc.report
	if rep == nil {
		sc.mu.Unlock()
		writeErr(w, http.StatusConflict, "notes can be added when the scan has finished")
		return
	}
	// copy on write: a reader that already holds the old map (an export in progress) never sees it change
	notes := make(map[string]string, len(rep.Notes)+1)
	for k, v := range rep.Notes {
		notes[k] = v
	}
	if strings.TrimSpace(req.Text) == "" {
		delete(notes, req.Key)
	} else if len(notes) < 300 || notes[req.Key] != "" {
		notes[req.Key] = req.Text
	} else {
		sc.mu.Unlock()
		writeErr(w, http.StatusConflict, "at most 300 notes can be kept")
		return
	}
	old := rep.Notes
	rep.Notes = notes
	if err := s.cases.update(sc.caseID, rep); err != nil {
		rep.Notes = old
		sc.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "could not save the case: "+err.Error())
		return
	}
	sc.refreshDoneLocked()
	sc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleCaseOpen re-creates a finished scan from a saved case so the whole UI
// (tabs, exports, pictures) works on it exactly as on a live scan.
func (s *Server) handleCaseOpen(w http.ResponseWriter, r *http.Request) {
	// A case that is already open is not loaded again: a second copy would cost memory and would not see the notes
	// written in the first (both would save the case file, the last one winning).
	if sc, ok := s.mgr.openCase(r.PathValue("id")); ok {
		writeJSON(w, http.StatusOK, map[string]string{"id": sc.ID})
		return
	}
	rep, err := s.cases.load(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such case")
		return
	}
	sc := s.mgr.restore(rep, r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]string{"id": sc.ID})
}

// openCase returns the finished scan that already holds this saved case, if the manager still keeps it.
func (m *manager) openCase(caseID string) (*scan, bool) {
	m.mu.Lock()
	scans := make([]*scan, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- { // newest first
		if sc := m.scans[m.order[i]]; sc != nil {
			scans = append(scans, sc)
		}
	}
	m.mu.Unlock()
	for _, sc := range scans {
		sc.mu.Lock()
		ok := sc.caseID == caseID && sc.report != nil && sc.state != stateRunning
		sc.mu.Unlock()
		if ok {
			return sc, true
		}
	}
	return nil, false
}

// restore builds a finished scan whose event log replays a saved report.
func (m *manager) restore(rep *models.Report, caseID ...string) *scan {
	sc := &scan{ID: newID(), Created: rep.StartedAt, state: stateDone, notify: make(chan struct{}), progress: map[string][2]int{},
		Target: rep.Target, report: rep}
	if len(caseID) > 0 {
		sc.caseID = caseID[0] // set before the scan is visible to other requests
	}
	for _, f := range rep.Findings {
		sc.events = append(sc.events, event{Type: "finding", Data: f})
		sc.hits++
		for _, ent := range f.Entities {
			if ent.Type == models.EntImage {
				m.addImage(ent.Value)
			}
		}
	}
	for _, p := range rep.Photos {
		m.addImage(p.URL)
	}
	if len(rep.Identities) > 0 {
		sc.events = append(sc.events, event{Type: "identities", Data: map[string]any{
			"identities": rep.Identities, "ambiguity": rep.Ambiguity, "same_name": 0, "target": rep.Target}})
	}
	summary := *rep
	summary.Findings = nil
	sc.events = append(sc.events, event{Type: "done", Data: summary})
	m.mu.Lock()
	m.scans[sc.ID] = sc
	m.order = append(m.order, sc.ID)
	m.evictLocked()
	m.mu.Unlock()
	return sc
}
