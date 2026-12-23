// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux

package doc

import "os/exec"

// No portable address-space limit here: the child still has a time limit, a small stack and Go's soft memory limit.
func limitMemory(uint64) {}

func detach(*exec.Cmd) {}
