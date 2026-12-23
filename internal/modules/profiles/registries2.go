// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"encoding/json"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// More keyless readers. Every one is one to three requests, shows how it matched, and keeps existence apart from attribution:
// a package, workspace or account that carries the typed name is a fact about the name; it is tied to a person only when the
// page links back to the typed GitHub or handle.

var (
	pypiBase     = "https://pypi.org"
	robloxBase   = "https://users.roblox.com"
	srhtBase     = "https://git.sr.ht"
	gitlabBase   = "https://gitlab.com"
	fediBaseFunc = func(host string) string { return "https://" + host }
)

func init() {
	enrichers = append(enrichers,
		enricher{"pypi", pypiPackage},
		enricher{"roblox", robloxUser},
		enricher{"sourcehut", sourcehut},
		enricher{"gitlab-projects", gitlabProjects},
		enricher{"fediverse", fediverseProfile},
	)
}

// pypiPackage: PyPI has no keyless user page (its user pages sit behind a bot check), but a package named like the handle
// publishes its author, e-mail and project links. The package counts as the person's only when it links back to the typed handle.
func pypiPackage(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var raw struct {
		Info map[string]any `json:"info"`
	}
	resp, err := c.Do(ctx, httpx.Request{URL: pypiBase + "/pypi/" + esc(strings.ToLower(user)) + "/json", Timeout: 15 * time.Second, MaxBody: 512 << 10})
	if bad := fetchFailed(ctx, pypiBase, resp, err); bad || json.Unmarshal(resp.Body, &raw) != nil || raw.Info == nil {
		return
	}
	str := func(k string) string { s, _ := raw.Info[k].(string); return s }
	links := []string{str("home_page"), str("package_url")}
	if pu, ok := raw.Info["project_urls"].(map[string]any); ok {
		for _, v := range pu {
			if s, ok := v.(string); ok {
				links = append(links, s)
			}
		}
	}
	linked := false
	var ents []models.Entity
	for _, l := range links {
		if strings.Contains(strings.ToLower(l), "github.com/"+strings.ToLower(user)+"/") || strings.EqualFold(strings.TrimSuffix(l, "/"), "https://github.com/"+user) {
			linked = true
		}
		if e, ok := siteEnt(l, false); ok && !strings.Contains(l, "pypi.org") {
			ents = append(ents, e)
		}
	}
	d := map[string]string{"area": "open source", "package": str("name"), "version": str("version"), "summary": str("summary")}
	util.Put(d, "author", str("author"))
	util.Put(d, "maintainer", str("maintainer"))
	conf := 0.3
	if linked {
		conf = 0.75
		d["attribution"] = "the package links to github.com/" + user
		d["linked back"] = "github.com/" + user
		var mails []string
		for _, k := range []string{"author_email", "maintainer_email"} {
			// the field is "Name <address>, Name <address>" as often as a bare address
			list, perr := mail.ParseAddressList(str(k))
			if perr != nil {
				list = nil
				if m, merr := mail.ParseAddress(str(k)); merr == nil {
					list = []*mail.Address{m}
				}
			}
			for _, m := range list {
				if e, ok := emailEnt(m.Address, false); ok {
					mails = append(mails, e.Value)
					ents = append(ents, e)
				}
			}
		}
		util.Put(d, "maintainer e-mail", strings.Join(mails, ", "))
	} else {
		d["note"] = "a package with this name exists; nothing on its page links it to the typed handle, so it may belong to someone else"
	}
	emit(profile("PyPI package", "https://pypi.org/project/"+esc(strings.ToLower(user))+"/", conf, d, ents...))
}

func robloxUser(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	body, _ := json.Marshal(map[string]any{"usernames": []string{user}, "excludeBannedUsers": false})
	resp, err := c.Do(ctx, httpx.Request{Method: "POST", URL: robloxBase + "/v1/usernames/users", Body: string(body), Timeout: 15 * time.Second, MaxBody: 64 << 10,
		Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if fetchFailed(ctx, robloxBase, resp, err) {
		return
	}
	var ids struct {
		Data []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
		} `json:"data"`
	}
	if json.Unmarshal(resp.Body, &ids) != nil || len(ids.Data) == 0 || !strings.EqualFold(ids.Data[0].Name, user) {
		return
	}
	id := ids.Data[0].ID
	d := map[string]string{"area": "gaming", "handle": ids.Data[0].Name, "numeric id": strconv.FormatInt(id, 10)}
	var u struct {
		Description string `json:"description"`
		Created     string `json:"created"`
		IsBanned    bool   `json:"isBanned"`
		DisplayName string `json:"displayName"`
	}
	if getJSON(ctx, c, robloxBase+"/v1/users/"+strconv.FormatInt(id, 10), &u) {
		util.Put(d, "bio", u.Description)
		util.Put(d, "created", u.Created)
		if u.IsBanned {
			d["banned"] = "yes"
		}
		if u.DisplayName != "" && !strings.EqualFold(u.DisplayName, user) {
			d["display name"] = u.DisplayName
		}
	}
	d["note"] = "the account exists under this username; its display name is a chosen label, not a real name"
	emit(profile("Roblox profile", "https://www.roblox.com/users/"+strconv.FormatInt(id, 10)+"/profile", 0.5, d))
}

func sourcehut(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	resp, err := c.Do(ctx, httpx.Request{URL: srhtBase + "/~" + esc(strings.ToLower(user)), Timeout: 15 * time.Second, MaxBody: 128 << 10})
	if fetchFailed(ctx, srhtBase, resp, err) {
		return
	}
	page := strings.ToLower(string(resp.Body))
	if !strings.Contains(page, "~"+strings.ToLower(user)) {
		return
	}
	d := map[string]string{"area": "open source", "note": "a public git profile exists under this name; the page gives no further public fields to read"}
	emit(profile("Sourcehut profile", "https://sr.ht/~"+esc(strings.ToLower(user))+"/", 0.4, d))
}

// gitlabProjects lists the public projects of an exact-match GitLab user with their dates and stars.
func gitlabProjects(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var us []struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
	}
	if !getJSON(ctx, c, gitlabBase+"/api/v4/users?username="+url.QueryEscape(user), &us) || len(us) == 0 || !strings.EqualFold(us[0].Username, user) {
		return
	}
	var ps []struct {
		Path           string   `json:"path_with_namespace"`
		Stars          int      `json:"star_count"`
		Forks          int      `json:"forks_count"`
		Created        string   `json:"created_at"`
		LastActivity   string   `json:"last_activity_at"`
		Topics         []string `json:"topics"`
		Description    string   `json:"description"`
		WebURL         string   `json:"web_url"`
		ForkedFromProj any      `json:"forked_from_project"`
	}
	if !getJSON(ctx, c, gitlabBase+"/api/v4/users/"+strconv.Itoa(us[0].ID)+"/projects?per_page=20&order_by=last_activity_at", &ps) || len(ps) == 0 {
		return
	}
	var names []string
	topics := map[string]bool{}
	stars := 0
	oldest, newest := "", ""
	for _, p := range ps {
		names = append(names, p.Path)
		stars += p.Stars
		for _, t := range p.Topics {
			topics[t] = true
		}
		if p.Created != "" && (oldest == "" || p.Created < oldest) {
			oldest = p.Created
		}
		if p.LastActivity > newest {
			newest = p.LastActivity
		}
	}
	var tl []string
	for t := range topics {
		tl = append(tl, t)
	}
	d := map[string]string{"area": "open source", "public projects (latest 20)": strconv.Itoa(len(ps)), "examples": list3(names), "stars received": strconv.Itoa(stars)}
	util.Put(d, "oldest of these projects", oldest)
	util.Put(d, "last activity", newest)
	if len(tl) > 0 {
		sortStrings(tl)
		util.Put(d, "topics", strings.Join(tl[:min(len(tl), 8)], ", "))
	}
	emit(profile("GitLab projects", gitlabBase+"/"+esc(user), 0.7, d))
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// fediverseProfile reads a name@server handle on Pixelfed (Mastodon-compatible lookup), PeerTube and Lemmy: one request each,
// to the server the operator typed. A handle without a server is not asked about.
func fediverseProfile(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	name, host, ok := strings.Cut(strings.TrimPrefix(user, "@"), "@")
	if !ok || name == "" || !strings.Contains(host, ".") || strings.ContainsAny(host, "/ :") {
		return
	}
	base := fediBaseFunc(host)
	var pf struct {
		DisplayName string `json:"display_name"`
		Note        string `json:"note"`
		URL         string `json:"url"`
		Followers   int    `json:"followers_count"`
		Statuses    int    `json:"statuses_count"`
		CreatedAt   string `json:"created_at"`
		Avatar      string `json:"avatar"`
	}
	if getJSON(ctx, c, base+"/api/v1/accounts/lookup?acct="+url.QueryEscape(name), &pf) && pf.URL != "" {
		d := map[string]string{"followers": strconv.Itoa(pf.Followers), "posts": strconv.Itoa(pf.Statuses), "server": host}
		util.Put(d, "display name", pf.DisplayName)
		util.Put(d, "bio", stripTags(pf.Note))
		util.Put(d, "created", pf.CreatedAt)
		util.Put(d, "avatar", pf.Avatar)
		emit(profile("Fediverse account (Mastodon API) "+name+"@"+host, pf.URL, 0.7, d, nameEnt(d, nil)...))
		return
	}
	var pt struct {
		Name, DisplayName, Description, CreatedAt, URL string
		FollowersCount                                 int `json:"followersCount"`
	}
	if getJSON(ctx, c, base+"/api/v1/accounts/"+url.PathEscape(name), &pt) && pt.Name != "" && pt.URL != "" {
		d := map[string]string{"followers": strconv.Itoa(pt.FollowersCount), "server": host}
		util.Put(d, "display name", pt.DisplayName)
		util.Put(d, "bio", pt.Description)
		util.Put(d, "created", pt.CreatedAt)
		emit(profile("PeerTube account "+name+"@"+host, pt.URL, 0.65, d, nameEnt(d, nil)...))
		return
	}
	var lm struct {
		PersonView struct {
			Person struct {
				Name        string `json:"name"`
				DisplayName string `json:"display_name"`
				Bio         string `json:"bio"`
				Published   string `json:"published"`
				ActorID     string `json:"actor_id"`
				Banned      bool   `json:"banned"`
			} `json:"person"`
			Counts struct {
				PostCount    int `json:"post_count"`
				CommentCount int `json:"comment_count"`
			} `json:"counts"`
		} `json:"person_view"`
	}
	if getJSON(ctx, c, base+"/api/v3/user?username="+url.QueryEscape(name), &lm) && lm.PersonView.Person.Name != "" {
		p := lm.PersonView.Person
		d := map[string]string{"posts": strconv.Itoa(lm.PersonView.Counts.PostCount), "comments": strconv.Itoa(lm.PersonView.Counts.CommentCount), "server": host}
		util.Put(d, "display name", p.DisplayName)
		util.Put(d, "bio", p.Bio)
		util.Put(d, "created", p.Published)
		emit(profile("Lemmy account "+name+"@"+host, util.FirstNonEmpty(p.ActorID, base+"/u/"+name), 0.65, d, nameEnt(d, nil)...))
	}
}
