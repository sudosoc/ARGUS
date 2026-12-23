// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

// HostThrottle says that a host asked ARGUS to slow down during the run (HTTP 429/503, a 403 or a bot check) and what
// the request spacing for that host did in answer. ARGUS only ever backs off; it never works around a limit.
type HostThrottle struct {
	Host      string `json:"host"`
	Signals   int    `json:"signals"`   // how many slow-down answers the host gave
	PeakMS    int64  `json:"peak_ms"`   // the longest spacing between requests that was asked for
	NowMS     int64  `json:"now_ms"`    // the spacing at the end of the run (0 = back to normal)
	Recovered bool   `json:"recovered"` // the host answered well again and the normal rate was restored
}
