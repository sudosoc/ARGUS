// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package syswrap

import "os/exec"

func killGroup(*exec.Cmd) {}
