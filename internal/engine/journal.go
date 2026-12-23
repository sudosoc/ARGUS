// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/dossier"
	"github.com/sudosoc/argus/internal/insights"
	"github.com/sudosoc/argus/internal/leads"
	"github.com/sudosoc/argus/internal/models"
)

// The run journal is step one of checkpoint/resume. While a run is going, every kept finding is appended to a file next to the
// saved cases, so a crash, a closed terminal, an out-of-memory kill or a power cut loses at most the last second of work. When the
// server next starts, an unfinished journal is turned into an ordinary case (Salvage) that says plainly it was interrupted.
//
// What this is not: a resume. Nothing is sent to any site by recovering a journal, and a recovered case is never continued by
// itself. Only first-pass and following-round findings are journaled; what the later stages add (page reads of the enrichers,
// pictures, locations) is not, because those stages work on the whole case.
//
// The files hold raw findings, so they sit where cases sit, with the same modes (0700 directory, 0600 files), and are removed
// when the case is saved (or the journal salvaged). A journal older than JournalMaxAge is deleted.

const (
	journalFile = "journal.jsonl"
	journalMeta = "run.json"
	journalLive = "alive"
	// JournalMaxAge is how long an unrecovered journal is kept.
	JournalMaxAge = 7 * 24 * time.Hour
	// JournalStale is how long without a heartbeat before a journal counts as abandoned. The writer touches it every 5 s.
	JournalStale = 30 * time.Second
)

// JournalMeta describes the run a journal belongs to. It never holds keys, proxies or settings.
type JournalMeta struct {
	ID      string        `json:"id"`
	Version string        `json:"version"`
	Commit  string        `json:"commit,omitempty"`
	Target  models.Target `json:"target"`
	Started time.Time     `json:"started"`
	PID     int           `json:"pid"`
}

type journalRec struct {
	K string          `json:"k"`           // s = collector started, f = finding kept, d = collector done
	M string          `json:"m,omitempty"` // module
	V string          `json:"v,omitempty"` // via
	T time.Time       `json:"t"`
	F json.RawMessage `json:"f,omitempty"`
}

type journalItem struct {
	b    []byte
	sync bool
}

// Journal is the writer. A nil *Journal is valid and does nothing, so callers need no checks.
type Journal struct {
	dir  string
	ch   chan journalItem
	done chan struct{}

	mu     sync.Mutex
	closed bool
}

// OpenJournal creates <root>/.running/<id>/ (0700) and starts the writer.
func OpenJournal(root string, meta JournalMeta) (*Journal, error) {
	if root == "" || meta.ID == "" || strings.ContainsAny(meta.ID, `/\.`) {
		return nil, errors.New("journal: bad location")
	}
	dir := filepath.Join(root, ".running", meta.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if meta.Started.IsZero() {
		meta.Started = time.Now().UTC()
	}
	if meta.PID == 0 {
		meta.PID = os.Getpid()
	}
	meta.Version = Version
	meta.Commit = Commit
	mb, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if err := atomicWrite(filepath.Join(dir, journalMeta), mb); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, journalFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	j := &Journal{dir: dir, ch: make(chan journalItem, 4096), done: make(chan struct{})}
	touch(filepath.Join(dir, journalLive))
	go j.write(f)
	return j, nil
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func touch(path string) {
	now := time.Now()
	if os.Chtimes(path, now, now) != nil {
		_ = os.WriteFile(path, nil, 0o600)
	}
}

// write is the one writer: it flushes every second, syncs to disk when a collector finishes and every five seconds, and keeps the
// heartbeat file fresh.
func (j *Journal) write(f *os.File) {
	defer close(j.done)
	bw := bufio.NewWriterSize(f, 64<<10)
	flush := time.NewTicker(time.Second)
	defer flush.Stop()
	lastSync := time.Now()
	sync := func() {
		_ = bw.Flush()
		_ = f.Sync()
		lastSync = time.Now()
		touch(filepath.Join(j.dir, journalLive))
	}
	for {
		select {
		case it, ok := <-j.ch:
			if !ok {
				sync()
				_ = f.Close()
				return
			}
			_, _ = bw.Write(it.b)
			if it.sync {
				sync()
			}
		case <-flush.C:
			_ = bw.Flush()
			if time.Since(lastSync) >= 5*time.Second {
				sync()
			}
		}
	}
}

func (j *Journal) put(rec journalRec, sync bool) {
	if j == nil {
		return
	}
	rec.T = time.Now().UTC()
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	b = append(b, '\n')
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return
	}
	j.ch <- journalItem{b, sync}
}

// Start records that a collector began.
func (j *Journal) Start(module, via string) { j.put(journalRec{K: "s", M: module, V: via}, false) }

// Kept records one kept finding. It marshals at once, because the engine keeps changing the finding's maps afterwards.
func (j *Journal) Kept(f models.Finding) {
	if j == nil {
		return
	}
	fb, err := json.Marshal(f)
	if err != nil {
		return
	}
	j.put(journalRec{K: "f", M: f.Module, V: f.Via, F: fb}, false)
}

// Done records that a collector finished and forces the journal to disk.
func (j *Journal) Done(module, via string) { j.put(journalRec{K: "d", M: module, V: via}, true) }

// Close stops the writer after everything queued is on disk. With remove the journal is deleted (the case was saved).
func (j *Journal) Close(remove bool) {
	if j == nil {
		return
	}
	j.mu.Lock()
	if !j.closed {
		j.closed = true
		close(j.ch)
	}
	j.mu.Unlock()
	<-j.done
	if remove {
		_ = os.RemoveAll(j.dir)
	}
}

// ------------------------------------------------------------------ reading

// JournalInfo says what a journal held.
type JournalInfo struct {
	Meta       JournalMeta
	Findings   int
	Started    int // collectors that began
	Finished   int // collectors that finished
	Last       time.Time
	TornLines  int // lines that could not be read (a torn last line is normal after a crash)
	Heartbeat  time.Time
	Abandoned  bool
	TooOld     bool
	ModulesCut []string // collectors that began and did not finish
}

// ReadJournal rebuilds the partial report from a journal directory. It tolerates a torn last line and any unreadable line.
func ReadJournal(dir string) (*models.Report, JournalInfo, error) {
	var info JournalInfo
	mb, err := os.ReadFile(filepath.Join(dir, journalMeta))
	if err != nil {
		return nil, info, err
	}
	if err := json.Unmarshal(mb, &info.Meta); err != nil {
		return nil, info, fmt.Errorf("journal metadata: %w", err)
	}
	if st, err := os.Stat(filepath.Join(dir, journalLive)); err == nil {
		info.Heartbeat = st.ModTime()
	} else {
		info.Heartbeat = info.Meta.Started
	}
	info.Abandoned = time.Since(info.Heartbeat) > JournalStale
	info.TooOld = time.Since(info.Heartbeat) > JournalMaxAge
	data, err := os.ReadFile(filepath.Join(dir, journalFile))
	if err != nil && !os.IsNotExist(err) {
		return nil, info, err
	}
	rep := &models.Report{Tool: ToolName, Version: info.Meta.Version, Target: info.Meta.Target, StartedAt: info.Meta.Started}
	type key struct{ m, v string }
	started := map[key]time.Time{}
	finished := map[key]time.Time{}
	var order []key
	counts := map[key][2]int{} // kept, found
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r journalRec
		if json.Unmarshal(line, &r) != nil {
			info.TornLines++
			continue
		}
		if r.T.After(info.Last) {
			info.Last = r.T
		}
		k := key{r.M, r.V}
		switch r.K {
		case "s":
			if _, ok := started[k]; !ok {
				started[k] = r.T
				order = append(order, k)
			}
		case "d":
			finished[k] = r.T
		case "f":
			var f models.Finding
			if json.Unmarshal(r.F, &f) != nil {
				info.TornLines++
				continue
			}
			if _, ok := started[k]; !ok {
				started[k] = f.Timestamp
				order = append(order, k)
			}
			c := counts[k]
			c[0]++
			if f.Status == models.StatusFound {
				c[1]++
			}
			counts[k] = c
			rep.Findings = append(rep.Findings, f)
		}
	}
	info.Findings = len(rep.Findings)
	for _, k := range order {
		run := models.ModuleRun{Name: k.m, Via: k.v, StartedAt: started[k], Checked: counts[k][0], Found: counts[k][1]}
		if end, ok := finished[k]; ok {
			info.Finished++
			run.DurationMS = end.Sub(started[k]).Milliseconds()
		} else {
			run.Error = "interrupted: the run ended before this collector finished; what it had found is kept"
			info.ModulesCut = append(info.ModulesCut, k.m)
		}
		rep.Modules = append(rep.Modules, run)
	}
	info.Started = len(order)
	sort.Strings(info.ModulesCut)
	rep.Interrupted = true
	rep.FinishedAt = info.Last
	if rep.FinishedAt.IsZero() {
		rep.FinishedAt = info.Heartbeat
	}
	rep.Skipped = append(rep.Skipped, fmt.Sprintf("recovered: the run stopped unexpectedly (crash, kill or power cut) at %s. %d collectors had finished and %d had been cut short; %d findings had been kept. People, correlations and insights were rebuilt from those findings without sending anything; pictures, locations, page readers that run at the end and the archive history were not run. Run the search again to complete it.",
		rep.FinishedAt.Format("2006-01-02 15:04 UTC"), info.Finished, len(info.ModulesCut), info.Findings))
	return rep, info, nil
}

// Salvage runs the stages that need no network over a recovered report, so the case opens with people, accounts and insights
// rather than a bare list. Nothing is sent anywhere.
func Salvage(rep *models.Report) {
	e := New(Config{}, nil)
	dedupeSiteFamilies(rep)
	rep.Entities = collectEntities(rep)
	collectPosts(rep)
	e.evidenceStage(rep)
	e.identityStage(rep)
	e.attributionStage(rep)
	e.emailPatternStage(rep)
	e.cloneStage(rep)
	e.timelineStage(rep)
	e.accountStage(rep)
	e.correlateStage(rep)
	e.inferStage(rep)
	rep.Entities = collectEntities(rep)
	rep.ManualLeads = leads.Build(rep.Target)
	checks := 0
	for _, m := range rep.Modules {
		checks += m.Checked
	}
	if cov := models.CoverageOf(checks, rep.Failures); cov.Failed > 0 {
		rep.Coverage = &cov
	}
	rep.Settings = map[string]string{"recovered": "true"}
	rep.Insights = insights.Build(rep)
	rep.Analysis = insights.BuildAnalysis(rep)
	rep.Dossiers = dossier.Build(rep)
	sort.SliceStable(rep.Findings, func(a, b int) bool {
		fa, fb := rep.Findings[a], rep.Findings[b]
		if ra, rb := statusRank(fa.Status), statusRank(fb.Status); ra != rb {
			return ra < rb
		}
		if fa.Module != fb.Module {
			return fa.Module < fb.Module
		}
		return strings.ToLower(fa.Source) < strings.ToLower(fb.Source)
	})
	rep.Integrity = digest(rep)
}

// UnfinishedJournals lists the journals under root that belong to no running scan: heartbeat older than JournalStale and not this
// process's own id in live. Journals past JournalMaxAge are removed without being read.
func UnfinishedJournals(root string, live func(id string) bool) []string {
	ents, err := os.ReadDir(filepath.Join(root, ".running"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || (live != nil && live(e.Name())) {
			continue
		}
		dir := filepath.Join(root, ".running", e.Name())
		hb := dir + string(filepath.Separator) + journalLive
		st, err := os.Stat(hb)
		if err != nil {
			st, err = os.Stat(dir)
			if err != nil {
				continue
			}
		}
		age := time.Since(st.ModTime())
		if age > JournalMaxAge {
			_ = os.RemoveAll(dir)
			continue
		}
		if age > JournalStale {
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

// RemoveJournal deletes one journal directory returned by UnfinishedJournals.
func RemoveJournal(dir string) {
	if filepath.Base(filepath.Dir(dir)) == ".running" {
		_ = os.RemoveAll(dir)
	}
}
