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
}
