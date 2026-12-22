// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build unix

package syswrap

import (
	"os/exec"
	"syscall"
)

// killGroup makes a tool a process group of its own and kills the whole group on timeout or Stop, so helper processes it started
// do not keep contacting sites after the run ended.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
