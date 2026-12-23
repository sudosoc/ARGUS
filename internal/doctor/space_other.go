// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package doctor

import "errors"

func freeSpace(string) (uint64, error) { return 0, errors.New("free space is not read on this system") }
