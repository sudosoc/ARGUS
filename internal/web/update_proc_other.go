// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package web

import (
	"errors"
	"os/exec"
)

// detach does nothing where there is no sudo and no controlling terminal to keep it from (Windows).
func detach(*exec.Cmd) {}

// execSelf is not available here: the page shows the commands that start the new version.
func execSelf(string, []string, []string) error { return errors.ErrUnsupported }
