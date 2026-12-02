// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import "sync"

type atomicString struct {
	mu sync.Mutex
	s  string
}

func (a *atomicString) Set(v string) { a.mu.Lock(); a.s = v; a.mu.Unlock() }
func (a *atomicString) Get() string  { a.mu.Lock(); defer a.mu.Unlock(); return a.s }
