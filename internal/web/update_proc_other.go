// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package web

import "os/exec"

// detach does nothing where there is no sudo and no controlling terminal to keep it from (Windows).
func detach(*exec.Cmd) {}
