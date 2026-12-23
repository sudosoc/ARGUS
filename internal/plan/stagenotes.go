// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package plan

import "github.com/sudosoc/argus/internal/models"

// StageOptions are the switches that decide which non-collector stages send anything.
type StageOptions struct {
	Pivot       bool // following leads (and the stages that read the best match's profiles) is on
	NoArchive   bool // nothing goes to the Internet Archive (-no-wayback)
	FollowPosts bool // the public posts of the found accounts are copied (on by default)
}

// StageNotes says, before anything runs, who receives details in the stages that are not collectors: the place look-up, the archive
// history and the copying of the found accounts' posts. A collector table alone would leave these out.
func StageNotes(t models.Target, o StageOptions) []string {
	var out []string
	out = append(out, "Places (the place you typed, places on the profiles found, GPS of pictures; up to 60) are looked up on OpenStreetMap Nominatim. GPS read from files you upload is never sent.")
	if o.Pivot && !o.NoArchive {
		out = append(out, "The Internet Archive receives the profile addresses of the best match, and the domain and links you typed, to find when pages were first and last captured. Switch it off with -no-wayback.")
	}
	if o.Pivot && o.FollowPosts {
		out = append(out, "After the people are resolved, the public posts of up to 16 accounts found for the best match are copied (about one request a second per site). Switch it off with -no-follow-posts.")
	}
	return out
}
