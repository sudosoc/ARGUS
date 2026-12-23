// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/geo"
	"github.com/sudosoc/argus/internal/models"
)

// narrowTZ says what would narrow a wide time zone range.
const narrowTZ = "a place the person states, a second source of dated activity (commit dates in their own time zone, posts that name the time), or a longer activity history"

// commitExplanations are the usual reasons commit dates and activity hours disagree. They are possibilities, not a verdict:
// ARGUS cannot tell which one applies.
const commitExplanations = "commits made from another machine, a CI or cloud environment, or an editor or git setting with a fixed time zone"

// commitClock turns the commit-offset finding's details into a CommitTZ and compares it with the activity-hours range.
//   - no activity range: one offset is named only when it covers at least half of the commits (confidence 0.3);
//   - an offset inside the range: it is chosen and its confidence raised (agreement), other offsets are listed as a note;
//   - every offset outside the range: no single offset is stated, the confidence is lowered, the activity range stays the only
//     time zone clue and the possible explanations are listed, with the count of distinct offsets and each one's share.
//
// It returns nil when too few commits were read.
func commitClock(d map[string]string, tz *models.TZEstimate) *models.CommitTZ {
	n, _ := strconv.Atoi(d["commits read"])
	if n < 5 {
		return nil
	}
	var offs []models.CommitOffset
	for _, part := range strings.Split(d["commit offsets"], ";") {
		label, cnt, ok := strings.Cut(strings.TrimSpace(part), "×")
		if !ok {
			continue
		}
		label = strings.TrimSpace(label)
		off, ok := parseOffset(label)
		c, err := strconv.Atoi(strings.TrimSpace(cnt))
		if !ok || err != nil || c <= 0 {
			continue
		}
		o := models.CommitOffset{Label: label, Offset: off, Commits: c, Share: float64(c) / float64(n)}
		if tz != nil {
			o.Inside = off >= tz.Lo-0.5 && off <= tz.Hi+0.5
		}
		offs = append(offs, o)
	}
	if len(offs) == 0 {
		return nil
	}
	c := &models.CommitTZ{Commits: n, Detail: d["commit offsets"], Offsets: offs, Distinct: len(offs), Sources: []string{"GitHub commit author dates"}}
	mix := make([]string, 0, len(offs))
	for _, o := range offs {
		mix = append(mix, fmt.Sprintf("%s (%d commits, %.0f%%)", o.Label, o.Commits, o.Share*100))
	}
	mixText := strings.Join(mix, ", ")

	if tz == nil {
		top := offs[0] // the finding lists the most frequent offset first
		c.Label, c.Offset, c.Share = top.Label, top.Offset, top.Share
		if top.Share >= 0.5 {
			c.Point, c.Confidence = true, 0.3
			return c
		}
		return nil // the offset changes too often to say anything
	}

	var inside *models.CommitOffset
	insideN := 0
	for i := range offs {
		if offs[i].Inside {
			insideN += offs[i].Commits
			if inside == nil || offs[i].Commits > inside.Commits {
				inside = &offs[i]
			}
		}
	}
	if inside != nil {
		c.Label, c.Offset, c.Share, c.Point = inside.Label, inside.Offset, inside.Share, true
		frac := float64(insideN) / float64(n)
		if frac < 0.5 { // a handful of commits among many must not name the zone
			c.Point = false
		}
		c.Confidence = 0.3 + 0.4*frac // agreement raises it; the best case is 0.7
		c.Fit = "inside the range the activity hours allow (" + tz.Range + ")"
		if insideN < n {
			var out []string
			for _, o := range offs {
				if !o.Inside {
					out = append(out, fmt.Sprintf("%s (%.0f%%)", o.Label, o.Share*100))
				}
			}
			c.Conflict = "Part of the commits carry offsets outside the activity range: " + strings.Join(out, ", ") + ". Possible reasons, not a verdict: " + commitExplanations + "."
		}
		return c
	}
	// every offset lies outside the range
	c.Point, c.Confidence = false, 0.1
	c.Label = fmt.Sprintf("%d offset(s), none inside the activity range", len(offs))
	c.Fit = "outside the range the activity hours allow (" + tz.Range + ")"
	c.Conflict = fmt.Sprintf("The commit dates carry %d different offset(s): %s. The activity hours allow %s, and none of them is inside it. Possible reasons, not a verdict: %s. Only the activity range is kept as a time zone clue; the commit offsets are not used as a point estimate.",
		len(offs), mixText, tz.Range, commitExplanations)
	return c
}

// widthOK reports whether a range is narrow enough to name one offset.
func widthOK(r geo.OffsetRange) bool { return !r.Wrapped && r.Hi-r.Lo <= models.MaxPointRange }
