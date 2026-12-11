// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

//go:embed instagram.py
var instagramScript string

// instaTimeout bounds a whole read; Instaloader's own waiting is switched off, so this is only a safety net.
var instaTimeout = 150 * time.Second

// instaRetryWait is the pause before the one retry after a network failure (tests shorten it).
var instaRetryWait = 4 * time.Second

// instaPosts is how many posts are read (ARGUS_INSTAGRAM_POSTS, at most 200).
func instaPosts() int {
	n := 24
	if v := os.Getenv("ARGUS_INSTAGRAM_POSTS"); v != "" {
		fmt.Sscanf(v, "%d", &n)
	}
	if n < 0 {
		n = 0
	}
	if n > 200 {
		n = 200
	}
	return n
}

// instaloaderBin finds the program (ARGUS_TOOL_INSTALOADER_BIN, or instaloader on PATH).
func instaloaderBin() string {
	if b := os.Getenv("ARGUS_TOOL_INSTALOADER_BIN"); b != "" {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
		return ""
	}
	p, _ := exec.LookPath("instaloader")
	return p
}

// pythonOf returns the interpreter an installed script runs with: the one named on its first line (a virtualenv's),
// so the helper sees the same Instaloader.
func pythonOf(bin string) string {
	if b, err := os.ReadFile(bin); err == nil && bytes.HasPrefix(b, []byte("#!")) {
		line := strings.SplitN(string(b[2:]), "\n", 2)[0]
		f := strings.Fields(line)
		if len(f) > 0 && strings.Contains(f[len(f)-1], "python") {
			return f[len(f)-1]
		}
		if len(f) > 1 && f[0] == "/usr/bin/env" {
			return f[1]
		}
	}
	if d, err := filepath.EvalSymlinks(bin); err == nil {
		if py := filepath.Join(filepath.Dir(d), "python"); fileExists(py) {
			return py
		}
	}
	return "python3"
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

type igProfile struct {
	UserID      int64    `json:"userid"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	Biography   string   `json:"biography"`
	Followers   int      `json:"followers"`
	Followees   int      `json:"followees"`
	MediaCount  int      `json:"mediacount"`
	IGTVCount   int      `json:"igtvcount"`
	Private     bool     `json:"is_private"`
	Verified    bool     `json:"is_verified"`
	ExternalURL string   `json:"external_url"`
	Category    string   `json:"business_category_name"`
	Business    bool     `json:"is_business_account"`
	Picture     string   `json:"profile_pic_url"`
	PublicStory bool     `json:"has_public_story"`
	BioHashtags []string `json:"biography_hashtags"`
	BioMentions []string `json:"biography_mentions"`
}

type igPost struct {
	Shortcode string   `json:"shortcode"`
	Date      string   `json:"date"`
	Caption   string   `json:"caption"`
	Hashtags  []string `json:"hashtags"`
	Mentions  []string `json:"mentions"`
	Likes     int      `json:"likes"`
	Comments  int      `json:"comments"`
	URL       string   `json:"url"`
	IsVideo   bool     `json:"is_video"`
	Typename  string   `json:"typename"`
	Media     int      `json:"mediacount"`
	Access    string   `json:"accessibility_caption"`
	Title     string   `json:"title"`
	VideoURL  string   `json:"video_url"`
	Views     int      `json:"video_views"`
	Seconds   float64  `json:"video_seconds"`
	Location  *struct {
		Name string  `json:"name"`
		Lat  float64 `json:"lat"`
		Lng  float64 `json:"lng"`
	} `json:"location"`
	More      []string `json:"more_media"`
	Tagged    []string `json:"tagged"`
	Sponsored bool     `json:"sponsored"`
	Pinned    bool     `json:"pinned"`
}

type igOut struct {
	Error   string    `json:"error"`
	Detail  string    `json:"detail"`
	Partial string    `json:"partial"`
	Private bool      `json:"private"`
	Profile igProfile `json:"profile"`
	Posts   []igPost  `json:"posts"`
}

func instagram(ctx context.Context, _ *httpx.Client, handle string) result {
	name := strings.TrimPrefix(handle, "@")
	profileURL := "https://www.instagram.com/" + name + "/"
	bin := instaloaderBin()
	if bin == "" {
		return result{URL: profileURL, Note: "Instaloader is not installed (./install.sh installs it, or set ARGUS_TOOL_INSTALOADER_BIN): nothing was read"}
	}
	dir, err := os.MkdirTemp("", "argus-ig-")
	if err != nil {
		return result{URL: profileURL, Note: "no temporary folder: " + err.Error()}
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "instagram.py")
	if err := os.WriteFile(script, []byte(instagramScript), 0o600); err != nil {
		return result{URL: profileURL, Note: err.Error()}
	}
	started := time.Now().UTC()
	res := runInstaloader(ctx, bin, script, dir, name, profileURL)
	if strings.Contains(res.Note, "could not be reached") && ctx.Err() == nil { // one more try for a passing network hiccup (never for a refusal)
		select {
		case <-time.After(instaRetryWait):
			res = runInstaloader(ctx, bin, script, dir, name, profileURL)
		case <-ctx.Done():
		}
	}
	res.Evidence = append(res.Evidence, models.Evidence{Kind: "tool", URL: profileURL, FetchedAt: started, Module: "postsinstagram", Access: instaAccess(res),
		Note: "read with Instaloader, never signed in; " + strings.TrimSpace(res.Note)})
	return res
}

// instaAccess names the outcome of an Instaloader read in the same words as a page fetch.
func instaAccess(r result) string {
	n := r.Note
	switch {
	case strings.Contains(n, "asked to sign in"):
		return "sign_in"
	case strings.Contains(n, "too many requests"), strings.Contains(n, "refused"):
		return "rate_limited"
	case strings.Contains(n, "no Instagram account"):
		return "not_found"
	case strings.Contains(n, "could not be reached"), strings.Contains(n, "did not answer"), strings.Contains(n, "could not be run"), strings.Contains(n, "not installed"):
		return "network"
	}
	return "ok"
}

func runInstaloader(ctx context.Context, bin, script, dir, name, profileURL string) result {
	cctx, cancel := context.WithTimeout(ctx, instaTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, pythonOf(bin), "-I", script, name, fmt.Sprint(instaPosts()))
	cmd.Dir = dir
	// A clean environment: no session, no credentials and no home directory for Instaloader to find.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LANG=C.UTF-8", "HTTPS_PROXY=" + os.Getenv("HTTPS_PROXY"), "HTTP_PROXY=" + os.Getenv("HTTP_PROXY"), "NO_PROXY=" + os.Getenv("NO_PROXY"),
		"SSL_CERT_FILE=" + os.Getenv("SSL_CERT_FILE"), "REQUESTS_CA_BUNDLE=" + os.Getenv("REQUESTS_CA_BUNDLE")}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	runErr := cmd.Run()
	return parseInstagram(stdout.Bytes(), name, profileURL, runErr, cctx.Err() != nil)
}

// parseInstagram turns the helper's JSON into items, the profile record and a plain note.
func parseInstagram(out []byte, name, profileURL string, runErr error, timedOut bool) result {
	res := result{URL: profileURL}
	var o igOut
	if err := json.Unmarshal(bytes.TrimSpace(out), &o); err != nil {
		switch {
		case timedOut:
			res.Note = "Instagram did not answer in time: stopped"
		case runErr != nil:
			res.Note = "Instaloader could not be run: " + runErr.Error()
		default:
			res.Note = "Instaloader printed something unreadable: stopped"
		}
		return res
	}
	switch o.Error {
	case "":
	case "not_found":
		res.Note = "no Instagram account with this name"
		return res
	case "not_installed":
		res.Note = "Instaloader is not installed in the Python that runs it: nothing was read"
		return res
	case "login_required":
		res.Note = "Instagram asked to sign in: an account is needed to read this, so nothing was read (the account may exist)"
		return res
	case "rate_limited":
		res.Note = "Instagram refused the request (too many requests): not read, try later"
		return res
	default:
		res.Note = "Instagram could not be reached: " + short(o.Detail)
		return res
	}

	pr := o.Profile
	rec := &models.Record{Platform: "Instagram", URL: profileURL, Name: strings.TrimSpace(pr.FullName), Bio: pr.Biography, Photo: pr.Picture, Self: true,
		Usernames: []string{"instagram:" + strings.ToLower(name)}, Verified: pr.Verified, Private: o.Private || pr.Private,
		Stats: map[string]string{"followers": fmt.Sprint(pr.Followers), "following": fmt.Sprint(pr.Followees), "posts": fmt.Sprint(pr.MediaCount)}}
	if rec.Name != "" {
		rec.NameKind = "profile" // the name field the owner filled in
	}
	if pr.IGTVCount > 0 {
		rec.Stats["long_videos"] = fmt.Sprint(pr.IGTVCount)
	}
	if u := strings.TrimSpace(pr.ExternalURL); strings.HasPrefix(u, "http") {
		rec.Websites = append(rec.Websites, u)
	}
	rec.Emails = extract.Emails(pr.Biography)
	rec.Phones = extract.Phones(pr.Biography)
	d := map[string]string{"followers": fmt.Sprint(pr.Followers), "following": fmt.Sprint(pr.Followees), "posts": fmt.Sprint(pr.MediaCount)}
	if pr.IGTVCount > 0 {
		d["long videos"] = fmt.Sprint(pr.IGTVCount)
	}
	if pr.Verified {
		d["verified"] = "yes"
	}
	if pr.Business {
		d["business account"] = "yes"
		if pr.Category != "" {
			d["business category"] = pr.Category
		}
	}
	if pr.PublicStory {
		d["public story"] = "has one now (not read)"
	}
	if pr.UserID != 0 {
		d["numeric id"] = fmt.Sprint(pr.UserID)
	}
	if pr.FullName != "" {
		d["name"] = pr.FullName
	}
	if pr.Biography != "" {
		d["bio"] = pr.Biography
	}
	if len(rec.Websites) > 0 {
		d["website"] = rec.Websites[0] // the link the owner set on the profile: listed as a lead like other profile website fields
	}
	res.Record, res.Details = rec, d
	if o.Private || pr.Private {
		d["private"] = "yes: the account is private; only the profile card is public, no posts were read"
		res.Note = "the account is private: its posts need a follower, so none were read"
		return res
	}
	for _, p := range o.Posts {
		post := models.Post{Platform: "Instagram", Handle: name, ID: p.Shortcode, URL: "https://www.instagram.com/p/" + p.Shortcode + "/", Time: p.Date, Kind: "post",
			Text: clip(strings.TrimSpace(p.Caption), maxText), Likes: p.Likes, Replies: p.Comments, Links: links(p.Caption)}
		for _, t := range p.Hashtags {
			post.Tags = append(post.Tags, strings.ToLower(t))
		}
		post.Mentions = append(post.Mentions, p.Mentions...)
		post.Mentions = append(post.Mentions, p.Tagged...) // people tagged in the picture
		if p.URL != "" {
			post.Media = []string{p.URL}
		}
		for _, m := range p.More {
			if len(post.Media) < maxMedia && m != p.URL {
				post.Media = append(post.Media, m)
			}
		}
		if p.Location != nil {
			post.Place, post.Lat, post.Lon = p.Location.Name, p.Location.Lat, p.Location.Lng
		}
		if post.Text == "" && p.Access != "" {
			post.Text = "(picture) " + clip(p.Access, 300) // Instagram's own description of the picture
		}
		post.Tags, post.Mentions = uniq(post.Tags), uniq(post.Mentions)
		res.Items = append(res.Items, post)
	}
	switch o.Partial {
	case "":
	case "rate_limited":
		res.Note = "Instagram stopped after " + fmt.Sprint(len(res.Items)) + " posts (too many requests); partial"
	case "login_required":
		res.Note = "Instagram asked to sign in after " + fmt.Sprint(len(res.Items)) + " posts; partial"
	default:
		res.Note = "the connection stopped after " + fmt.Sprint(len(res.Items)) + " posts; partial"
	}
	return res
}

func short(s string) string {
	if len(s) > 160 {
		return s[:160] + "…"
	}
	return s
}
