// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

const gravatarJSON = `{"entry":[{"displayName":"Seif Alsayed Ali","preferredUsername":"successfulsupernaturally6b1c3cdcc2",
"currentLocation":"Egypt","name":{"formatted":"Seif Alsayed Ali"},"thumbnailUrl":"https://0.gravatar.com/avatar/abc",
"accounts":[{"domain":"github.com","username":"sudosoc","verified":"true"}],"urls":[{"value":"https://sudosoc.com","title":"site"}]}]}`

func TestGeneratedGravatarSlugIsAFactNotAHandle(t *testing.T) {
	f, ok := parseGravatar("abc123", []byte(gravatarJSON))
	if !ok {
		t.Fatal("not parsed")
	}
	if f.Details["full name"] != "Seif Alsayed Ali" || f.Details["location"] != "Egypt" || f.Details["avatar"] == "" {
		t.Errorf("name, location and avatar must stay facts: %v", f.Details)
	}
	if f.Details["username"] == "" || f.Details["username note"] == "" {
		t.Errorf("the slug stays on the profile with a note: %v", f.Details)
	}
	var users []string
	for _, e := range f.Entities {
		if e.Type == models.EntUsername {
			users = append(users, e.Value)
		}
	}
	if len(users) != 1 || users[0] != "sudosoc" {
		t.Errorf("only the verified linked account is a username lead, got %v", users)
	}
}

func TestChosenGravatarSlugIsStillALead(t *testing.T) {
	f, _ := parseGravatar("abc", []byte(`{"entry":[{"displayName":"A B","preferredUsername":"seifalsayed"}]}`))
	for _, e := range f.Entities {
		if e.Type == models.EntUsername && e.Value == "seifalsayed" {
			return
		}
	}
	t.Error("a handle the person chose must still be offered")
}
