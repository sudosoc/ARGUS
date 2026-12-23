// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/models"
)

// optionalTools run in the opt-in module "syswrapopt": socialscan asks sign-up pages whether a name is taken, yt-dlp and gallery-dl read
// public pages for their metadata. Nothing is downloaded: yt-dlp runs with --flat-playlist -J, gallery-dl with -j --no-download. The
// command lines come from each program's --help; the parsers are tested on sample output only, never on a live run.
func optionalTools() []*Tool {
	return []*Tool{
		{
			Name: "socialscan", Binary: "socialscan", Timeout: 3 * time.Minute,
			ArgsDir: func(in Inputs, dir string) [][]string {
				q := []string{}
				if in.Username != "" {
					q = append(q, in.Username)
				}
				if in.Email != "" {
					q = append(q, in.Email)
				}
				if len(q) == 0 {
					return nil
				}
				return [][]string{append([]string{"--json", dir + "/socialscan.json"}, q...)}
			},
			ParseDir: func(in Inputs, dir, _ string) []models.Finding {
				b, err := os.ReadFile(filepath.Join(dir, "socialscan.json"))
				if err != nil {
					return nil
				}
				return parseSocialscan(in, string(b))
			},
		},
		{
			// linkook: finds accounts that point at each other starting from the typed username. Run without --check-breach / --hibp
			// so nothing about the name goes to a breach service; it writes <username>.txt into the -o folder.
			Name: "linkook", Binary: "linkook", Requires: []string{"username"}, Timeout: 5 * time.Minute,
			ArgsDir: func(in Inputs, dir string) [][]string {
				return [][]string{{in.Username, "--no-color", "--concise", "-o", dir}}
			},
			ParseDir: func(in Inputs, dir, stdout string) []models.Finding {
				b, err := os.ReadFile(filepath.Join(dir, in.Username+".txt"))
				if err != nil {
					b = []byte(stdout)
				}
				return parseLinkook(in, string(b))
			},
		},
		{
			// xtf (x-tweet-fetcher, reviewed at a pinned commit): the public X profile card of the typed name through the FxTwitter mirror.
			// Only --user-info is used; timelines need a Nitter instance of your own and are not requested. The name goes to a third-party mirror.
			Name: "xtf", Binary: "xtf", Requires: []string{"username"}, Timeout: 90 * time.Second,
			Args: func(in Inputs) [][]string {
				return [][]string{{"--user-info", in.Username, "--timeout", "20"}}
			},
			Parse: parseXtf,
		},
		{
			// yt-dlp: the typed name as a channel handle; --flat-playlist -J lists the channel without touching any video.
			Name: "yt-dlp", Binary: "yt-dlp", Requires: []string{"username"}, Timeout: 2 * time.Minute,
			Args: func(in Inputs) [][]string {
				return [][]string{{"--flat-playlist", "-J", "--no-warnings", "--no-cache-dir", "--ignore-config", "--playlist-end", "30", "--socket-timeout", "20", "https://www.youtube.com/@" + in.Username}}
			},
			Parse: parseYtdlp,
		},
		{
			// gallery-dl: -j prints what a page holds; --no-download keeps it to metadata; at most 50 files, a pause between requests.
			Name: "gallery-dl", Binary: "gallery-dl", Requires: []string{"username"}, Timeout: 4 * time.Minute,
			Args: func(in Inputs) [][]string {
				var a [][]string
				for _, p := range galleryPages(in.Username) {
					a = append(a, []string{"-j", "--no-download", "--range", "1-50", "--sleep-request", "1", "-R", "1", p})
				}
				return a
			},
			Parse: parseGalleryDl,
		},
	}
}

// socialscanRow is one check in socialscan's JSON report (seen in a real run: an object per query, values are the strings
// "True"/"False", and "success" says whether the check itself worked: a network failure has success "False").
type socialscanRow struct {
	Platform  string      `json:"platform"`
	Query     string      `json:"query"`
	Available interface{} `json:"available"`
	Success   interface{} `json:"success"`
	Message   string      `json:"message"`
}

func truthy(v interface{}) (val, known bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(x) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func parseSocialscan(in Inputs, raw string) []models.Finding {
	byQuery := map[string][]socialscanRow{}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &byQuery) != nil {
		return nil
	}
	var taken, free []string
	failed := 0
	for q, rows := range byQuery {
		for _, r := range rows {
			if r.Platform == "" {
				continue
			}
			if ok, _ := truthy(r.Success); !ok {
				failed++ // the check did not work (no network, a refusal): it says nothing about the name
				continue
			}
			a, known := truthy(r.Available)
			if !known {
				continue
			}
			if a {
				free = append(free, r.Platform+" ("+q+")")
			} else {
				taken = append(taken, r.Platform+" ("+q+")")
			}
		}
	}
	if len(taken) == 0 && len(free) == 0 {
		return nil
	}
	sort.Strings(taken)
	sort.Strings(free)
	d := map[string]string{"checked": strconv.Itoa(len(taken) + len(free)), "not checked": strconv.Itoa(failed),
		"note": "\"taken\" means the sign-up page says the name is in use: an account (or a reserved name) exists there. Checks that failed are not counted."}
	if len(taken) > 0 {
		d["taken"] = strings.Join(taken, ", ")
	}
	if len(free) > 0 {
		d["free"] = strings.Join(free, ", ")
	}
	return []models.Finding{finding("socialscan", "social", "", 0.6, d)}
}

// ---------------------------------------------------------------------------------------------------------- yt-dlp

// ytdlpInfo is the part of yt-dlp's -J output that is kept.
type ytdlpInfo struct {
	Title        string       `json:"title"`
	Uploader     string       `json:"uploader"`
	Channel      string       `json:"channel"`
	ChannelID    string       `json:"channel_id"`
	ChannelURL   string       `json:"channel_url"`
	Followers    int64        `json:"channel_follower_count"`
	Description  string       `json:"description"`
	WebpageURL   string       `json:"webpage_url"`
	EntriesCount int          `json:"playlist_count"`
	Entries      []ytdlpEntry `json:"entries"`
}

// ytdlpEntry is a video, or (for a channel with several tabs) a nested playlist of videos.
type ytdlpEntry struct {
	ID         string       `json:"id"`
	Title      string       `json:"title"`
	URL        string       `json:"url"`
	ViewCount  int64        `json:"view_count"`
	Duration   int64        `json:"duration"`
	UploadDate string       `json:"upload_date"`
	Entries    []ytdlpEntry `json:"entries"`
}

// flattenYtdlp lists the videos, descending into nested playlists (Videos, Shorts… tabs).
func flattenYtdlp(es []ytdlpEntry, depth int) []ytdlpEntry {
	var out []ytdlpEntry
	for _, e := range es {
		if len(e.Entries) > 0 && depth < 3 {
			out = append(out, flattenYtdlp(e.Entries, depth+1)...)
			continue
		}
		out = append(out, e)
	}
	return out
}

func parseYtdlp(in Inputs, args []string, out string) []models.Finding {
	var info ytdlpInfo
	raw := strings.TrimSpace(out)
	if i := strings.Index(raw, "{"); i > 0 {
		raw = raw[i:]
	}
	if json.Unmarshal([]byte(raw), &info) != nil || (info.Title == "" && len(info.Entries) == 0) {
		return nil
	}
	page := ""
	if len(args) > 0 {
		page = args[len(args)-1]
	}
	d := map[string]string{}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			d[k] = v
		}
	}
	set("channel", firstNonEmpty(info.Channel, info.Uploader, info.Title))
	set("channel id", info.ChannelID)
	set("channel page", firstNonEmpty(info.ChannelURL, info.WebpageURL, page))
	if info.Followers > 0 {
		set("subscribers", strconv.FormatInt(info.Followers, 10))
	}
	set("description", info.Description)
	if vids := flattenYtdlp(info.Entries, 0); len(vids) > 0 {
		set("videos listed", strconv.Itoa(len(vids)))
		var lines []string
		for _, e := range vids {
			l := e.Title
			if e.UploadDate != "" {
				l += " (" + e.UploadDate + ")"
			}
			if e.URL != "" {
				l += " " + e.URL
			}
			lines = append(lines, l)
		}
		set("videos", strings.Join(lines, "\n"))
	}
	return []models.Finding{finding("yt-dlp "+firstNonEmpty(info.Channel, info.Title, page), "social", firstNonEmpty(info.ChannelURL, info.WebpageURL, page), 0.8, d)}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// ------------------------------------------------------------------------------------------------------- gallery-dl

// galleryPages are the public profile pages gallery-dl is asked about for a typed username. Sites that need a sign-in give nothing.
func galleryPages(user string) []string {
	return []string{"https://www.flickr.com/photos/" + user, "https://imgur.com/user/" + user, "https://" + user + ".tumblr.com"}
}

// parseGalleryDl reads `gallery-dl -j`: one JSON list of messages, [2, {directory metadata}] or [3, "url", {file metadata}].
func parseGalleryDl(in Inputs, args []string, out string) []models.Finding {
	raw := strings.TrimSpace(out)
	if i := strings.Index(raw, "["); i > 0 {
		raw = raw[i:]
	}
	var msgs []json.RawMessage
	if json.Unmarshal([]byte(raw), &msgs) != nil || len(msgs) == 0 {
		return nil
	}
	type meta map[string]interface{}
	var urls []string
	cats := map[string]bool{}
	users := map[string]bool{}
	var first, last string
	var errs []string
	for _, m := range msgs {
		var parts []json.RawMessage
		if json.Unmarshal(m, &parts) != nil || len(parts) < 2 {
			continue
		}
		var kind int
		_ = json.Unmarshal(parts[0], &kind)
		if kind == -1 { // gallery-dl's own error message, e.g. {"error": "HttpError", "message": "..."}
			var e struct{ Error, Message string }
			_ = json.Unmarshal(parts[1], &e)
			errs = append(errs, strings.TrimSpace(e.Error+" "+e.Message))
			continue
		}
		var u string
		var md meta
		switch {
		case kind == 3 && len(parts) >= 3:
			_ = json.Unmarshal(parts[1], &u)
			_ = json.Unmarshal(parts[2], &md)
		case kind == 2:
			_ = json.Unmarshal(parts[1], &md)
		}
		if md != nil {
			if c, ok := md["category"].(string); ok {
				cats[c] = true
			}
			for _, k := range []string{"username", "user", "owner", "author"} {
				if s, ok := md[k].(string); ok && s != "" {
					users[s] = true
				}
			}
			if ds, ok := md["date"].(string); ok && len(ds) >= 10 {
				if first == "" || ds < first {
					first = ds
				}
				if ds > last {
					last = ds
				}
			}
		}
		if u != "" {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 && len(cats) == 0 {
		if len(errs) > 0 { // nothing read: say why, so it is a visible gap and not an empty result
			return []models.Finding{{Source: "gallery-dl", Category: "tooling", Status: models.StatusError, Details: map[string]string{"error": "gallery-dl could not read the page: " + errs[0]}}}
		}
		return nil
	}
	// The pictures among the listed files (at most galleryPictures) become image entities, which ARGUS's own safe image reader then
	// downloads and fingerprints like any other profile picture (public hosts only, size-limited). gallery-dl itself downloads nothing.
	var ents []models.Entity
	for _, u := range urls {
		if len(ents) >= galleryPictures {
			break
		}
		if isPictureURL(u) {
			ents = append(ents, models.Entity{Type: models.EntImage, Value: u})
		}
	}
	d := map[string]string{"files listed": strconv.Itoa(len(urls)), "site": strings.Join(keys(cats), ", "), "note": "gallery-dl downloaded nothing; up to " + strconv.Itoa(galleryPictures) + " listed pictures are read and fingerprinted by ARGUS's own image reader"}
	if len(users) > 0 {
		d["accounts named"] = strings.Join(keys(users), ", ")
	}
	if first != "" {
		d["dates"] = first[:10] + " → " + last[:10]
	}
	if len(urls) > 0 {
		d["files"] = strings.Join(urls, "\n")
	}
	page := ""
	if len(args) > 0 {
		page = args[len(args)-1]
	}
	f := finding("gallery-dl "+page, "social", page, 0.7, d)
	f.Entities = append(f.Entities, ents...)
	return []models.Finding{f}
}

// galleryPictures is how many of the pictures gallery-dl lists are fetched for fingerprinting.
const galleryPictures = 12

func isPictureURL(u string) bool {
	if !strings.HasPrefix(u, "https://") {
		return false
	}
	p := strings.ToLower(u)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	for _, e := range []string{".jpg", ".jpeg", ".png", ".gif", ".webp"} {
		if strings.HasSuffix(p, e) {
			return true
		}
	}
	return false
}

func keys(m map[string]bool) []string {
	var o []string
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}

var (
	linkookURL   = regexp.MustCompile(`https?://[^\s<>"')\]]+`)
	linkookEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
)

// parseLinkook reads linkook's text report. Its layout was not seen in a live run that found accounts (the sandbox has no network),
// so the parser takes only what is unambiguous in any layout: web addresses and e-mail addresses. Everything is a lead with low
// confidence, because a bare username matches different people on different sites; the whole report is kept in the tool output.
func parseLinkook(in Inputs, text string) []models.Finding {
	seenU, seenE := map[string]bool{}, map[string]bool{}
	var urls, emails []string
	for _, u := range linkookURL.FindAllString(text, -1) {
		u = strings.TrimRight(u, ".,;:")
		if !seenU[u] && len(urls) < 200 {
			seenU[u] = true
			urls = append(urls, u)
		}
	}
	for _, e := range linkookEmail.FindAllString(text, -1) {
		e = strings.ToLower(strings.TrimRight(e, ".,;:"))
		if !seenE[e] && len(emails) < 50 {
			seenE[e] = true
			emails = append(emails, e)
		}
	}
	if len(urls) == 0 && len(emails) == 0 {
		return nil
	}
	d := map[string]string{"accounts": strings.Join(urls, "\n"), "count": strconv.Itoa(len(urls)),
		"note": "accounts that linkook connected to the typed username. A bare username can belong to different people on different sites: check each one before treating them as one person"}
	if len(emails) > 0 {
		d["related e-mails"] = strings.Join(emails, ", ")
	}
	f := models.Finding{Source: "linkook " + in.Username, Category: "social", Status: models.StatusUncertain, Confidence: 0.4, Details: d}
	for _, u := range urls {
		f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: u})
	}
	for _, e := range emails {
		f.Entities = append(f.Entities, models.Entity{Type: models.EntEmail, Value: e})
	}
	return []models.Finding{f}
}

// ------------------------------------------------------------------------------------------------------------- xtf

// parseXtf reads `xtf --user-info`: one JSON object (username, display_name, bio, tweets_count, followers, following, joined), or an
// object with "error" when every backend failed (that becomes a gap, not a silent nothing).
func parseXtf(in Inputs, args []string, out string) []models.Finding {
	raw := strings.TrimSpace(out)
	if i := strings.Index(raw, "{"); i > 0 {
		raw = raw[i:]
	}
	var p struct {
		Username    string      `json:"username"`
		DisplayName string      `json:"display_name"`
		Bio         string      `json:"bio"`
		Tweets      interface{} `json:"tweets_count"`
		Followers   interface{} `json:"followers"`
		Following   interface{} `json:"following"`
		Joined      string      `json:"joined"`
		Error       string      `json:"error"`
	}
	if json.Unmarshal([]byte(raw), &p) != nil {
		return nil
	}
	name := firstNonEmpty(p.Username, in.Username)
	if p.Error != "" {
		f := finding("xtf @"+name, "social", "https://x.com/"+name, 0, map[string]string{"error": p.Error})
		f.Status = models.StatusError
		return []models.Finding{f}
	}
	if p.DisplayName == "" && p.Bio == "" && p.Joined == "" {
		return nil
	}
	num := func(v interface{}) string {
		if f, ok := v.(float64); ok && f > 0 {
			return strconv.FormatInt(int64(f), 10)
		}
		return ""
	}
	d := map[string]string{}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			d[k] = v
		}
	}
	set("name", p.DisplayName)
	set("bio", p.Bio)
	set("posts", num(p.Tweets))
	set("followers", num(p.Followers))
	set("following", num(p.Following))
	set("joined", p.Joined)
	set("profile page", "https://x.com/"+name)
	return []models.Finding{finding("xtf @"+name, "social", "https://x.com/"+name, 0.6, d)}
}
