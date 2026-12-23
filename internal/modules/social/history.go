// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// Site history.
//
// Some sites answer in a few hundred milliseconds every time; others put up a bot check, rate-limit or time out more often than
// not. The scan used to check them in the order of the site list, so a run spent its first minutes waiting on the slow ones while
// the quick, reliable answers queued behind them. The history keeps, per site, how its last checks went (fine, slow, error,
// timeout, blocked) across runs, and the scan starts with the sites that usually answer well and leaves the usually blocked or
// slow ones for last. The order is all it changes: every site is still checked (only the dead-definition logic in dead.go ever
// switches a site off), and its answer is judged exactly as before.
//
// The file is small and bounded (maxHistorySites sites, the last historyKeep outcomes each, the least recently seen dropped
// first), written atomically (a temporary file renamed over the old one), and a missing or unreadable file is an empty history.
// Only the first pass's outcome of each check is noted: the second pass re-checks the transient failures gently, so its timings
// say little about the site.

const (
	historyKeep     = 10    // outcomes kept per site
	maxHistorySites = 20000 // sites kept in the file (a full scan checks about 10,600; about 1 MB)
)

// slowCheck is how long a check may take before it counts as slow.
var slowCheck = 6 * time.Second

// The outcomes, one letter each in the file.
const (
	outFine    = 'f'
	outSlow    = 's'
	outError   = 'e'
	outTimeout = 't'
	outBlocked = 'b'
)

// siteRecord is what the history keeps for one site: its last outcomes, oldest first, and when it was last checked.
type siteRecord struct {
	Outcomes string    `json:"o"`
	Last     time.Time `json:"at"`
}

// penalty is how badly an outcome delays a scan; a site's score is the mean over its kept outcomes.
func penalty(o byte) float64 {
	switch o {
	case outFine:
		return 0
	case outSlow:
		return 1
	case outError:
		return 2
	case outTimeout, outBlocked:
		return 3
	}
	return 1
}

// unknownScore is the score of a site with no history: after the ones known to answer well, before the ones known to be slow or
// blocked, so a new site gets a fair first try.
const unknownScore = 0.75

func (r siteRecord) score() float64 {
	if r.Outcomes == "" {
		return unknownScore
	}
	sum := 0.0
	for i := 0; i < len(r.Outcomes); i++ {
		sum += penalty(r.Outcomes[i])
	}
	return sum / float64(len(r.Outcomes))
}

// outcomeOf turns one first-pass check into an outcome letter: outcome is what the check recorded ("" when it was deferred to the
// second pass), retry what went wrong when it was deferred, took how long it ran. ok is false when there is nothing to note (the
// check was not made, or the run was stopped).
func outcomeOf(outcome, retry string, took time.Duration) (o byte, ok bool) {
	what := outcome
	if what == "" {
		what = retry
	}
	if what == "" {
		return 0, false
	}
	switch {
	case strings.HasPrefix(what, "blocked"):
		if models.CauseOf(what) == models.CauseServer {
			return outError, true // the site is having trouble, it did not refuse the check
		}
		return outBlocked, true
	case outcome == "" || strings.HasPrefix(what, "failed"):
		switch models.CauseOf(what) {
		case models.CauseTimeout:
			return outTimeout, true
		case models.CauseRateLimited, models.CauseBotCheck, models.CauseForbidden:
			return outBlocked, true
		}
		return outError, true
	}
	if took >= slowCheck {
		return outSlow, true
	}
	return outFine, true
}

// outcomeName is the run timeline's word for an outcome letter.
func outcomeName(o byte) string {
	switch o {
	case outSlow:
		return models.OutcomeSlow
	case outError:
		return models.OutcomeError
	case outTimeout:
		return models.OutcomeTimeout
	case outBlocked:
		return models.OutcomeBlocked
	}
	return models.OutcomeOK
}

// historyMu serialises reading and writing the file within one process: pivot rounds can run the scan more than once at a time.
var historyMu sync.Mutex

// loadHistory reads the history; a missing or unreadable file is an empty one.
func loadHistory(path string) map[string]siteRecord {
	h := map[string]siteRecord{}
	if path == "" {
		return h
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return h
	}
	if json.Unmarshal(b, &h) != nil || h == nil { // damaged, or a file that holds only "null"
		return map[string]siteRecord{}
	}
	for k, r := range h { // a hand-edited or damaged entry is dropped, not trusted
		if k == "" || len(r.Outcomes) > historyKeep || strings.Trim(r.Outcomes, "fsetb") != "" {
			delete(h, k)
		}
	}
	return h
}

// orderSites returns the sites in the order to check them: best score first, the site list's own order among equals.
func orderSites(sites []Site, h map[string]siteRecord) []*Site {
	out := make([]*Site, len(sites))
	score := make(map[*Site]float64, len(sites))
	for i := range sites {
		out[i] = &sites[i]
		score[out[i]] = h[sites[i].Name].score()
	}
	sort.SliceStable(out, func(a, b int) bool { return score[out[a]] < score[out[b]] })
	return out
}

// siteNotes collects one run's outcomes.
type siteNotes struct {
	mu  sync.Mutex
	got map[string][]byte
}

func (n *siteNotes) add(site string, o byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.got == nil {
		n.got = map[string][]byte{}
	}
	n.got[site] = append(n.got[site], o)
}

// saveHistory adds one run's outcomes to the file. It reads the file again first, so two scans that ran at the same time both
// count, keeps the file within its bounds and replaces it atomically. A failure to write is not an error of the scan: the next
// run simply orders the sites as before.
func saveHistory(path string, n *siteNotes, now time.Time) error {
	if path == "" || n == nil {
		return nil
	}
	n.mu.Lock()
	got := n.got
	n.mu.Unlock()
	if len(got) == 0 {
		return nil
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	h := loadHistory(path)
	for site, outs := range got {
		r := h[site]
		r.Outcomes += string(outs)
		if len(r.Outcomes) > historyKeep {
			r.Outcomes = r.Outcomes[len(r.Outcomes)-historyKeep:]
		}
		r.Last = now.UTC()
		h[site] = r
	}
	trimHistory(h, maxHistorySites)
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// trimHistory drops the least recently checked sites until at most limit remain (by name among equals, so the result does not
// depend on map order).
func trimHistory(h map[string]siteRecord, limit int) {
	if len(h) <= limit {
		return
	}
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Slice(names, func(a, b int) bool {
		if !h[names[a]].Last.Equal(h[names[b]].Last) {
			return h[names[a]].Last.Before(h[names[b]].Last)
		}
		return names[a] < names[b]
	})
	for _, k := range names[:len(names)-limit] {
		delete(h, k)
	}
}

// writeAtomic writes b to a temporary file next to path and renames it over path, so a reader never sees half a file.
func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
