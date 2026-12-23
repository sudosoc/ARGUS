// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"html"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

func githubProfile(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Login, Name, Company, Blog, Location, Email, Bio string
		TwitterUsername                                  string `json:"twitter_username"`
		PublicRepos                                      int    `json:"public_repos"`
		PublicGists                                      int    `json:"public_gists"`
		Followers                                        int    `json:"followers"`
		Following                                        int    `json:"following"`
		CreatedAt                                        string `json:"created_at"`
		UpdatedAt                                        string `json:"updated_at"`
		Hireable                                         *bool  `json:"hireable"`
		HTMLURL                                          string `json:"html_url"`
		AvatarURL                                        string `json:"avatar_url"`
		Type                                             string `json:"type"`
	}
	if !getJSON(ctx, c, ghAPI+"/users/"+esc(user), &r) || r.Login == "" {
		return
	}
	d := map[string]string{}
	util.Put(d, "name", r.Name)
	util.Put(d, "company", r.Company)
	util.Put(d, "location", r.Location)
	util.Put(d, "bio", r.Bio)
	util.Put(d, "website", r.Blog)
	util.Put(d, "public email", r.Email)
	util.Put(d, "twitter", r.TwitterUsername)
	util.Put(d, "account type", r.Type)
	util.Put(d, "created", r.CreatedAt)
	util.Put(d, "last active", r.UpdatedAt)
	d["public repos"] = strconv.Itoa(r.PublicRepos)
	d["followers"] = strconv.Itoa(r.Followers)
	d["following"] = strconv.Itoa(r.Following)
	util.Put(d, "avatar", r.AvatarURL)

	var ents []models.Entity
	if e, ok := emailEnt(r.Email, true); ok {
		ents = append(ents, e)
	}
	if e, ok := siteEnt(r.Blog, true); ok {
		ents = append(ents, e)
	}
	if e, ok := userEnt(r.TwitterUsername, true); ok {
		ents = append(ents, e)
	}
	if r.Name != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: r.Name})
	}
	emit(profile("GitHub profile", r.HTMLURL, 0.95, d, ents...))
	if strings.TrimSpace(r.Name) == "" {
		githubNameFallbacks(ctx, c, user, emit)
	}
	// The account's public SSH keys are read with the other hosts' keys (sshkeys.go), so a key can be matched across them.
}

// githubCommits reads author identities from recent commits of the user's own
// repositories. Git stores the author's e-mail in every commit.
func githubCommits(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var repos []struct {
		Name string `json:"name"`
		Fork bool   `json:"fork"`
	}
	if !getJSON(ctx, c, "https://api.github.com/users/"+esc(user)+"/repos?sort=pushed&per_page=30&type=owner", &repos) {
		return
	}
	emails := map[string]string{}
	names := map[string]bool{}
	checked := 0
	for _, rp := range repos {
		if rp.Fork || checked >= 3 {
			continue
		}
		checked++
		var commits []struct {
			Commit struct {
				Author struct {
					Name  string `json:"name"`
					Email string `json:"email"`
				} `json:"author"`
			} `json:"commit"`
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
		}
		if !getJSON(ctx, c, "https://api.github.com/repos/"+esc(user)+"/"+esc(rp.Name)+"/commits?author="+esc(user)+"&per_page=100", &commits) {
			continue
		}
		for _, cm := range commits {
			if !strings.EqualFold(cm.Author.Login, user) {
				continue
			}
			if e, ok := emailEnt(cm.Commit.Author.Email, true); ok {
				emails[e.Value] = rp.Name
			}
			if n := strings.TrimSpace(cm.Commit.Author.Name); n != "" {
				names[n] = true
			}
		}
	}
	if len(emails) == 0 && len(names) == 0 {
		return
	}
	d := map[string]string{"note": "git commit metadata of the user's own repositories"}
	var ents []models.Entity
	var el, nl []string
	for e, repo := range emails {
		el = append(el, e+" (in "+repo+")")
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: e, Strong: true})
	}
	for n := range names {
		nl = append(nl, n)
	}
	sort.Strings(nl)
	for _, n := range nl {
		ents = append(ents, models.Entity{Type: models.EntName, Value: n})
	}
	util.Put(d, "commit e-mails", strings.Join(el, ", "))
	util.Put(d, "commit author names", strings.Join(nl, ", "))
	emit(profile("GitHub commit identities", "https://github.com/"+user, 0.9, d, ents...))
}

func keybase(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Them []*struct {
			Basics struct {
				Username string `json:"username"`
			} `json:"basics"`
			Pictures struct {
				Primary struct {
					URL string `json:"url"`
				} `json:"primary"`
			} `json:"pictures"`
			Profile struct {
				FullName string `json:"full_name"`
				Location string `json:"location"`
				Bio      string `json:"bio"`
			} `json:"profile"`
			Proofs struct {
				All []struct {
					ProofType  string `json:"proof_type"`
					Nametag    string `json:"nametag"`
					ServiceURL string `json:"service_url"`
				} `json:"all"`
			} `json:"proofs_summary"`
		} `json:"them"`
	}
	if !getJSON(ctx, c, "https://keybase.io/_/api/1.0/user/lookup.json?fields=basics,profile,pictures,proofs_summary&usernames="+esc(user), &r) ||
		len(r.Them) == 0 || r.Them[0] == nil {
		return
	}
	k := r.Them[0]
	d := map[string]string{}
	util.Put(d, "full name", k.Profile.FullName)
	util.Put(d, "location", k.Profile.Location)
	util.Put(d, "bio", k.Profile.Bio)
	util.Put(d, "avatar", k.Pictures.Primary.URL)
	var ents []models.Entity
	var proofs []string
	for _, p := range k.Proofs.All {
		proofs = append(proofs, p.ProofType+": "+p.Nametag)
		switch p.ProofType {
		case "dns", "generic_web_site":
			if e, ok := siteEnt(p.Nametag, true); ok {
				ents = append(ents, e)
			}
		case "twitter", "github", "reddit", "hackernews", "mastodon", "facebook":
			if e, ok := userEnt(strings.SplitN(p.Nametag, "@", 2)[0], true); ok {
				ents = append(ents, e)
			}
		}
	}
	util.Put(d, "cryptographically verified accounts", strings.Join(proofs, ", "))
	if k.Profile.FullName != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: k.Profile.FullName})
	}
	emit(profile("Keybase identity proofs", "https://keybase.io/"+user, 0.97, d, ents...))
}

func gitlab(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r []struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		Username  string `json:"username"`
		State     string `json:"state"`
		WebURL    string `json:"web_url"`
		AvatarURL string `json:"avatar_url"`
	}
	if !getJSON(ctx, c, "https://gitlab.com/api/v4/users?username="+esc(user), &r) || len(r) == 0 {
		return
	}
	d := map[string]string{"state": r[0].State, "id": strconv.Itoa(r[0].ID)}
	util.Put(d, "name", r[0].Name)
	util.Put(d, "avatar", r[0].AvatarURL)
	var ents []models.Entity
	if r[0].Name != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: r[0].Name})
	}
	emit(profile("GitLab profile", r[0].WebURL, 0.9, d, ents...))
}

// npm exposes maintainer e-mail addresses in package metadata.
func npm(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Total   int `json:"total"`
		Objects []struct {
			Package struct {
				Name      string `json:"name"`
				Publisher struct {
					Username string `json:"username"`
					Email    string `json:"email"`
				} `json:"publisher"`
				Maintainers []struct {
					Username string `json:"username"`
					Email    string `json:"email"`
				} `json:"maintainers"`
			} `json:"package"`
		} `json:"objects"`
	}
	if !getJSON(ctx, c, "https://registry.npmjs.org/-/v1/search?size=10&text=maintainer:"+esc(user), &r) || len(r.Objects) == 0 {
		return
	}
	emails := map[string]bool{}
	var pkgs []string
	for _, o := range r.Objects {
		pkgs = append(pkgs, o.Package.Name)
		if strings.EqualFold(o.Package.Publisher.Username, user) {
			emails[strings.ToLower(o.Package.Publisher.Email)] = true
		}
		for _, m := range o.Package.Maintainers {
			if strings.EqualFold(m.Username, user) {
				emails[strings.ToLower(m.Email)] = true
			}
		}
	}
	d := map[string]string{"packages (sample)": strings.Join(pkgs, ", "), "total packages": strconv.Itoa(r.Total)}
	var ents []models.Entity
	var el []string
	for e := range emails {
		if ent, ok := emailEnt(e, true); ok {
			el = append(el, ent.Value)
			ents = append(ents, ent)
		}
	}
	util.Put(d, "maintainer e-mail", strings.Join(el, ", "))
	emit(profile("npm maintainer", "https://www.npmjs.com/~"+user, 0.9, d, ents...))
}

func hackerNews(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		ID      string `json:"id"`
		About   string `json:"about"`
		Karma   int    `json:"karma"`
		Created int64  `json:"created"`
	}
	if !getJSON(ctx, c, "https://hacker-news.firebaseio.com/v0/user/"+esc(user)+".json", &r) || r.ID == "" {
		return
	}
	d := map[string]string{"karma": strconv.Itoa(r.Karma),
		"created": time.Unix(r.Created, 0).UTC().Format("2006-01-02")}
	about := stripTags(r.About)
	util.Put(d, "about", about)
	var ents []models.Entity
	for _, e := range emailsIn(about) {
		ents = append(ents, models.Entity{Type: models.EntEmail, Value: e, Strong: true})
	}
	emit(profile("Hacker News profile", "https://news.ycombinator.com/user?id="+user, 0.9, d, ents...))
}

func devTo(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Name, Summary, Location string
		GithubUsername          string `json:"github_username"`
		TwitterUsername         string `json:"twitter_username"`
		WebsiteURL              string `json:"website_url"`
		ProfileImage            string `json:"profile_image"`
		JoinedAt                string `json:"joined_at"`
		Username                string `json:"username"`
	}
	if !getJSON(ctx, c, "https://dev.to/api/users/by_username?url="+esc(user), &r) || r.Username == "" {
		return
	}
	d := map[string]string{}
	util.Put(d, "name", r.Name)
	util.Put(d, "summary", r.Summary)
	util.Put(d, "location", r.Location)
	util.Put(d, "website", r.WebsiteURL)
	util.Put(d, "github", r.GithubUsername)
	util.Put(d, "twitter", r.TwitterUsername)
	util.Put(d, "joined", r.JoinedAt)
	util.Put(d, "avatar", r.ProfileImage)
	var ents []models.Entity
	if e, ok := siteEnt(r.WebsiteURL, true); ok {
		ents = append(ents, e)
	}
	for _, u := range []string{r.GithubUsername, r.TwitterUsername} {
		if e, ok := userEnt(u, true); ok {
			ents = append(ents, e)
		}
	}
	emit(profile("DEV Community profile", "https://dev.to/"+user, 0.9, d, ents...))
}

func dockerHub(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Username    string `json:"username"`
		FullName    string `json:"full_name"`
		Location    string `json:"location"`
		Company     string `json:"company"`
		Type        string `json:"type"`
		DateJoined  string `json:"date_joined"`
		GravatarURL string `json:"gravatar_url"`
	}
	if !getJSON(ctx, c, "https://hub.docker.com/v2/users/"+esc(user)+"/", &r) || r.Username == "" {
		return
	}
	d := map[string]string{}
	util.Put(d, "name", r.FullName)
	util.Put(d, "location", r.Location)
	util.Put(d, "company", r.Company)
	util.Put(d, "joined", r.DateJoined)
	util.Put(d, "type", r.Type)
	util.Put(d, "avatar", r.GravatarURL)
	emit(profile("Docker Hub profile", "https://hub.docker.com/u/"+user, 0.85, d))
}

// mastodonLookup is the account lookup URL up to the name; tests point it at a local server.
var mastodonLookup = "https://mastodon.social/api/v1/accounts/lookup?acct="

func mastodon(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		DisplayName string `json:"display_name"`
		Avatar      string `json:"avatar"`
		Note        string `json:"note"`
		URL         string `json:"url"`
		Followers   int    `json:"followers_count"`
		Statuses    int    `json:"statuses_count"`
		CreatedAt   string `json:"created_at"`
		Noindex     bool   `json:"noindex"`
		Moved       *struct {
			Acct string `json:"acct"`
			URL  string `json:"url"`
		} `json:"moved"`
		Fields []struct {
			Name       string `json:"name"`
			Value      string `json:"value"`
			VerifiedAt string `json:"verified_at"`
		} `json:"fields"`
	}
	if !getJSON(ctx, c, mastodonLookup+esc(user), &r) || r.URL == "" || r.Noindex { // noindex: the account asked not to be listed
		return
	}
	d := map[string]string{"followers": strconv.Itoa(r.Followers), "posts": strconv.Itoa(r.Statuses)}
	util.Put(d, "display name", r.DisplayName)
	util.Put(d, "bio", stripTags(r.Note))
	util.Put(d, "avatar", r.Avatar)
	util.Put(d, "created", r.CreatedAt)
	var ents []models.Entity
	for _, f := range r.Fields {
		v := stripTags(f.Value)
		util.Put(d, "field: "+f.Name, v)
		if e, ok := siteEnt(v, true); ok {
			// verified_at is set when the server fetched the linked page and found a rel="me" link back to this profile: a two-way proof
			if f.VerifiedAt != "" {
				e.Basis = "link verified by the Mastodon server (rel=me back to this profile, " + f.VerifiedAt + ")"
				d["verified link: "+f.Name] = v + " (verified " + f.VerifiedAt + ")"
			}
			ents = append(ents, e)
		}
	}
	if r.Moved != nil && r.Moved.URL != "" {
		d["moved to"] = util.FirstNonEmpty(r.Moved.Acct, r.Moved.URL)
		d["note"] = "the account says it moved to another server; the new account is the live one"
		if e, ok := userEnt(r.Moved.Acct, false); ok && strings.Contains(r.Moved.Acct, "@") {
			ents = append(ents, e)
		}
	}
	emit(profile("Mastodon (mastodon.social)", r.URL, 0.85, d, ents...))
}

func stackOverflow(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Items []struct {
			DisplayName  string `json:"display_name"`
			Location     string `json:"location"`
			WebsiteURL   string `json:"website_url"`
			Link         string `json:"link"`
			Reputation   int    `json:"reputation"`
			CreationDate int64  `json:"creation_date"`
			ProfileImage string `json:"profile_image"`
			AccountID    int    `json:"account_id"`
		} `json:"items"`
	}
	if !getJSON(ctx, c, stackexBase+"/2.3/users?pagesize=5&site=stackoverflow&inname="+esc(user), &r) {
		return
	}
	for _, it := range r.Items {
		if !strings.EqualFold(it.DisplayName, user) {
			continue
		}
		d := map[string]string{"reputation": strconv.Itoa(it.Reputation),
			"member since": time.Unix(it.CreationDate, 0).UTC().Format("2006-01-02"),
			"note":         "matched by exact display name only; may be a different person"}
		util.Put(d, "location", it.Location)
		util.Put(d, "website", it.WebsiteURL)
		util.Put(d, "avatar", it.ProfileImage)
		var ents []models.Entity
		if e, ok := siteEnt(it.WebsiteURL, false); ok {
			ents = append(ents, e)
		}
		emit(profile("Stack Overflow profile", it.Link, 0.5, d, ents...))
		stackNetwork(ctx, c, it.AccountID, emit)
		return
	}
}

func lichess(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		ID, Username string
		Profile      struct {
			RealName string `json:"realName"`
			Location string `json:"location"`
			Bio      string `json:"bio"`
			Links    string `json:"links"`
			Country  string `json:"country"`
		} `json:"profile"`
		CreatedAt int64 `json:"createdAt"`
	}
	if !getJSON(ctx, c, "https://lichess.org/api/user/"+esc(user), &r) || r.ID == "" {
		return
	}
	d := map[string]string{"created": time.UnixMilli(r.CreatedAt).UTC().Format("2006-01-02")}
	util.Put(d, "real name", r.Profile.RealName)
	util.Put(d, "location", r.Profile.Location)
	util.Put(d, "country", r.Profile.Country)
	util.Put(d, "bio", r.Profile.Bio)
	util.Put(d, "links", r.Profile.Links)
	var ents []models.Entity
	if r.Profile.RealName != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: r.Profile.RealName})
	}
	emit(profile("Lichess profile", "https://lichess.org/@/"+user, 0.85, d, ents...))
}

func chessCom(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Name      string `json:"name"`
		Location  string `json:"location"`
		Country   string `json:"country"`
		URL       string `json:"url"`
		JoinedAt  int64  `json:"joined"`
		Followers int    `json:"followers"`
		Avatar    string `json:"avatar"`
	}
	if !getJSON(ctx, c, "https://api.chess.com/pub/player/"+esc(strings.ToLower(user)), &r) || r.URL == "" {
		return
	}
	d := map[string]string{"followers": strconv.Itoa(r.Followers),
		"joined": time.Unix(r.JoinedAt, 0).UTC().Format("2006-01-02")}
	util.Put(d, "name", r.Name)
	util.Put(d, "location", r.Location)
	util.Put(d, "country", r.Country)
	util.Put(d, "avatar", r.Avatar)
	var ents []models.Entity
	if r.Name != "" {
		ents = append(ents, models.Entity{Type: models.EntName, Value: r.Name})
	}
	emit(profile("Chess.com profile", r.URL, 0.85, d, ents...))
}

func reddit(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	var r struct {
		Data struct {
			Name         string  `json:"name"`
			Created      float64 `json:"created_utc"`
			LinkKarma    int     `json:"link_karma"`
			CommentKarma int     `json:"comment_karma"`
			IconImg      string  `json:"icon_img"`
			Subreddit    struct {
				PublicDescription string `json:"public_description"`
				Title             string `json:"title"`
			} `json:"subreddit"`
		} `json:"data"`
	}
	if !getJSON(ctx, c, "https://www.reddit.com/user/"+esc(user)+"/about.json", &r) || r.Data.Name == "" {
		return
	}
	d := map[string]string{"link karma": strconv.Itoa(r.Data.LinkKarma), "comment karma": strconv.Itoa(r.Data.CommentKarma),
		"created": time.Unix(int64(r.Data.Created), 0).UTC().Format("2006-01-02")}
	util.Put(d, "bio", r.Data.Subreddit.PublicDescription)
	util.Put(d, "display title", r.Data.Subreddit.Title)
	util.Put(d, "avatar", html.UnescapeString(r.Data.IconImg))
	emit(profile("Reddit profile", "https://www.reddit.com/user/"+user, 0.85, d))
}

var stackexBase = "https://api.stackexchange.com"

// stackNetwork lists the other Stack Exchange sites the same account is on (the network account id ties them together).
func stackNetwork(ctx context.Context, c *httpx.Client, accountID int, emit func(models.Finding)) {
	if accountID == 0 {
		return
	}
	var r struct {
		Items []struct {
			SiteName   string `json:"site_name"`
			SiteURL    string `json:"site_url"`
			UserType   string `json:"user_type"`
			Reputation int    `json:"reputation"`
		} `json:"items"`
	}
	if !getJSON(ctx, c, stackexBase+"/2.3/users/"+strconv.Itoa(accountID)+"/associated?pagesize=40", &r) || len(r.Items) < 2 {
		return
	}
	var parts []string
	for _, it := range r.Items {
		parts = append(parts, it.SiteName+" ("+strconv.Itoa(it.Reputation)+")")
	}
	emit(profile("Stack Exchange network", "https://stackexchange.com/users/"+strconv.Itoa(accountID), 0.5,
		map[string]string{"sites": strconv.Itoa(len(r.Items)), "accounts": strings.Join(parts, ", "), "note": "matched through the Stack Overflow account found by exact display name; it may be a different person"}))
}
