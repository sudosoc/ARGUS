// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import (
	"regexp"
	"strings"
)

// StatKeys are the stable keys of the public numbers an account shows (Record.Stats, AccountSummary.Stats), in the order they
// are shown. The values stay as the page writes them ("1.2K", "1,234", "56 members, 3 online").
var StatKeys = []string{"followers", "following", "posts", "subscribers", "members", "audience", "friends", "likes", "videos",
	"long_videos", "threads", "photos", "files", "repos", "gists", "stars", "packages", "projects", "karma", "link_karma",
	"comment_karma", "reputation"}

// statDetails maps a stat key to the finding detail names collectors already write it under.
var statDetails = map[string][]string{
	"followers":     {"followers", "followers count"},
	"following":     {"following", "follows"},
	"posts":         {"posts", "statuses"},
	"subscribers":   {"subscribers"},
	"members":       {"members"},
	"audience":      {"audience"},
	"friends":       {"friends"},
	"likes":         {"likes", "hearts"},
	"videos":        {"videos"},
	"long_videos":   {"long videos"},
	"threads":       {"threads"},
	"photos":        {"photos"},
	"files":         {"files"},
	"repos":         {"public repos", "repositories", "repos"},
	"gists":         {"public gists", "gists"},
	"stars":         {"stars received", "stars"},
	"packages":      {"packages"},
	"projects":      {"projects"},
	"karma":         {"karma"},
	"link_karma":    {"link karma"},
	"comment_karma": {"comment karma"},
	"reputation":    {"reputation"},
}

// StatDetailNames returns the detail names a stat key is written under by collectors (its first name is the usual one).
func StatDetailNames(key string) []string { return statDetails[key] }

// StatKeyOf returns the stat key a finding detail name stands for, or "" when it is not an account number.
func StatKeyOf(detail string) string {
	d := strings.ToLower(strings.TrimSpace(detail))
	for _, k := range StatKeys {
		for _, n := range statDetails[k] {
			if n == d {
				return k
			}
		}
	}
	return ""
}

// a count as a page writes it starts with a digit: "1234", "1.2K", "1 234 subscribers"
var countLike = regexp.MustCompile(`^\d`)

// CleanStat returns v when it reads as a count ("1234", "1.2K", "1 234 subscribers"), or "".
func CleanStat(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 48 || !countLike.MatchString(v) {
		return ""
	}
	return v
}

// StatsFromDetails picks the account numbers out of a finding's details, under their stable keys.
func StatsFromDetails(d map[string]string) map[string]string {
	var out map[string]string
	for _, k := range StatKeys {
		for _, n := range statDetails[k] {
			if v := CleanStat(d[n]); v != "" {
				if out == nil {
					out = map[string]string{}
				}
				out[k] = v
				break
			}
		}
	}
	return out
}

// exactStat reports whether a value is a plain number with no K/M/B rounding ("1234", "1,234").
func exactStat(v string) bool {
	if v == "" {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && r != ',' && r != ' ' && r != ' ' && r != ' ' {
			return false
		}
	}
	return true
}

// MergeStats adds the numbers of src to dst and returns dst. A key dst already has is replaced only when src has the exact figure
// and dst a rounded one ("1234" beats "1.2K"), so two readers of one account keep the more precise number.
func MergeStats(dst, src map[string]string) map[string]string {
	for k, v := range src {
		if v = CleanStat(v); v == "" {
			continue
		}
		if dst == nil {
			dst = map[string]string{}
		}
		if cur, ok := dst[k]; !ok || cur == "" || (!exactStat(cur) && exactStat(v)) {
			dst[k] = v
		}
	}
	return dst
}
