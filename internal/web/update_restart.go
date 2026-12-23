// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/doctor"
	"github.com/sudosoc/argus/internal/engine"
)

// Applying an update without a terminal: when update.sh installed a build of another commit, the server replaces itself
// with the new binary (exec on Unix: same process id, same terminal, same address and access token), so the page that
// started the update only has to wait for the server to answer again and reload. argus-ui, which waits on that process
// id, keeps working, and Ctrl+C in its window still stops it.
//
// It restarts only when it can tell that something new was installed: the running build carries its commit (a build
// from install.sh does) and the installed binary reports another one. Investigations stay blocked until the exec, so
// none is cut off. ARGUS_NO_AUTO_RESTART=1 turns it off (the page then shows the restart commands, as before).

const restartDelay = 1500 * time.Millisecond // time for the page to receive the end of the update before the server goes

var reVersionCommit = regexp.MustCompile(`\(([0-9a-f]{7,40})[,)]`)

// restartPlan is what the server execs: the installed binary and the arguments it was started with.
type restartPlan struct {
	path string
	argv []string
}

// planRestart returns the restart to make after a successful update in the checkout src, or nil when there is nothing
// new to run or no safe way to know.
func (s *Server) planRestart(src string) *restartPlan {
	u := s.upd
	if os.Getenv("ARGUS_NO_AUTO_RESTART") == "1" || u.exec == nil || engine.Commit == "" {
		return nil
	}
	path := installedBinary(src)
	if path == "" {
		return nil
	}
	got := u.binCommit(path)
	if got == "" || strings.HasPrefix(got, engine.Commit) || strings.HasPrefix(engine.Commit, got) {
		return nil
	}
	return &restartPlan{path: path, argv: restartArgs(path, os.Args[1:])}
}

// installedBinary is the argus that update.sh installed: BIN_DIR/argus from the install record of the checkout, or else
// the file this process was started from (as Linux names it once it was replaced: "... (deleted)").
func installedBinary(src string) string {
	if f, err := os.Open(filepath.Join(src, ".argus-install.conf")); err == nil {
		dir := doctor.ParseConf(f)["BIN_DIR"]
		f.Close()
		if p := filepath.Join(dir, "argus"); dir != "" && isFile(p) {
			return p
		}
	}
	if p, err := os.Executable(); err == nil {
		p = strings.TrimSuffix(p, " (deleted)")
		if isFile(p) {
			return p
		}
	}
	return ""
}

// commitOf runs `path -version` and returns the commit it reports ("" when it does not run or reports none).
func commitOf(path string) string {
	out, err := exec.Command(path, "-version").Output()
	if err != nil {
		return ""
	}
	if m := reVersionCommit.FindStringSubmatch(string(out)); m != nil {
		return m[1]
	}
	return ""
}

// restartArgs is the command line of the new process: the same arguments. A generated access token is not added here, because
// the command line of a process can be read by other accounts on the computer; restartEnv passes it in the environment.
func restartArgs(path string, args []string) []string {
	return append([]string{path}, args...)
}

// restartEnv is the environment of the new process: ours, plus the access token when it was generated rather than given on
// the command line (the browser's session cookie then stays valid). The new build reads ARGUS_WEB_TOKEN and removes it.
func restartEnv(env, args []string, token string) []string {
	for _, a := range args {
		if a == "-web-token" || a == "--web-token" || strings.HasPrefix(a, "-web-token=") || strings.HasPrefix(a, "--web-token=") {
			return env
		}
	}
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if !strings.HasPrefix(e, "ARGUS_WEB_TOKEN=") {
			out = append(out, e)
		}
	}
	return append(out, "ARGUS_WEB_TOKEN="+token)
}

// restartNow replaces this process with plan. It returns only when that failed.
func (s *Server) restartNow(plan *restartPlan) error {
	return s.upd.exec(plan.path, plan.argv, restartEnv(os.Environ(), os.Args[1:], s.token))
}
