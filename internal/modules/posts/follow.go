// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Following the found accounts: once the people are resolved, the public posts of the accounts that belong to the best-matching
// person are copied with the same collectors the operator can tick by hand. Only accounts tied to that person are read (never a
// namesake's, never a weak match), each at most once, a limited number in all, spaced out like the hand-ticked collectors. The
// places that show posts only after a sign-in are listed as gaps, so a missing feed never reads as "this account posts nothing".

const (
	// MaxFollowedAccounts is the most found accounts whose posts are copied in one case.
	MaxFollowedAccounts = 16
	// followScore is the least match score of a person whose accounts are followed (the primary person is always followed).
	followScore = 0.6
	// FollowModule is the name the followed accounts' findings carry.
	FollowModule = "postsfollow"
)

// accountModules are the collectors that find accounts: following runs when any of them ran.
var accountModules = []string{"social", "profiles", "profilecard", "people", "activity", "devtrace", "keys", "idproofs", "bskygraph", "codesearch",
	"syswrap", "footprint", "ens", "iddecode", "records", "mentions", "postsmastodon", "postsbluesky", "postsgithub", "postsinstagram"}

// signInOnly are the places that show an account's posts only to people who sign in, by platform key: they are named as gaps.
var signInOnly = map[string]string{
	"twitter":  "X (Twitter)",
	"tiktok":   "TikTok",
	"facebook": "Facebook",
	"linkedin": "LinkedIn",
	"threads":  "Threads",
	"snapchat": "Snapchat",
	"vk":       "VK",
	"discord":  "Discord",
	"onlyfans": "OnlyFans",
	"patreon":  "Patreon",
	"twitch":   "Twitch",
	"spotify":  "Spotify",
}

// followed is one account to copy: the collector, the name it takes and where the account was found.
type followed struct {
	module string
	arg    string
	plat   string // platform key, for de-duplication and gaps
	url    string
	person string
}

var (
	soUserPath = regexp.MustCompile(`^/users/(\d{1,12})(?:/|$)`)
	ucPath     = regexp.MustCompile(`^/channel/(UC[A-Za-z0-9_-]{22})(?:/|$)`)
	fediPath   = regexp.MustCompile(`^/@([A-Za-z0-9_.-]{1,64})/?$`)
	lemmyPath  = regexp.MustCompile(`^/u/([A-Za-z0-9_.-]{1,64})/?$`)
	wikiUser   = regexp.MustCompile(`^/wiki/User:([^/?#]{1,85})$`)
)

// firstSeg is the first part of a path, "" when there is none or it is a reserved page of the place.
func firstSeg(p string, reserved ...string) string {
	seg, _, _ := strings.Cut(strings.Trim(p, "/"), "/")
	seg = strings.TrimPrefix(seg, "@")
	for _, r := range reserved {
		if strings.EqualFold(seg, r) {
			return ""
		}
	}
	if !plainName.MatchString(seg) {
		return ""
	}
	return seg
}

// sub is the label in front of a host suffix ("name" for name.tumblr.com), "" for www or none.
func sub(host, suffix string) string {
	if !strings.HasSuffix(host, "."+suffix) {
		return ""
	}
	s := strings.TrimSuffix(host, "."+suffix)
	if s == "www" || strings.Contains(s, ".") || !subdomainName.MatchString(s) {
		return ""
	}
	return s
}

// followTarget says which collector copies an account found at this address, and the name it takes. The address decides, because
// a platform name alone does not say which server or which id; the platform only says which server software a host runs.
func followTarget(platform, handle, raw string) (module, arg string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", ""
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	path := u.EscapedPath()
	switch {
	case host == "github.com":
		if n := firstSeg(path, "orgs", "topics", "sponsors", "settings", "features", "about"); n != "" {
			return "postsgithub", n
		}
	case host == "instagram.com":
		if n := firstSeg(path, "p", "reel", "reels", "explore", "stories", "accounts"); n != "" {
			return "postsinstagram", n
		}
	case host == "reddit.com" || host == "old.reddit.com":
		seg := strings.Split(strings.Trim(path, "/"), "/")
		if len(seg) >= 2 && (seg[0] == "user" || seg[0] == "u") && plainName.MatchString(seg[1]) {
			return "postsreddit", seg[1]
		}
	case host == "t.me" || host == "telegram.me":
		p := strings.TrimPrefix(strings.Trim(path, "/"), "s/")
		if n := firstSeg(p, "joinchat", "addstickers", "share", "proxy"); n != "" && !strings.HasPrefix(n, "+") {
			return "poststelegram", n
		}
	case host == "bsky.app":
		seg := strings.Split(strings.Trim(path, "/"), "/")
		if len(seg) >= 2 && seg[0] == "profile" && strings.Contains(seg[1], ".") && !strings.HasPrefix(seg[1], "did:") {
			return "postsbluesky", strings.ToLower(seg[1])
		}
	case host == "news.ycombinator.com":
		if id := u.Query().Get("id"); id != "" && hnName.MatchString(id) {
			return "postshackernews", id
		}
	case host == "stackoverflow.com":
		if m := soUserPath.FindStringSubmatch(path); m != nil {
			return "poststackoverflow", m[1]
		}
	case host == "youtube.com" || host == "m.youtube.com":
		if m := ucPath.FindStringSubmatch(path); m != nil {
			return "postsyoutube", m[1]
		}
	case host == "medium.com":
		if strings.HasPrefix(strings.Trim(path, "/"), "@") {
			if n := firstSeg(path); n != "" {
				return "postsmedium", n
			}
		}
	case sub(host, "medium.com") != "":
		return "postsmedium", sub(host, "medium.com")
	case host == "dev.to":
		if n := firstSeg(path, "t", "search", "top", "latest", "settings"); n != "" {
			return "postsdevto", n
		}
	case sub(host, "tumblr.com") != "":
		return "poststumblr", sub(host, "tumblr.com")
	case host == "tumblr.com":
		if n := firstSeg(path, "blog", "explore", "dashboard", "tagged"); n != "" && subdomainName.MatchString(strings.ToLower(n)) {
			return "poststumblr", strings.ToLower(n)
		}
	case sub(host, "substack.com") != "":
		return "postssubstack", sub(host, "substack.com")
	case sub(host, "wordpress.com") != "":
		return "postswordpress", sub(host, "wordpress.com")
	case sub(host, "blogspot.com") != "":
		return "postsblogger", sub(host, "blogspot.com")
	case host == "gitlab.com":
		if n := firstSeg(path, "explore", "users", "groups", "dashboard", "help"); n != "" {
			return "postsgitlab", n
		}
	case host == "codeberg.org":
		if n := firstSeg(path, "explore", "user", "org"); n != "" {
			return "postscodeberg", n
		}
	case host == "pinterest.com" || strings.HasSuffix(host, ".pinterest.com"):
		if n := firstSeg(path, "pin", "search", "ideas", "today"); n != "" {
			return "postspinterest", n
		}
	case host == "vimeo.com":
		if n := firstSeg(path, "channels", "groups", "categories", "watch", "search"); n != "" && !isDigits(n) {
			return "postsvimeo", n
		}
	case host == "letterboxd.com":
		if n := firstSeg(path, "film", "films", "lists", "members", "journal", "search"); n != "" {
			return "postsletterboxd", n
		}
	case strings.HasSuffix(host, ".wikipedia.org"):
		if m := wikiUser.FindStringSubmatch(path); m != nil {
			name, _ := url.PathUnescape(m[1])
			return "postswikipedia", strings.ReplaceAll(name, "_", " ") + "@" + host
		}
	}
	// A fediverse address carries its server: name@server, for the server software the platform names.
	switch p := account.Platform(platform); {
	case p == "lemmy":
		if m := lemmyPath.FindStringSubmatch(path); m != nil {
			return "postslemmy", m[1] + "@" + host
		}
	case p == "mastodon" || p == "pixelfed" || p == "fediverse" || p == "misskey" || p == "peertube" || p == "pleroma" || p == "akkoma" || p == "friendica":
		if m := fediPath.FindStringSubmatch(path); m != nil {
			return "postsmastodon", m[1] + "@" + host
		}
		if h := strings.TrimPrefix(handle, "@"); strings.Count(h, "@") == 1 {
			return "postsmastodon", h
		}
	}
	return "", ""
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// followable picks the accounts to copy from the resolved people: the primary person and the others that match well, never a weak
// match. Accounts already copied (by a ticked collector or a second address of the same account) are left out.
func followable(rep *models.Report) (list []followed, gaps []followed) {
	done := map[string]bool{}
	for _, f := range rep.Findings {
		if f.PostSource != nil {
			done[account.Key(f.PostSource.Platform, f.PostSource.Handle)] = true
			done[f.Module+"|"+strings.ToLower(f.PostSource.Handle)] = true
			if m, arg := followTarget(f.PostSource.Platform, f.PostSource.Handle, f.PostSource.URL); m != "" {
				done[m+"|"+strings.ToLower(arg)] = true // the address the collector resolved the typed name to
			}
		}
	}
	people := make([]models.Identity, 0, len(rep.Identities))
	for _, id := range rep.Identities {
		if !id.Weak && (id.Primary || id.Score >= followScore) {
			people = append(people, id)
		}
	}
	sort.SliceStable(people, func(i, j int) bool {
		if people[i].Primary != people[j].Primary {
			return people[i].Primary
		}
		return people[i].Score > people[j].Score
	})
	gapSeen := map[string]bool{}
	for _, id := range people {
		type acct struct{ plat, handle, url string }
		var accts []acct
		for _, a := range id.Accounts {
			accts = append(accts, acct{a.Platform, a.Handle, a.URL})
		}
		for _, r := range id.Records { // cases saved before account summaries existed
			accts = append(accts, acct{r.Platform, "", r.URL})
		}
		for _, a := range accts {
			mod, arg := followTarget(a.plat, a.handle, a.url)
			if mod == "" {
				if name, ok := signInOnly[account.Platform(a.plat)]; ok && name != "" && a.url != "" && !gapSeen[account.Platform(a.plat)+"|"+strings.ToLower(a.url)] {
					gapSeen[account.Platform(a.plat)+"|"+strings.ToLower(a.url)] = true
					gaps = append(gaps, followed{plat: name, url: a.url, arg: a.handle, person: id.Label})
				}
				continue
			}
			k := mod + "|" + strings.ToLower(arg)
			if done[k] {
				continue
			}
			done[k] = true
			list = append(list, followed{module: mod, arg: arg, url: a.url, person: id.Label})
		}
	}
	if len(list) > MaxFollowedAccounts {
		list = list[:MaxFollowedAccounts]
	}
	return list, gaps
}

// FollowEnricher copies the public posts of the found accounts of the best-matching people, after they are resolved. on is the
// operator's switch (on by default; -no-follow-posts or the form turns it off).
func FollowEnricher(on bool) engine.Enricher {
	byModule := map[string]collector{}
	for _, s := range New() {
		byModule[s.c.module] = s.c
	}
	return engine.Enricher{Module: FollowModule, AnyOf: accountModules, Late: true, Run: func(ctx context.Context, c *httpx.Client, rep *models.Report, emit func(models.Finding)) {
		if !on {
			return
		}
		if rep.Ambiguity != "" {
			// several people plausibly match: whose accounts are whose is not known, so none is followed (a namesake is never read)
			const note = "several people plausibly match, so no found account was followed; pick one person and run again to copy their posts"
			emit(models.Finding{Source: "followed accounts' posts", Category: "posts", Status: models.StatusUncertain, Confidence: 0.9,
				PostSource: &models.PostSource{Platform: "followed accounts", Gap: true, Note: note},
				Details:    map[string]string{"gap": "ambiguous", "note": note}})
			return
		}
		list, gaps := followable(rep)
		var (
			mu    sync.Mutex
			found []models.Finding
			wg    sync.WaitGroup
			sem   = make(chan struct{}, 4)   // a few places at once
			locks = map[string]*sync.Mutex{} // one account at a time per place, so a place is never asked twice at once
		)
		for _, fo := range list {
			if locks[fo.module] == nil {
				locks[fo.module] = &sync.Mutex{}
			}
		}
		for _, fo := range list {
			col, ok := byModule[fo.module]
			if !ok {
				continue
			}
			fo := fo
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				locks[fo.module].Lock()
				defer locks[fo.module].Unlock()
				if ctx.Err() != nil {
					return
				}
				f := finding(col, fo.arg, col.fetch(ctx, c, fo.arg))
				f.Record = nil // after identity resolution: dated facts about the person, never their current values
				f.Details["followed from"] = fo.url
				f.Details["person"] = fo.person
				f.Details["collector"] = fo.module
				if f.PostSource != nil {
					f.PostSource.Followed, f.PostSource.Person = fo.url, fo.person
				}
				if f.Status == models.StatusError || f.Status == models.StatusNotFound {
					// keep the gap visible: an account that was found but could not be read is not an account with nothing
					f.Status = models.StatusUncertain
					if f.Details["note"] == "" {
						f.Details["note"] = f.Details["error"]
					}
				}
				mu.Lock()
				found = append(found, f)
				mu.Unlock()
			}()
		}
		wg.Wait()
		sort.SliceStable(found, func(i, j int) bool {
			return found[i].Source+found[i].Details["account"] < found[j].Source+found[j].Details["account"]
		})
		for _, f := range found {
			emit(f)
		}
		for _, g := range gaps {
			emit(models.Finding{Source: g.plat + " public posts", Category: "posts", Status: models.StatusUncertain, URL: g.url, Confidence: 0.9,
				PostSource: &models.PostSource{Platform: g.plat, Handle: g.arg, URL: g.url, Followed: g.url, Person: g.person, Gap: true, Note: g.plat + " shows posts only to people who sign in, and ARGUS never signs in: not collected"},
				Details:    map[string]string{"account": g.arg, "followed from": g.url, "person": g.person, "gap": "sign-in only", "note": g.plat + " shows posts only to people who sign in: not collected"}})
		}
		// The accounts copied now may share posts with the ones copied before: look again, and add only the new pairs.
		first := withPosts(rep)
		before := map[string]bool{}
		for _, f := range CrossPosts(first) {
			before[f.Details["account a"]+"|"+f.Details["account b"]] = true
		}
		for _, f := range CrossPosts(append(first, found...)) {
			if !before[f.Details["account a"]+"|"+f.Details["account b"]] {
				emit(f)
			}
		}
	}}
}

// withPosts gives the first pass's accounts their posts back: collectPosts moved them into rep.Posts before the people were resolved.
func withPosts(rep *models.Report) []models.Finding {
	at := map[string]int{}
	var out []models.Finding
	for _, p := range rep.Posts {
		k := account.Platform(p.Platform) + "|" + strings.ToLower(strings.TrimPrefix(p.Handle, "@"))
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, models.Finding{Status: models.StatusFound, PostSource: &models.PostSource{Platform: p.Platform, Handle: p.Handle}})
		}
		out[i].Posts = append(out[i].Posts, p)
	}
	return out
}
