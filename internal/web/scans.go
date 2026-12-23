// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/files"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/social"
	"github.com/sudosoc/argus/internal/output"
	"github.com/sudosoc/argus/internal/plan"
)

const (
	stateRunning   = "running"
	stateDone      = "done"
	stateCancelled = "cancelled"
	stateFailed    = "failed"
)

// event is one entry of a scan's append-only log, streamed to browsers via SSE.
type event struct {
	Type string `json:"type"` // finding | done | error
	Data any    `json:"data"`
}

// scan is one run of the engine plus everything the UI needs to follow it.
type scan struct {
	ID      string
	Target  models.Target
	Created time.Time

	mu        sync.Mutex
	state     string
	errMsg    string
	events    []event
	notify    chan struct{} // closed and replaced whenever events grows
	progress  map[string][2]int
	live      map[string]engine.ModuleLive // what each collector is doing right now
	hits      int
	report    *models.Report
	caseID    string            // saved case file this scan belongs to
	all       []models.Finding  // positive findings so far, for live identity resolution
	idents    []models.Identity // the latest resolved people while the scan runs
	cancel    context.CancelFunc
	liveIdent int // 1 + index in events of the latest live identities event, 0 = none (see pushIdentities)
}

func (sc *scan) push(ev event) {
	sc.mu.Lock()
	sc.events = append(sc.events, ev)
	close(sc.notify)
	sc.notify = make(chan struct{})
	sc.mu.Unlock()
}

// pushIdentities adds a live "identities" event and empties the payload of the previous live one. The browser only uses the
// latest, so a long scan no longer keeps (and replays on every reload) hundreds of full copies; the slot and its id stay,
// so Last-Event-ID keeps counting correctly and handleEvents skips the empty ones.
func (sc *scan) pushIdentities(data any) {
	sc.mu.Lock()
	if i := sc.liveIdent - 1; i >= 0 && i < len(sc.events) {
		sc.events[i].Data = nil
	}
	sc.events = append(sc.events, event{Type: "identities", Data: data})
	sc.liveIdent = len(sc.events)
	close(sc.notify)
	sc.notify = make(chan struct{})
	sc.mu.Unlock()
}

// refreshDoneLocked rewrites the stored closing event (and the last identities event) from the current report, so a page
// reload replays the notes, the hypothesis board and the identities as they are now. The caller holds sc.mu.
func (sc *scan) refreshDoneLocked() {
	if sc.report == nil {
		return
	}
	doneAt, identAt := -1, -1
	for i := len(sc.events) - 1; i >= 0 && (doneAt < 0 || identAt < 0); i-- {
		switch sc.events[i].Type {
		case "done":
			if doneAt < 0 {
				doneAt = i
			}
		case "identities":
			if identAt < 0 {
				identAt = i
			}
		}
	}
	if doneAt >= 0 {
		sum := *sc.report
		sum.Findings = nil
		sc.events[doneAt].Data = sum
	}
	if identAt >= 0 && sc.events[identAt].Data != nil {
		sc.events[identAt].Data = map[string]any{"identities": sc.report.Identities, "ambiguity": sc.report.Ambiguity,
			"same_name": 0, "target": sc.report.Target}
	}
}

// finish records the final state and appends the closing event in one critical
// section, so a streaming client can never observe "finished" without also
// being able to read the final event.
func (sc *scan) finish(state, errMsg string, rep *models.Report, ev event) {
	sc.mu.Lock()
	sc.state, sc.errMsg, sc.report = state, errMsg, rep
	sc.events = append(sc.events, ev)
	close(sc.notify)
	sc.notify = make(chan struct{})
	sc.mu.Unlock()
}

func (sc *scan) setLive(l engine.ModuleLive) {
	sc.mu.Lock()
	sc.live[l.Name] = l
	sc.mu.Unlock()
}

func (sc *scan) setProgress(module string, done, total int) {
	sc.mu.Lock()
	sc.progress[module] = [2]int{done, total}
	sc.mu.Unlock()
}

// snapshot is a consistent copy of the mutable parts of a scan.
type snapshot struct {
	events   []event
	notify   chan struct{}
	progress map[string][2]int
	live     map[string]engine.ModuleLive
	state    string
}

func (sc *scan) snapshotFrom(idx int) snapshot {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	s := snapshot{notify: sc.notify, state: sc.state, progress: make(map[string][2]int, len(sc.progress))}
	if idx < len(sc.events) {
		s.events = append([]event(nil), sc.events[idx:]...)
	}
	for k, v := range sc.progress {
		s.progress[k] = v
	}
	s.live = make(map[string]engine.ModuleLive, len(sc.live))
	for k, v := range sc.live {
		s.live[k] = v
	}
	return s
}

// Summary is the list/detail representation sent to the browser.
type Summary struct {
	ID       string            `json:"id"`
	State    string            `json:"state"`
	Error    string            `json:"error,omitempty"`
	Target   models.Target     `json:"target"`
	Created  time.Time         `json:"created"`
	Hits     int               `json:"hits"`
	Progress map[string][2]int `json:"progress"`
	Case     string            `json:"case,omitempty"` // the saved case file of a finished scan (reopened after a restart)
}

func (sc *scan) summary() Summary {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	p := make(map[string][2]int, len(sc.progress))
	for k, v := range sc.progress {
		p[k] = v
	}
	return Summary{ID: sc.ID, State: sc.state, Error: sc.errMsg, Target: sc.Target,
		Created: sc.Created, Hits: sc.hits, Progress: p, Case: sc.caseID}
}

func (sc *scan) finished() bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.state != stateRunning
}

// ScanRequest is the JSON body of POST /api/scans. Only a safe subset of the
// engine options is exposed to the browser; paths and external-tool settings
// stay under the operator's command-line control.
type ScanRequest struct {
	FullName        string   `json:"full_name"`
	Username        string   `json:"username"`
	Email           string   `json:"email"`
	Phone           string   `json:"phone"`
	Domain          string   `json:"domain"`
	IP              string   `json:"ip"`
	Company         string   `json:"company"`
	Location        string   `json:"location"`
	Alias           string   `json:"alias"`
	Notes           string   `json:"notes"`
	ASN             string   `json:"asn"`
	Wallet          string   `json:"wallet"`
	Coords          string   `json:"coords"`
	DateFrom        string   `json:"date_from"`
	DateTo          string   `json:"date_to"`
	Files           []string `json:"files"` // ids returned by POST /api/uploads
	Modules         []string `json:"modules"`
	Goal            string   `json:"goal"` // the question being answered (internal/plan); recorded in the report
	Aggressive      bool     `json:"aggressive"`
	Browser         bool     `json:"browser"`
	NoFollowPosts   bool     `json:"no_follow_posts"` // do not copy the posts of the found accounts
	NameModules     []string `json:"name_modules"`    // collectors ticked to search a name the run finds (plan.NamePivotModules only)
	Verify          bool     `json:"verify"`
	SiteTier        string   `json:"site_tier"` // quick | core | extended | wide | all
	Derive          bool     `json:"derive"`
	NoPivot         bool     `json:"no_pivot"`
	Discover        bool     `json:"discover"`         // automatic discovery (adaptive depth, approval for unconfirmed leads)
	DiscoverMinutes int      `json:"discover_minutes"` // time allowed for the following rounds (0 = no limit)
	Proxies         []string `json:"proxies"`
	// RetrySites re-runs only these username sites (the checks that failed for a transient reason in an earlier run).
	RetrySites []string `json:"retry_sites"`
}

var (
	errBusy    = errors.New("too many scans running; wait for one to finish or cancel it")
	errNoInput = errors.New("provide at least one identifier")
)

// manager owns all scans of the server.
type manager struct {
	base       app.Options
	maxRunning int
	maxKept    int
	reportDir  string
	cases      *caseStore

	mu       sync.Mutex
	scans    map[string]*scan
	order    []string // creation order
	root     context.Context
	updating bool // an update of ARGUS runs: no investigation may start (update.go)

	imgMu  sync.Mutex
	images map[string]uint64 // picture URLs discovered by scans: the only ones the image proxy will fetch (value = last time added)
	imgSeq uint64

	recMu   sync.Mutex // one recovery sweep at a time
	recLast time.Time  // when the last sweep ran
}

// runningCount is the number of investigations that have not finished.
func (m *manager) runningCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runningLocked()
}

func (m *manager) runningLocked() int {
	n := 0
	for _, s := range m.scans {
		if !s.finished() {
			n++
		}
	}
	return n
}

// blockForUpdate stops new investigations from starting, unless one is running (then it returns how many and false).
// The check and the block happen under one lock, so no investigation can slip in between.
func (m *manager) blockForUpdate() (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := m.runningLocked(); n > 0 {
		return n, false
	}
	m.updating = true
	return 0, true
}

func (m *manager) isUpdating() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updating
}

func (m *manager) unblockForUpdate() {
	m.mu.Lock()
	m.updating = false
	m.mu.Unlock()
}

// maxImages bounds the set of pictures the proxy may serve. At the limit the oldest tenth is forgotten, so the pictures of
// new investigations are always known and a long-running server never refuses them.
const maxImages = 5000

// addImage records a discovered picture URL so the proxy may serve it.
func (m *manager) addImage(u string) {
	m.imgMu.Lock()
	defer m.imgMu.Unlock()
	if m.images == nil {
		m.images = map[string]uint64{}
	}
	if _, known := m.images[u]; !known && len(m.images) >= maxImages {
		type kv struct {
			u string
			n uint64
		}
		all := make([]kv, 0, len(m.images))
		for k, v := range m.images {
			all = append(all, kv{k, v})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].n < all[j].n })
		for _, e := range all[:maxImages/10] {
			delete(m.images, e.u)
		}
	}
	m.imgSeq++
	m.images[u] = m.imgSeq
}

func (m *manager) knownImage(u string) bool {
	m.imgMu.Lock()
	defer m.imgMu.Unlock()
	_, ok := m.images[u]
	return ok
}

func newManager(root context.Context, base app.Options, maxRunning int, reportDir string) *manager {
	return &manager{base: base, maxRunning: maxRunning, maxKept: 50, reportDir: reportDir,
		scans: map[string]*scan{}, root: root}
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func validateRequest(r *ScanRequest) error {
	r.Notes = strings.TrimSpace(r.Notes)
	if len(r.Notes) > 30000 {
		return errors.New("pasted text too long (max 30000 characters)")
	}
	for _, f := range []*string{&r.FullName, &r.Username, &r.Email, &r.Phone, &r.Domain, &r.IP, &r.Company, &r.Location, &r.Alias, &r.ASN, &r.Wallet, &r.Coords, &r.DateFrom, &r.DateTo} {
		*f = strings.TrimSpace(*f)
		if len(*f) > 200 {
			return errors.New("field too long (max 200 characters)")
		}
	}
	if len(r.Files) > 20 {
		return errors.New("too many files (max 20)")
	}
	for _, id := range r.Files {
		if files.Lookup(id) == nil {
			return errors.New("an uploaded file is no longer available; upload it again")
		}
	}
	if len(r.Proxies) > 50 {
		return errors.New("too many proxies")
	}
	if r.FullName == "" && r.Username == "" && r.Email == "" && r.Phone == "" && r.Domain == "" && r.IP == "" && r.Company == "" && r.Alias == "" && r.ASN == "" && r.Wallet == "" && r.Notes == "" && len(r.Files) == 0 && r.Coords == "" {
		return errNoInput
	}
	return nil
}

// prepare validates the request and builds the engine that would run it.
func (m *manager) prepare(req *ScanRequest) (models.Target, *app.Built, error) {
	if err := validateRequest(req); err != nil {
		return models.Target{}, nil, err
	}

	// Validate/normalise the identifiers up front so mistakes (a malformed
	// domain or IP) are reported to the form instead of failing the run later.
	probe := models.Target{FullName: req.FullName, Username: req.Username, Email: req.Email, Phone: req.Phone,
		Domain: req.Domain, IP: req.IP, Company: req.Company, Location: req.Location,
		Alias: req.Alias, ASN: req.ASN, Wallet: req.Wallet, Notes: req.Notes,
		Coords: req.Coords, DateFrom: req.DateFrom, DateTo: req.DateTo, Files: req.Files}
	if err := engine.Enrich(&probe, req.Derive || req.Aggressive, 6); err != nil { // the same rule as the real run, so the plan lists the collectors a derived handle unlocks
		return probe, nil, err
	}

	opts := m.base
	opts.Modules = req.Modules
	opts.Verify = req.Verify
	if req.SiteTier != "" {
		opts.SiteTier = social.ParseLevel(req.SiteTier)
	}
	opts.Derive = req.Derive
	opts.NoPivot = req.NoPivot
	if req.Discover && !req.NoPivot {
		opts.Discover = true
		opts.DiscoverBudget = time.Duration(min(max(req.DiscoverMinutes, 0), 240)) * time.Minute
	}
	opts.Aggressive = req.Aggressive
	opts.Browser = req.Browser || m.base.Browser // the form option, or -browser given when the server was started
	opts.NoFollowPosts = req.NoFollowPosts || m.base.NoFollowPosts
	for _, n := range req.NameModules {
		if slices.Contains(plan.NamePivotModules, n) && !slices.Contains(opts.NameModules, n) {
			opts.NameModules = append(opts.NameModules, n)
		}
	}
	if len(req.RetrySites) > 0 {
		if len(req.RetrySites) > 20000 {
			return probe, nil, errors.New("too many sites to retry")
		}
		opts.OnlySites = req.RetrySites
		opts.AllSites = true // a retry names its sites; none is dropped by the tier or the disabled list
	}
	if len(req.Proxies) > 0 {
		opts.Proxies = req.Proxies
	}
	built, err := app.Build(opts)
	return probe, built, err
}

func (m *manager) start(req ScanRequest) (*scan, error) {
	probe, built, err := m.prepare(&req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	running := 0
	for _, s := range m.scans {
		if !s.finished() {
			running++
		}
	}
	if m.updating {
		m.mu.Unlock()
		return nil, errUpdating
	}
	if running >= m.maxRunning {
		m.mu.Unlock()
		return nil, errBusy
	}
	ctx, cancel := context.WithCancel(m.root)
	sc := &scan{
		ID: newID(), Created: time.Now().UTC(), state: stateRunning, cancel: cancel,
		notify: make(chan struct{}), progress: map[string][2]int{}, live: map[string]engine.ModuleLive{},
		Target: models.Target{FullName: req.FullName, Username: req.Username, Email: req.Email, Phone: req.Phone,
			Domain: req.Domain, IP: req.IP, Company: req.Company, Location: req.Location,
			Alias: req.Alias, ASN: req.ASN, Wallet: req.Wallet, Notes: req.Notes,
			Coords: req.Coords, DateFrom: req.DateFrom, DateTo: req.DateTo, Files: req.Files},
	}
	m.scans[sc.ID] = sc
	m.order = append(m.order, sc.ID)
	m.evictLocked()
	m.mu.Unlock()

	eng := built.Engine
	if req.Goal != "" {
		if eng.Meta == nil {
			eng.Meta = map[string]string{}
		}
		eng.Meta["goal"] = plan.GoalByID(req.Goal).ID
	}
	eng.OnProgress = sc.setProgress
	eng.OnModule = sc.setLive
	m.recoverJournals() // a run that died earlier becomes a case before this one starts
	if m.cases != nil && m.cases.dir != "" && os.Getenv("ARGUS_NO_JOURNAL") != "1" {
		// The run journal keeps what was found if the process dies (engine/journal.go). Local only, same place and modes as cases.
		if j, jerr := engine.OpenJournal(m.cases.dir, engine.JournalMeta{ID: sc.ID, Target: sc.Target}); jerr == nil {
			eng.Journal = j
		} else {
			fmt.Fprintln(os.Stderr, "[!] run journal:", jerr)
		}
	}
	// Show every collector that will run from the first second, including those that
	// never report progress, so the live table is complete.
	if plan, _, perr := eng.Plan(probe); perr == nil {
		sc.mu.Lock()
		for _, s := range plan {
			if _, ok := sc.progress[s.Name()]; !ok {
				sc.progress[s.Name()] = [2]int{0, 0}
			}
			if _, ok := sc.live[s.Name()]; !ok {
				sc.live[s.Name()] = engine.ModuleLive{Name: s.Name(), State: "waiting"}
			}
		}
		sc.mu.Unlock()
	}
	eng.OnFinding = func(f models.Finding) {
		f.Details = maps.Clone(f.Details) // the engine writes to its own map after this call; live readers get a copy
		sc.mu.Lock()
		sc.hits++
		sc.all = append(sc.all, f)
		sc.mu.Unlock()
		for _, ent := range f.Entities {
			if ent.Type == models.EntImage {
				m.addImage(ent.Value)
			}
		}
		sc.push(event{Type: "finding", Data: f})
	}

	go liveIdentities(ctx, sc, probe)

	go func() {
		defer cancel()
		defer func() { // a panic in a late stage ends this investigation, not the server and every other one
			if r := recover(); r != nil {
				eng.Journal.Close(false) // keep it: the next start turns it into a case
				sc.finish(stateFailed, fmt.Sprint("internal error: ", r), nil, event{Type: "error", Data: map[string]string{"error": fmt.Sprint("internal error: ", r)}})
			}
		}()
		rep, err := eng.Run(ctx, sc.Target)
		if err != nil {
			eng.Journal.Close(true) // refused before collecting anything
			sc.finish(stateFailed, err.Error(), nil, event{Type: "error", Data: map[string]string{"error": err.Error()}})
			return
		}
		sc.mu.Lock()
		sc.caseID = m.cases.save(rep)
		saved := sc.caseID != "" || m.cases == nil || m.cases.dir == ""
		sc.mu.Unlock()
		eng.Journal.Close(saved) // the case is on disk: the journal has done its work (kept when saving failed)
		m.saveReportFiles(rep)
		summary := *rep
		summary.Findings = nil // hits were already streamed
		state := stateDone
		if rep.Interrupted {
			state = stateCancelled
		}
		sc.finish(state, "", rep, event{Type: "done", Data: summary})
	}()
	return sc, nil
}

// saveReport optionally persists finished reports (JSON/CSV/TXT, mode 0600).
func (m *manager) saveReportFiles(rep *models.Report) {
	if m.reportDir == "" {
		return
	}
	base := fmt.Sprintf("argus_%s", rep.StartedAt.Format("20060102_150405"))
	if _, err := output.Export(rep, m.reportDir, base, []string{"json", "csv", "txt"}); err != nil {
		fmt.Fprintln(os.Stderr, "[!] saving report:", err)
	}
}

// evictLocked drops the oldest finished scans beyond maxKept.
func (m *manager) evictLocked() {
	for len(m.order) > m.maxKept {
		dropped := false
		for i, id := range m.order {
			if m.scans[id].finished() {
				delete(m.scans, id)
				m.order = append(m.order[:i], m.order[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped {
			return
		}
	}
}

func (m *manager) get(id string) (*scan, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sc, ok := m.scans[id]
	return sc, ok
}

func (m *manager) list() []Summary {
	m.recoverJournals()
	m.mu.Lock()
	scans := make([]*scan, 0, len(m.scans))
	for _, s := range m.scans {
		scans = append(scans, s)
	}
	m.mu.Unlock()
	sort.Slice(scans, func(i, j int) bool { return scans[i].Created.After(scans[j].Created) })
	out := make([]Summary, len(scans))
	for i, s := range scans {
		out[i] = s.summary()
	}
	return out
}

// liveIdentities re-resolves identities every few seconds while a scan runs, so
// the browser shows who the findings add up to (and whether it is ambiguous)
// long before the scan ends. Pictures are not downloaded yet at this point, so
// picture-based links only appear in the final report.
func liveIdentities(ctx context.Context, sc *scan, t models.Target) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	last := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		sc.mu.Lock()
		n := len(sc.all)
		snap := append([]models.Finding(nil), sc.all...)
		sc.mu.Unlock()
		if n == last {
			continue
		}
		last = n
		res := identity.ResolveFindings(snap, t, nil)
		if len(res.Identities) == 0 {
			continue
		}
		sc.mu.Lock()
		sc.idents = res.Identities
		sc.mu.Unlock()
		sc.pushIdentities(map[string]any{
			"identities": res.Identities, "ambiguity": res.Note, "same_name": res.SameName, "target": t,
		})
	}
}

// drain waits, up to limit, for running investigations to finish after the server was asked to stop; their context is the server's,
// so they are already ending and saving what they collected.
func (m *manager) drain(limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		running := 0
		for _, s := range m.scans {
			if !s.finished() {
				running++
			}
		}
		m.mu.Unlock()
		if running == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// recoverJournals turns every run journal that belongs to no running scan (the process died, was killed or lost power) into an
// ordinary case that says it was interrupted. It is local and sends nothing; it runs at most every ten seconds.
func (m *manager) recoverJournals() {
	if m.cases == nil || m.cases.dir == "" {
		return
	}
	m.recMu.Lock()
	defer m.recMu.Unlock()
	if time.Since(m.recLast) < 10*time.Second {
		return
	}
	m.recLast = time.Now()
	live := func(id string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		s := m.scans[id]
		return s != nil && !s.finished()
	}
	for _, dir := range engine.UnfinishedJournals(m.cases.dir, live) {
		rep, info, err := engine.ReadJournal(dir)
		if err != nil || info.Findings == 0 {
			engine.RemoveJournal(dir) // nothing was kept, or it cannot be read: there is nothing to save
			continue
		}
		engine.Salvage(rep)
		if id := m.cases.save(rep); id != "" {
			engine.RemoveJournal(dir)
			fmt.Fprintf(os.Stderr, "[i] recovered an interrupted investigation as case %s (%d findings)\n", id, info.Findings)
		}
	}
}
