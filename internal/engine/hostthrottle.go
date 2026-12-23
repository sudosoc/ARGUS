// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// hostThrottles lists the hosts the request governor slowed down during this run (nil when none).
func hostThrottles(c *httpx.Client) []models.HostThrottle {
	if c == nil || c.Gov == nil {
		return nil
	}
	var out []models.HostThrottle
	for _, s := range c.Gov.Stats() {
		out = append(out, models.HostThrottle{Host: s.Host, Signals: s.Signals, PeakMS: s.PeakMS, NowMS: s.NowMS, Recovered: s.Recovered})
	}
	return out
}
