// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package doc

import (
	"os/exec"
	"syscall"
)

// limitMemory puts a ceiling on the child's address space: an allocation bomb ends the child, not the machine.
func limitMemory(n uint64) {
	_ = syscall.Setrlimit(syscall.RLIMIT_AS, &syscall.Rlimit{Cur: n, Max: n})
}

// detach gives the child its own process group so a kill takes its whole group.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
