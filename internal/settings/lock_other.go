// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package settings

// lock has no file lock on this system; a change still re-reads the file first, which narrows the window.
func (s *Store) lock() func() { return func() {} }
