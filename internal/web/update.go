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
// "Update now" runs `update.sh --fast`, the path of the scheduled update job (OS packages are skipped).
// The output is kept in memory and streamed to the page as Server-Sent Events. Nothing restarts by itself:
// the page shows the command to start the new version.
//
// The endpoints sit behind the same checks as every other request (token, loopback host, CSRF header and
// origin for POST). On top of that an update refuses to start while an investigation runs or another
// update runs, and investigations cannot start while it runs. It is unavailable, with the reason, when
// no source checkout is recorded or update.sh or git is missing. A copy installed for the whole system
// needs administrator rights: see update_sudo.go for how they are obtained (root, passwordless sudo, or the
// account's password typed on this computer).

const (
	updateMaxLines   = 4000
	updateMaxOutput  = 256 << 10 // bytes kept from a check
	updateCheckLimit = 90 * time.Second
	updateRunLimit   = 30 * time.Minute
)

var serverStarted = time.Now().UTC() // tells the page that the server it talks to was restarted

var (
	errUpdating = errors.New("ARGUS is being updated; start the investigation when the update has finished")
	ansiRE      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

// updater runs update.sh. Its function fields are seams for tests.
type updater struct {
	findSource   func() (string, error)
	euid         func() int
	lookPath     func(string) (string, error)
	lookSudo     func() (string, error) // where sudo is (tests point it at a fake)
	tmpBase      func() string          // where the private folder of the password helper is made ("" = the system temp folder)
	shell        string
	exec         func(path string, argv, env []string) error // replaces the server after an update (nil: never restart)
	binCommit    func(path string) string                    // the commit an installed binary reports
	restartDelay time.Duration
	checkTimeout time.Duration
	runTimeout   time.Duration

	mu         sync.Mutex
	job        *updateJob // the update running now, or the last one
	checking   bool
	validating bool        // a sudo password is being checked
	fails      []time.Time // wrong sudo passwords in the last updateFailWindow
	probePath  string      // the last answer of `sudo -n -k true`
	probeAt    time.Time
	probeState string
}

func newUpdater() *updater {
	return &updater{findSource: doctor.FindSource, euid: os.Geteuid, lookPath: exec.LookPath,
		lookSudo: func() (string, error) { return exec.LookPath("sudo") }, tmpBase: defaultTmpBase, shell: "bash",
		exec: execSelf, binCommit: commitOf, restartDelay: restartDelay,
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
	restart  string // "starting": the server restarts into the new version; else why the restart failed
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
	Restart  string     `json:"restart,omitempty"` // "starting", or why the restart into the new version failed
}

func (j *updateJob) view() updateJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := updateJobView{Started: j.started, Running: j.running, Code: j.code, Failure: j.failure, Lines: j.dropped + len(j.lines), Restart: j.restart}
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
	Mode        string         `json:"mode,omitempty"`           // user or system, as install.sh recorded it
	Sudo        string         `json:"sudo,omitempty"`           // system installs: root | passwordless | password | missing
	NeedsPass   bool           `json:"needs_password,omitempty"` // Update now must carry the account's password
	PassHere    bool           `json:"password_here,omitempty"`  // this request came from this computer, so a password may be typed
	TriesLeft   int            `json:"tries_left,omitempty"`     // wrong passwords still allowed in this window
	RetryAfter  int            `json:"retry_after,omitempty"`    // seconds until a password may be tried again
	Note        string         `json:"note,omitempty"`           // which case applies, in words
	Command     string         `json:"command"`                  // the terminal command that does the same
	Restart     []string       `json:"restart"`                  // commands that start the web interface again
	Running     bool           `json:"running"`                  // an update runs now
	ScansActive int            `json:"scans_running"`            // investigations running now
	Last        *updateJobView `json:"last,omitempty"`           // the running or last update
	src         string
}

// updateState says what this copy can do for the request r (nil: as seen from elsewhere, so no password may be typed).
func (s *Server) updateState(r *http.Request) updateStatus { return s.updateStateFor(r, true) }

// updateStateFor is updateState; askSudo false skips the question of administrator rights (a check needs none).
func (s *Server) updateStateFor(r *http.Request, askSudo bool) updateStatus {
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
	if st.Mode != "system" {
		st.CanUpdate = true
		return st
	}
	if !askSudo {
		return st
	}
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	state, _ := u.sudoState(ctx)
	st.Sudo = state
	switch state {
	case sudoRoot:
		st.CanUpdate = true
		st.Note = "ARGUS is installed for the whole system and its server runs as root, so Update now installs the new version directly."
	case sudoPasswordless:
		st.CanUpdate = true
		st.Note = "ARGUS is installed for the whole system. sudo works without a password for this account, so Update now installs the new version directly."
	case sudoMissing:
		st.Reason = "ARGUS is installed for the whole system, so updating it needs administrator rights, and sudo is not installed for the account that runs ARGUS. Run this in a terminal as root instead: argus -update"
	default:
		st.NeedsPass = true
		if !fromThisComputer(r) {
			st.Reason = "ARGUS is installed for the whole system and sudo needs a password here. This page was opened from another address, so the password would cross the network: it can only be typed in a browser on the computer that runs ARGUS. Or run this in a terminal on that computer: argus -update"
			return st
		}
		st.PassHere = true
		u.mu.Lock()
		left, retry := u.failuresLeft(time.Now())
		u.mu.Unlock()
		st.TriesLeft = left
		if left == 0 {
			st.RetryAfter = max(1, int(retry.Round(time.Second)/time.Second))
			st.Reason = fmt.Sprintf("The sudo password was wrong %d times in %d minutes, so this page does not take another one for now. Wait a few minutes, or run this in a terminal: argus -update", updateMaxFails, int(updateFailWindow/time.Minute))
			return st
		}
		st.CanUpdate = true
		st.Note = "ARGUS is installed for the whole system and sudo needs a password for this account. Update now asks for the password of the account that runs ARGUS on this computer; it is checked first, used for this update only and never stored."
	}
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
func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	st := s.updateState(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"name": engine.ToolName, "version": engine.Version, "commit": engine.Commit, "build_date": engine.BuildDate,
		"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "addr": s.cfg.Addr,
		"paths": s.dataPaths(), "update": st, "started": serverStarted,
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
	st := s.updateStateFor(r, false) // a check needs no administrator rights
	if !st.CanCheck {
		writeErr(w, http.StatusPreconditionFailed, st.Reason)
		return
	}
	u := s.upd
	u.mu.Lock()
	if (u.job != nil && st.Running) || u.checking || u.validating {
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
// For a system install where sudo needs a password, the body carries {"password": "..."}: it is accepted only from this
// computer, checked with sudo before anything runs, and handed to update.sh through the askpass helper (update_sudo.go).
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	pw, err := readPassword(r)
	defer func() { clear(pw) }()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	st := s.updateState(r)
	if !st.CanUpdate {
		switch {
		case st.NeedsPass && !st.PassHere:
			writeErr(w, http.StatusForbidden, st.Reason)
		case st.NeedsPass && st.RetryAfter > 0:
			w.Header().Set("Retry-After", strconv.Itoa(st.RetryAfter))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": st.Reason, "tries_left": 0, "retry_after": st.RetryAfter})
		default:
			writeErr(w, http.StatusPreconditionFailed, st.Reason)
		}
		return
	}
	if !st.NeedsPass {
		clear(pw) // not needed: never kept
		pw = pw[:0]
	} else if msg := passwordProblem(pw); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	u := s.upd
	u.mu.Lock()
	if (u.job != nil && u.job.view().Running) || u.checking || u.validating {
		u.mu.Unlock()
		writeErr(w, http.StatusConflict, "an update or a check is already running")
		return
	}
	if n := s.mgr.runningCount(); n > 0 {
		u.mu.Unlock()
		writeErr(w, http.StatusConflict, fmt.Sprintf("%d investigation(s) running: wait for them to finish or stop them, then update", n))
		return
	}
	var secret *redactor
	if st.NeedsPass {
		u.validating = true
		u.mu.Unlock()
		sudo, err := u.lookSudo()
		if err == nil {
			err = u.checkSudoPassword(r.Context(), sudo, pw)
		}
		u.mu.Lock()
		u.validating = false
		if err != nil {
			res := map[string]any{}
			code := http.StatusForbidden
			switch {
			case errors.Is(err, errWrongPassword), errors.Is(err, errNotSudoer):
				u.fails = append(u.fails, time.Now())
				left, retry := u.failuresLeft(time.Now())
				u.probeAt = time.Time{} // ask sudo again next time
				res["error"] = "sudo did not accept the password. Nothing was updated."
				if errors.Is(err, errNotSudoer) {
					res["error"] = "sudo refused this account: it may not run commands as administrator. Nothing was updated. Ask the administrator of this computer to run: sudo argus -update"
				}
				res["tries_left"] = left
				if left == 0 {
					res["retry_after"] = max(1, int(retry.Round(time.Second)/time.Second))
				}
			default:
				code = http.StatusInternalServerError
				res["error"] = "The password could not be checked, so nothing was updated (the helper that hands it to sudo could not run here). Run this in a terminal instead: argus -update"
			}
			u.mu.Unlock()
			writeJSON(w, code, res)
			return
		}
		secret = &redactor{pw: append([]byte(nil), pw...)}
	}
	defer u.mu.Unlock()
	// No investigation may be running, and none may start until the update has finished.
	if n, ok := s.mgr.blockForUpdate(); !ok {
		secret.wipe()
		writeErr(w, http.StatusConflict, fmt.Sprintf("%d investigation(s) running: wait for them to finish or stop them, then update", n))
		return
	}
	job := &updateJob{started: time.Now().UTC(), running: true, notify: make(chan struct{})}
	u.job = job
	go s.runUpdate(job, st.src, secret)
	writeJSON(w, http.StatusAccepted, job.view())
}

// runUpdate runs update.sh to its end. secret, when set, is the checked sudo password: update.sh gets it through the askpass
// helper, every output line is redacted against it, and it is wiped when the update ends.
func (s *Server) runUpdate(job *updateJob, src string, secret *redactor) {
	u := s.upd
	restarting := false
	defer func() {
		if !restarting {
			s.mgr.unblockForUpdate()
		}
	}()
	defer secret.wipe()
	ctx, cancel := context.WithTimeout(s.mgr.root, u.runTimeout)
	defer cancel()
	env := append(updateEnv(), "ARGUS_UPDATE_FROM_WEB=1") // update.sh leaves out the long list of optional tools
	how, wipeEnv := "", func() {}
	if secret != nil {
		dir, helper, err := u.askpassDir(askpassAlways)
		if err != nil {
			job.end(-1, "could not prepare the password helper for sudo, so nothing was updated")
			return
		}
		defer os.RemoveAll(dir)
		pwEnv, buf := secretEnv(secret.pw)
		defer clear(buf)
		wipeEnv = func() { clear(buf) } // the child has its own copy once it has started
		env = append(env, "ARGUS_SUDO_ASKPASS=1", "SUDO_ASKPASS="+helper, pwEnv)
		how = "   (sudo gets the password typed on the page through a helper)"
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		job.end(-1, "could not start the update: "+err.Error())
		return
	}
	cmd := exec.CommandContext(ctx, u.shell, filepath.Join(src, "update.sh"), "--fast")
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = src, env, nil, pw, pw
	cmd.WaitDelay = 10 * time.Second
	detach(cmd)
	add := func(l string) { job.add(secret.line(l)) }
	add("$ bash " + filepath.Join(src, "update.sh") + " --fast" + how)
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		job.end(-1, "could not start the update: "+secret.line(err.Error()))
		return
	}
	wipeEnv()
	pw.Close() // the child holds its own copy; reading ends when every writer has closed it
	done := make(chan struct{})
	go func() {
		defer close(done)
		readLines(pr, add)
		pr.Close()
	}()
	err = cmd.Wait()
	// A child the server cannot kill (one that runs as root through sudo) may still hold the pipe: do not wait for it for ever.
	_ = pr.SetReadDeadline(time.Now().Add(cmd.WaitDelay))
	<-done
	code, failure := 0, ""
	if err != nil {
		var ee *exec.ExitError
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			code, failure = -1, fmt.Sprintf("the update took longer than %s and was stopped (a step run as root may still be finishing)", u.runTimeout)
		case ctx.Err() != nil:
			code, failure = -1, "the update was stopped because the server is shutting down"
		case errors.As(err, &ee):
			code = ee.ExitCode()
		default:
			code, failure = -1, secret.line(err.Error())
		}
	}
	var plan *restartPlan
	if code == 0 && failure == "" {
		plan = s.planRestart(src)
	}
	if plan == nil {
		job.end(code, failure)
		return
	}
	add("[*] restarting ARGUS into the new version; this page reloads by itself when it is back")
	job.mu.Lock()
	job.restart = "starting"
	job.mu.Unlock()
	job.end(code, failure)
	restarting = true // investigations stay blocked until the new process runs
	time.Sleep(u.restartDelay)
	err = s.restartNow(plan) // returns only when the exec failed
	job.mu.Lock()
	job.restart = "the restart failed (" + err.Error() + "); start ARGUS again to use the new version"
	close(job.notify)
	job.notify = make(chan struct{})
	job.mu.Unlock()
	s.mgr.unblockForUpdate()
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
