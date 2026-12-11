// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Cases saved before the timeline was recorded, and collectors that time nothing, keep their old JSON shape.
func TestTimingFieldsAreOmittedWhenUnknown(t *testing.T) {
	b, _ := json.Marshal(ModuleRun{Name: "dns", DurationMS: 5})
	if s := string(b); strings.Contains(s, "started_at") || strings.Contains(s, "sites") {
		t.Errorf("empty timing must be left out: %s", s)
	}
	b, _ = json.Marshal(DiscoveryStep{Action: "held", Reason: "x"})
	if strings.Contains(string(b), `"at"`) {
		t.Errorf("a step without a time must not carry one: %s", b)
	}
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	b, _ = json.Marshal(ModuleRun{Name: "social", StartedAt: at, Sites: []SiteTime{{Site: "GitHub", StartMS: 12, MS: 340, Outcome: OutcomeOK, Hit: true}}})
	s := string(b)
	for _, want := range []string{`"started_at":"2026-12-11T10:00:00Z"`, `"sites":[{"s":"GitHub","t":12,"d":340,"o":"ok","h":true}]`} {
		if !strings.Contains(s, want) {
			t.Errorf("%s lacks %s", s, want)
		}
	}
	var back ModuleRun
	if err := json.Unmarshal(b, &back); err != nil || !back.StartedAt.Equal(at) || len(back.Sites) != 1 || back.Sites[0].MS != 340 {
		t.Errorf("round trip: %+v %v", back, err)
	}
}
