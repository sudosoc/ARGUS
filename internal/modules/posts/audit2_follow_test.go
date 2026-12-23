// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestAmbiguousMatchFollowsNothing(t *testing.T) {
	rep := &models.Report{
		Ambiguity: "2 different people plausibly match. They are kept apart",
		Identities: []models.Identity{
			{ID: 1, Label: "A", Score: 0.76, Accounts: []models.AccountSummary{{Platform: "GitHub", Handle: "a1", URL: "https://github.com/a1"}}},
			{ID: 2, Label: "B", Score: 0.76, Accounts: []models.AccountSummary{{Platform: "GitHub", Handle: "b1", URL: "https://github.com/b1"}}},
		},
		Findings: []models.Finding{{Module: "social", Status: models.StatusFound}},
	}
	var got []models.Finding
	FollowEnricher(true).Run(context.Background(), nil, rep, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].PostSource == nil || !got[0].PostSource.Gap || got[0].PostSource.Followed != "" || got[0].Details["gap"] != "ambiguous" {
		t.Fatalf("an ambiguous case must follow nobody and say so: %+v", got)
	}
}

func TestResolvedAddressIsNotCopiedTwice(t *testing.T) {
	rep := &models.Report{
		Identities: []models.Identity{{ID: 1, Primary: true, Score: 0.9, Accounts: []models.AccountSummary{{Platform: "Mastodon", Handle: "ann@mastodon.social", URL: "https://mastodon.social/@ann"}}}},
		Findings:   []models.Finding{{Module: "postsmastodon", Status: models.StatusFound, PostSource: &models.PostSource{Platform: "Mastodon", Handle: "ann@mastodon.social", URL: "https://mastodon.social/@ann"}}},
	}
	if l, _ := followable(rep); len(l) != 0 {
		t.Fatalf("copied again: %+v", l)
	}
}
