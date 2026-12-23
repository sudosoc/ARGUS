// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build unix

package web

import (
	"os/exec"
	"syscall"
)

// detach starts cmd in a session of its own, with no controlling terminal: sudo inside it can then never ask for a
// password on the terminal the server was started from (where nobody would see the question and the update would hang).
// It asks the helper named in SUDO_ASKPASS, or fails at once.
func detach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	if cmd.Cancel != nil { // made with CommandContext: stop the whole group, not only the shell, or its children keep the output open
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
}

// execSelf replaces the running server with path (same process id, terminal and open standard streams). Every other
// file the server holds, the listening socket included, is closed on exec, so the new process can listen on the same address.
func execSelf(path string, argv, env []string) error { return syscall.Exec(path, argv, env) }
