// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/doctor"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/settings"
)

// Updating ARGUS from the web interface (Settings > About and updates).
//
// It runs the same script as `argus -update`: update.sh in the source checkout recorded by install.sh
// (doctor.FindSource). "Check" runs `update.sh --check` (git fetch, then the list of new commits);
// "Update now" runs `update.sh --fast`, the path of the scheduled update job (OS packages are skipped:
// installing them may need a password, which nobody can type here). The output is kept in memory and
// streamed to the page as Server-Sent Events. Nothing restarts by itself: the page shows the command to
// start the new version.
//
// The endpoints sit behind the same checks as every other request (token, loopback host, CSRF header and
// origin for POST). On top of that an update refuses to start while an investigation runs or another
// update runs, and investigations cannot start while it runs. It is unavailable, with the reason, when
// no source checkout is recorded, update.sh or git is missing, or the copy was installed for the whole
// system and the server does not run as root (update.sh would need sudo, which cannot ask for a password here).

const (
	updateMaxLines   = 4000
	updateMaxOutput  = 256 << 10 // bytes kept from a check
	updateCheckLimit = 90 * time.Second
	updateRunLimit   = 30 * time.Minute
)

var (
	errUpdating = errors.New("ARGUS is being updated; start the investigation when the update has finished")
	ansiRE      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

// updater runs update.sh. Its function fields are seams for tests.
type updater struct {
	findSource   func() (string, error)
	euid         func() int
	lookPath     func(string) (string, error)
	shell        string
	checkTimeout time.Duration
	runTimeout   time.Duration

	mu       sync.Mutex
	job      *updateJob // the update running now, or the last one
	checking bool
}

func newUpdater() *updater {
	return &updater{findSource: doctor.FindSource, euid: os.Geteuid, lookPath: exec.LookPath, shell: "bash",
		checkTimeout: updateCheckLimit, runTimeout: updateRunLimit}
}

// updateJob is one run of `update.sh --fast`: its output lines and how it ended.
type updateJob struct {
	mu       sync.Mutex
	started  time.Time
	finished time.Time
	running  bool
	code     int
	failure  string // why it could not run or was stopped (empty when the script ran to its end)
	lines    []string
	dropped  int           // lines dropped from the front to keep at most updateMaxLines
	notify   chan struct{} // closed and replaced whenever something changes
}

func (j *updateJob) add(line string) {
	j.mu.Lock()
	j.lines = append(j.lines, line)
	if len(j.lines) > updateMaxLines {
		n := len(j.lines) - updateMaxLines
		j.lines = append([]string(nil), j.lines[n:]...)
		j.dropped += n
	}
	close(j.notify)
	j.notify = make(chan struct{})
	j.mu.Unlock()
}

func (j *updateJob) end(code int, failure string) {
	j.mu.Lock()
	j.running, j.code, j.failure, j.finished = false, code, failure, time.Now().UTC()
	close(j.notify)
	j.notify = make(chan struct{})
	j.mu.Unlock()
}

type updateJobView struct {
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	Running  bool       `json:"running"`
	OK       bool       `json:"ok"`
	Code     int        `json:"code"`
	Failure  string     `json:"failure,omitempty"`
	Lines    int        `json:"lines"`
}

func (j *updateJob) view() updateJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := updateJobView{Started: j.started, Running: j.running, Code: j.code, Failure: j.failure, Lines: j.dropped + len(j.lines)}
	if !j.running {
		f := j.finished
		v.Finished = &f
		v.OK = j.code == 0 && j.failure == ""
	}
	return v
}

// updateStatus says whether this copy can check for updates and update itself, and if not, why.
type updateStatus struct {
	CanCheck    bool           `json:"can_check"`
	CanUpdate   bool           `json:"can_update"`
	Reason      string         `json:"reason,omitempty"` // why it cannot update (or check)
	Source      string         `json:"source,omitempty"`
	Mode        string         `json:"mode,omitempty"` // user or system, as install.sh recorded it
	Command     string         `json:"command"`        // the terminal command that does the same
	Restart     []string       `json:"restart"`        // commands that start the web interface again
	Running     bool           `json:"running"`        // an update runs now
	ScansActive int            `json:"scans_running"`  // investigations running now
	Last        *updateJobView `json:"last,omitempty"` // the running or last update
	src         string
}

func (s *Server) updateState() updateStatus {
	u := s.upd
	st := updateStatus{Command: "argus -update", Restart: []string{"argus-ui", "argus -web " + s.cfg.Addr}}
	u.mu.Lock()
	if u.job != nil {
		v := u.job.view()
		st.Last, st.Running = &v, v.Running
	}
	u.mu.Unlock()
	st.ScansActive = s.mgr.runningCount()

	src, err := u.findSource()
	switch {
	case err != nil || src == "":
		st.Reason = "No source checkout is recorded for this copy of ARGUS (it was not installed with install.sh from a git checkout), so it cannot update itself. Update it the way it was installed, or install it from a git checkout with ./install.sh."
		return st
	case !isFile(filepath.Join(src, "update.sh")):
		st.Reason = "update.sh is missing in the source checkout (" + src + "), so this copy cannot update itself. Restore the checkout with git, or install ARGUS again with ./install.sh."
		return st
	case !isDir(filepath.Join(src, ".git")):
		st.Reason = "The source folder (" + src + ") is not a git checkout, so there is nothing to update from. Install ARGUS from a git checkout with ./install.sh."
		return st
	}
	st.Source, st.src = src, src
	for _, tool := range []string{u.shell, "git"} {
		if _, err := u.lookPath(tool); err != nil {
			st.Reason = tool + " is not installed or not on the PATH of the ARGUS server, so it cannot update itself."
			return st
		}
	}
	st.CanCheck = true
	st.Mode = installMode(src, u.euid())
	if st.Mode == "system" && u.euid() != 0 {
		st.Reason = "ARGUS is installed for the whole system, so updating it needs administrator rights, which this page cannot ask for. Run this in a terminal instead: argus -update"
		return st
	}
	st.CanUpdate = true
	return st
}

// installMode reads MODE from the install record in the checkout, as update.sh does (default: system when run as root).
func installMode(src string, euid int) string {
	if f, err := os.Open(filepath.Join(src, ".argus-install.conf")); err == nil {
		m := doctor.ParseConf(f)["MODE"]
		f.Close()
		if m != "" {
			return m
		}
	}
	if euid == 0 {
		return "system"
	}
	return "user"
}

func isFile(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }
func isDir(p string) bool  { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// updateEnv is the environment of update.sh: the server's own, with no prompts (git asks nothing; nothing can be typed).
func updateEnv() []string {
	return append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "DEBIAN_FRONTEND=noninteractive")
}

// cleanLine removes colour codes and carriage-return progress from a line of output.
func cleanLine(s string) string {
	s = ansiRE.ReplaceAllString(s, "")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 2000 {
		s = s[:2000] + "…"
	}
	return strings.TrimRight(s, " \t")
}

// ------------------------------------------------------------------ about

type aboutPath struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Note  string `json:"note,omitempty"`
}

// handleAbout reports the version and build, where this copy keeps its data, and whether it can update itself.
func (s *Server) handleAbout(w http.ResponseWriter, _ *http.Request) {
	st := s.updateState()
	writeJSON(w, http.StatusOK, map[string]any{
		"name": engine.ToolName, "version": engine.Version, "commit": engine.Commit, "build_date": engine.BuildDate,
		"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "addr": s.cfg.Addr,
		"paths": s.dataPaths(), "update": st,
	})
}

func (s *Server) dataPaths() []aboutPath {
	set := s.cfg.SettingsDir
	switch set {
	case "":
		set = settings.DefaultDir()
	case "-":
		set = ""
	}
	out := []aboutPath{
		{"Saved cases", s.cfg.CaseDir, "Finished investigations you can open again. Delete a case from the saved cases list."},
		{"Saved reports", s.cfg.ReportDir, "A copy of each finished report."},
		{"Settings and keys", set, "Keys for model providers and tools, in an encrypted file."},
		{"Profile history", s.cfg.Base.HistoryPath, "Earlier readings of public profiles, used to show what changed (ARGUS_NO_HISTORY=1 turns it off)."},
		{"Site data", app.DataDir(), "The site self-test results and how each username site answered in earlier runs."},
		{"Page cache", fetch.DiskDir, "Off unless ARGUS_CACHE_DIR or -cache-dir is set; it holds copies of pages that were read."},
	}
	if out[0].Path == "" {
		out[0].Note = "Not kept: cases stay in memory until the server stops."
	}
	if out[1].Path == "" {
		out[1].Note = "Not kept: reports are only downloaded from the page."
	}
	if out[2].Path == "" {
		out[2].Note = "Kept in memory only for this run."
	}
	return out
}

// ------------------------------------------------------------------ check

type updateCommit struct {
	Hash  string `json:"hash"`
	Title string `json:"title"`
}

var (
	reBehind  = regexp.MustCompile(`^\[\*\] (\d+) new commit\(s\):`)
	reCurrent = regexp.MustCompile(`^\[\*\] current version: ([0-9a-f]{4,40})\b`)
	reCommit  = regexp.MustCompile(`^ {4}([0-9a-f]{4,40}) (.*)$`)
)

// handleUpdateCheck runs `update.sh --check` and reports how many commits are new, with their titles.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	st := s.updateState()
	if !st.CanCheck {
		writeErr(w, http.StatusPreconditionFailed, st.Reason)
		return
	}
	u := s.upd
	u.mu.Lock()
	if (u.job != nil && st.Running) || u.checking {
		u.mu.Unlock()
		writeErr(w, http.StatusConflict, "an update or a check is already running")
		return
	}
	u.checking = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.checking = false; u.mu.Unlock() }()

	ctx, cancel := context.WithTimeout(r.Context(), u.checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, u.shell, filepath.Join(st.src, "update.sh"), "--check")
	cmd.Dir, cmd.Env, cmd.Stdin = st.src, updateEnv(), nil
	cmd.WaitDelay = 5 * time.Second
	var buf limitedBuffer
	buf.max = updateMaxOutput
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()

	var lines []string
	res := map[string]any{"checked": time.Now().UTC()}
	behind, commits := 0, []updateCommit{}
	busy := false
	for _, l := range strings.Split(buf.String(), "\n") {
		l = cleanLine(l)
		if l == "" {
			continue
		}
		lines = append(lines, l)
		if m := reBehind.FindStringSubmatch(l); m != nil {
			behind, _ = strconv.Atoi(m[1])
		} else if m := reCurrent.FindStringSubmatch(l); m != nil {
			res["current"] = m[1]
		} else if m := reCommit.FindStringSubmatch(l); m != nil && behind > 0 {
			commits = append(commits, updateCommit{m[1], m[2]})
		} else if strings.Contains(l, "another update is already running") {
			busy = true
		}
	}
	res["output"] = lines
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		writeJSON(w, http.StatusGatewayTimeout, map[string]any{"error": fmt.Sprintf("the check took longer than %s (is the network reachable?)", u.checkTimeout), "output": lines})
		return
	case busy:
		writeJSON(w, http.StatusConflict, map[string]any{"error": "another update is already running (perhaps the scheduled one); try again when it has finished", "output": lines})
		return
	case err != nil:
		msg := "the check failed"
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.HasPrefix(lines[i], "[x] ") {
				msg = strings.TrimPrefix(lines[i], "[x] ")
				break
			}
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": msg, "output": lines})
		return
	}
	res["behind"], res["commits"], res["up_to_date"] = behind, commits, behind == 0
	writeJSON(w, http.StatusOK, res)
}

// limitedBuffer keeps the first max bytes written to it and drops the rest.
type limitedBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if room := l.max - len(l.b); room > 0 {
		if len(p) > room {
			l.b = append(l.b, p[:room]...)
		} else {
			l.b = append(l.b, p...)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return string(l.b) }

// ------------------------------------------------------------------ update

// handleUpdate starts `update.sh --fast` in the background; the page follows it with /api/update/events.
func (s *Server) handleUpdate(w http.ResponseWriter, _ *http.Request) {
	st := s.updateState()
	if !st.CanUpdate {
		writeErr(w, http.StatusPreconditionFailed, st.Reason)
		return
	}
	u := s.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if (u.job != nil && u.job.view().Running) || u.checking {
		writeErr(w, http.StatusConflict, "an update or a check is already running")
		return
	}
	// No investigation may be running, and none may start until the update has finished.
	if n, ok := s.mgr.blockForUpdate(); !ok {
		writeErr(w, http.StatusConflict, fmt.Sprintf("%d investigation(s) running: wait for them to finish or stop them, then update", n))
		return
	}
	job := &updateJob{started: time.Now().UTC(), running: true, notify: make(chan struct{})}
	u.job = job
	go s.runUpdate(job, st.src)
	writeJSON(w, http.StatusAccepted, job.view())
}

func (s *Server) runUpdate(job *updateJob, src string) {
	u := s.upd
	defer s.mgr.unblockForUpdate()
	ctx, cancel := context.WithTimeout(s.mgr.root, u.runTimeout)
	defer cancel()
	pr, pw, err := os.Pipe()
	if err != nil {
		job.end(-1, "could not start the update: "+err.Error())
		return
	}
	cmd := exec.CommandContext(ctx, u.shell, filepath.Join(src, "update.sh"), "--fast")
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = src, updateEnv(), nil, pw, pw
	cmd.WaitDelay = 10 * time.Second
	job.add("$ bash " + filepath.Join(src, "update.sh") + " --fast")
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		job.end(-1, "could not start the update: "+err.Error())
		return
	}
	pw.Close() // the child holds its own copy; reading ends when every writer has closed it
	done := make(chan struct{})
	go func() {
		defer close(done)
		readLines(pr, job.add)
		pr.Close()
	}()
	err = cmd.Wait()
	<-done
	code, failure := 0, ""
	if err != nil {
		var ee *exec.ExitError
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			code, failure = -1, fmt.Sprintf("the update took longer than %s and was stopped", u.runTimeout)
		case ctx.Err() != nil:
			code, failure = -1, "the update was stopped because the server is shutting down"
		case errors.As(err, &ee):
			code = ee.ExitCode()
		default:
			code, failure = -1, err.Error()
		}
	}
	job.end(code, failure)
}

// readLines splits r into lines (a long line is cut, not lost) and hands each one, cleaned, to add.
func readLines(r io.Reader, add func(string)) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			if l := cleanLine(strings.TrimRight(line, "\n")); l != "" {
				add(l)
			}
		}
		if err != nil {
			return
		}
	}
}

// handleUpdateEvents streams the running (or last) update: "line" events with the output, then one "done" event.
// A reconnecting browser sends Last-Event-ID and gets only what it missed.
func (s *Server) handleUpdateEvents(w http.ResponseWriter, r *http.Request) {
	s.upd.mu.Lock()
	job := s.upd.job
	s.upd.mu.Unlock()
	if job == nil {
		writeErr(w, http.StatusNotFound, "no update has been run since the server started")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	next := 0 // index (counted from the very first line) of the next line to send
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			next = n + 1
		}
	}
	rc := http.NewResponseController(w)
	for {
		_ = rc.SetWriteDeadline(time.Now().Add(60 * time.Second))
		job.mu.Lock()
		start := next - job.dropped
		if start < 0 {
			start = 0
			next = job.dropped
		}
		lines := append([]string(nil), job.lines[min(start, len(job.lines)):]...)
		running, notify := job.running, job.notify
		job.mu.Unlock()
		for _, l := range lines {
			b, _ := json.Marshal(l)
			if _, err := fmt.Fprintf(w, "id: %d\nevent: line\ndata: %s\n\n", next, b); err != nil {
				return
			}
			next++
		}
		if !running {
			b, _ := json.Marshal(job.view())
			_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
			fl.Flush()
			return
		}
		fl.Flush()
		select {
		case <-notify:
		case <-time.After(15 * time.Second):
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
