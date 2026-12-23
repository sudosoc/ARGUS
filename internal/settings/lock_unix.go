// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

//go:build unix

package settings

import (
	"os"
	"path/filepath"
	"syscall"
)

// lock takes an exclusive lock on the settings folder, so two ARGUS servers sharing it do not interleave read-change-write.
// The returned function releases it. If the lock cannot be taken the change still goes ahead (it re-reads the file first).
func (s *Store) lock() func() {
	if s.path == "" {
		return func() {}
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(s.path), "settings.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return func() {}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return func() {}
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}
