// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package app assembles a ready-to-run engine (HTTP client, shared searcher,
// all modules) from one Options value. The CLI and the web UI both build
// engines through it, so they always behave identically.
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/modules/activity"
	"github.com/sudosoc/argus/internal/modules/ahmia"
	"github.com/sudosoc/argus/internal/modules/asn"
	"github.com/sudosoc/argus/internal/modules/bizreg"
	"github.com/sudosoc/argus/internal/modules/breach"
	"github.com/sudosoc/argus/internal/modules/bskygraph"
	"github.com/sudosoc/argus/internal/modules/codesearch"
	"github.com/sudosoc/argus/internal/modules/company"
	"github.com/sudosoc/argus/internal/modules/contextual"
	"github.com/sudosoc/argus/internal/modules/crypto"
	"github.com/sudosoc/argus/internal/modules/devtrace"
	"github.com/sudosoc/argus/internal/modules/docmeta"
	"github.com/sudosoc/argus/internal/modules/domain"
	"github.com/sudosoc/argus/internal/modules/dorks"
	"github.com/sudosoc/argus/internal/modules/ens"
	"github.com/sudosoc/argus/internal/modules/footprint"
	"github.com/sudosoc/argus/internal/modules/iddecode"
	"github.com/sudosoc/argus/internal/modules/idproofs"
	"github.com/sudosoc/argus/internal/modules/images"
	"github.com/sudosoc/argus/internal/modules/ip"
	"github.com/sudosoc/argus/internal/modules/keyed"
	"github.com/sudosoc/argus/internal/modules/keys"
	"github.com/sudosoc/argus/internal/modules/lookalike"
	"github.com/sudosoc/argus/internal/modules/mentions"
	"github.com/sudosoc/argus/internal/modules/people"
	"github.com/sudosoc/argus/internal/modules/phone"
	"github.com/sudosoc/argus/internal/modules/posts"
	"github.com/sudosoc/argus/internal/modules/profilecard"
	"github.com/sudosoc/argus/internal/modules/profiles"
	"github.com/sudosoc/argus/internal/modules/records"
	"github.com/sudosoc/argus/internal/modules/sanctions"
	"github.com/sudosoc/argus/internal/modules/secretscan"
	"github.com/sudosoc/argus/internal/modules/sitefiles"
	"github.com/sudosoc/argus/internal/modules/social"
	"github.com/sudosoc/argus/internal/modules/syswrap"
	"github.com/sudosoc/argus/internal/modules/uploads"
	"github.com/sudosoc/argus/internal/modules/webhistory"
)

// Options is the complete configuration of one engine.
type Options struct {
	// HistoryPath is where earlier readings of each public profile are kept (empty: no history is kept or compared).
	HistoryPath string
	// engine / transport
	Workers        int
	Timeout        time.Duration
	Retries        int
	Proxies        []string
	Insecure       bool
	InFlight       int // max simultaneous HTTP requests (0 = default)
	Modules        []string
	Derive         bool
	KeepAll        bool
	NoPivot        bool // do not follow discovered emails/domains/IPs/usernames
	NoEarlyPivot   bool // wait for the whole first pass before following any lead (by default stated e-mails, domains and IPs start as soon as they appear)
	NoEarlyEnrich  bool // wait for the whole first pass before reading the found accounts' own pages (by default each is read as soon as it is found)
	NoSiteHistory  bool // check the sites in the site list's order, keeping no history of how each answered (by default usually reliable sites go first)
	MaxPivots      int
	Discover       bool          // automatic discovery: adaptive depth, unconfirmed leads wait for approval
	MaxDepth       int           // ceiling for adaptive rounds
	DiscoverBudget time.Duration // time allowed for the following rounds
	PivotDepth     int
	Browser        bool // read LinkedIn public profiles with the local headless browser when HTTP is refused
	Aggressive     bool // maximum coverage: derive usernames, verify hits, deeper/wider pivoting, more dorks

	// social
	SitesFile  string
	Categories []string
	Verify     bool
	SiteTier   int      // scan strength: 1 quick, 2 core, 3 extended, 4 wide, 5 all (the CLI and UI default); 0 = extended
	AllSites   bool     // ignore the list of sites disabled by -selftest-sites
	OnlySites  []string // check just these site names (re-run of the failed checks)

	// dorks / footprint
	// NameModules are the collectors the operator ticked to search a name the run finds (plan.NamePivotModules only).
	NameModules []string
	NoWayback   bool // skip the Internet Archive query in the domain module
	// NoFollowPosts stops copying the public posts of the accounts found for the best-matching person (on by default).
	NoFollowPosts bool
	DorkEngines   []string
	DorkDelay     time.Duration
	MaxDorks      int
	Searcher      *dorks.Searcher // optional: share rate-limit state across engines

	// syswrap
	Tools       []string
	ToolsFile   string
	ToolTimeout time.Duration
	// Keys resolves an API provider from the settings store to its key and whether it is enabled.
	Keys func(provider string) (string, bool)
}

// Defaults returns the options used when a flag or UI field is left unset.
func Defaults() Options {
	return Options{
		Workers: 200, Timeout: 12 * time.Second, Retries: 1,
		DorkEngines: []string{"brave", "bing", "duckduckgo", "google"},
		DorkDelay:   3 * time.Second, MaxDorks: 200, MaxPivots: 30, PivotDepth: 3,
	}
}

// Built is an engine plus a few facts about how it was configured.
type Built struct {
	Engine      *engine.Engine
	SocialSites int
}

// Build wires every module into a new engine. New modules are registered here,
// once, for both front ends.
func Build(o Options) (*Built, error) {
	o = o.applyPreset()
	httpClient, err := httpx.New(httpx.Options{
		Timeout: o.Timeout, Retries: o.Retries, Proxies: o.Proxies, InsecureTLS: o.Insecure, MaxInFlight: o.InFlight,
	})
	if err != nil {
		return nil, err
	}
	eng := engine.New(engine.Config{
		Workers: o.Workers, Modules: o.Modules, DeriveFromName: o.Derive, KeepAll: o.KeepAll,
		Pivot: !o.NoPivot, EarlyPivots: !o.NoPivot && !o.NoEarlyPivot, EarlyEnrich: !o.NoEarlyEnrich, MaxPivots: o.MaxPivots, PivotDepth: o.PivotDepth, HistoryPath: o.HistoryPath,
		NoArchive: o.NoWayback, Proxied: len(o.Proxies) > 0, NameModules: o.NameModules,
		Adaptive: o.Discover, MaxDepth: o.MaxDepth, TimeBudget: o.DiscoverBudget, ApproveLeads: o.Discover,
	}, httpClient)

	eng.Meta = map[string]string{
		"aggressive": strconv.FormatBool(o.Aggressive), "verify_social": strconv.FormatBool(o.Verify),
		"browser": strconv.FormatBool(o.Browser), "proxies": strconv.Itoa(len(o.Proxies)), "wayback": strconv.FormatBool(!o.NoWayback), "follow_posts": strconv.FormatBool(!o.NoFollowPosts), "site_tier": social.LevelNames[min(max(o.SiteTier, social.LevelExtended), social.LevelAll)-1],
	}

	socialMod, err := social.New(social.Config{
		SitesFile: ResolveSites(o.SitesFile), Categories: o.Categories, Verify: o.Verify, Tier: o.SiteTier,
		DisabledFile: disabledFile(o.AllSites), DeadFile: deadFile(o.AllSites), HistoryFile: siteHistoryFile(o.NoSiteHistory), OnlySites: o.OnlySites, RetryBudget: retryBudget(),
	})
	if err != nil {
		return nil, fmt.Errorf("social module: %w", err)
	}
	eng.Register(socialMod)

	// One Searcher is shared so dorks and footprint together respect the
	// per-engine rate limit and blocked-engine state.
	searcher := o.Searcher
	if searcher == nil {
		if searcher, err = dorks.NewSearcher(o.DorkEngines, o.DorkDelay); err != nil {
			return nil, fmt.Errorf("search engines: %w", err)
		}
	}
	dorkMod, err := dorks.New(dorks.Config{Searcher: searcher, MaxDorks: o.MaxDorks})
	if err != nil {
		return nil, fmt.Errorf("dorks module: %w", err)
	}
	eng.Register(dorkMod)

	footMod, err := footprint.New(footprint.Config{Searcher: searcher})
	if err != nil {
		return nil, fmt.Errorf("footprint module: %w", err)
	}
	eng.Register(footMod)

	// Tools named with -tools are split between the default module and the opt-in one (socialscan, yt-dlp, gallery-dl).
	defTools, optTools := syswrap.Split(o.Tools)
	if len(o.Tools) == 0 || len(defTools) > 0 {
		sysMod, err := syswrap.New(syswrap.Config{Tools: defTools, ToolsFile: o.ToolsFile, TimeoutCap: o.ToolTimeout, Keys: o.Keys, Proxy: firstProxy(o.Proxies)})
		if err != nil {
			return nil, fmt.Errorf("syswrap module: %w", err)
		}
		eng.Register(sysMod)
	}
	if len(o.Tools) == 0 || len(optTools) > 0 {
		optMod, err := syswrap.New(syswrap.Config{Tools: optTools, Optional: true, TimeoutCap: o.ToolTimeout, Keys: o.Keys, Proxy: firstProxy(o.Proxies)})
		if err != nil {
			return nil, fmt.Errorf("syswrap opt-in module: %w", err)
		}
		eng.Register(optMod)
	}

	eng.Register(domain.New(domain.Config{Wayback: !o.NoWayback}))
	eng.Register(ip.New())
	eng.Register(profiles.New())
	eng.Register(company.New())
	eng.Register(people.New(people.Config{Searcher: searcher, Browser: o.Browser}))
	eng.Register(images.New())
	eng.Register(breach.New())
	eng.Register(sitefiles.New())
	eng.Register(bizreg.New())
	eng.Register(mentions.New())
	eng.Register(ahmia.New())
	eng.Register(devtrace.New())
	eng.Register(docmeta.New())
	eng.Register(records.New())
	eng.Register(activity.New())
	eng.Register(phone.New())
	eng.Register(crypto.New())
	eng.Register(ens.New())
	eng.Register(asn.New())
	eng.Register(iddecode.New())
	eng.Register(keys.New())
	eng.Register(idproofs.New())
	eng.Register(keyed.New(o.Keys))
	eng.Register(lookalike.New())
	eng.Register(uploads.New())
	eng.Register(contextual.New())
	eng.Register(webhistory.New())
	eng.Register(sanctions.New())
	eng.Register(bskygraph.New())
	eng.Register(codesearch.New())
	eng.Register(profilecard.New())
	eng.AddEnricher(profilecard.Enricher())
	if !o.NoWayback {
		eng.AddEnricher(profilecard.HistoryEnricher()) // after the people are resolved: archived copies of the best match's own profile pages
	}
	eng.AddEnricher(keys.KeyoxideEnricher()) // after profilecard's: Keyoxide profiles linked from the pages it read; only when keys ran
	eng.Register(secretscan.New())           // opt-in: clones the typed GitHub user's public repositories to look for leaked credentials
	for _, m := range posts.New() {          // opt-in: copies public posts only when named
		eng.Register(m)
	}
	eng.AddEnricher(people.LinkedInEnricher(o.Browser))     // LinkedIn profiles linked from pages and bios read so far; only when people ran
	eng.AddEnricher(posts.CrossPostEnricher())              // when any posts collector ran: the same text or link published on two of the accounts
	eng.AddEnricher(posts.FollowEnricher(!o.NoFollowPosts)) // after the people are resolved: the public posts of the best match's found accounts

	return &Built{Engine: eng, SocialSites: socialMod.SiteCount()}, nil
}

// ResolveSites returns the explicit sites path, or the first installed
// WhatsMyName list found in the standard Linux data locations (placed there by
// install.sh), or "" to fall back to the small embedded list.
func ResolveSites(explicit string) string {
	if explicit != "" {
		return explicit
	}
	var dirs []string
	if d := os.Getenv("ARGUS_DATA"); d != "" {
		dirs = append(dirs, d)
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		dirs = append(dirs, x+"/argus")
	} else if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, h+"/.local/share/argus")
	}
	dirs = append(dirs, "/usr/local/share/argus", "/usr/share/argus")
	for _, d := range dirs {
		p := d + "/sites.json"
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p
		}
	}
	return ""
}

// applyPreset expands Aggressive into the individual knobs (only raising them,
// never lowering something the operator set explicitly).
func (o Options) applyPreset() Options {
	if !o.Aggressive {
		return o
	}
	o.Derive = true
	o.Verify = true
	if o.MaxPivots < 80 {
		o.MaxPivots = 80
	}
	if o.PivotDepth < 4 {
		o.PivotDepth = 4
	}
	if o.MaxDorks < 500 {
		o.MaxDorks = 500
	}
	return o
}

// DataDir is where argus keeps downloaded/generated data: $ARGUS_DATA,
// else $XDG_DATA_HOME/argus, else ~/.local/share/argus.
func DataDir() string {
	if d := os.Getenv("ARGUS_DATA"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return x + "/argus"
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h + "/.local/share/argus"
	}
	return ""
}

// DisabledSitesPath is the file written by the site self-test.
func DisabledSitesPath() string {
	if d := DataDir(); d != "" {
		return d + "/sites-disabled.json"
	}
	return ""
}

func disabledFile(all bool) string {
	if all {
		return ""
	}
	return DisabledSitesPath()
}

// siteHistoryFile is where how each site answered in earlier runs is kept (next to the disabled list), so the username scan can
// check the usually reliable sites first; empty when switched off or when there is no data directory.
func siteHistoryFile(off bool) string {
	if off || DisabledSitesPath() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(DisabledSitesPath()), "site-history.json")
}

// deadFile is where definitions found gone are counted (next to the disabled list); empty when every site is wanted.
func deadFile(all bool) string {
	if all || DisabledSitesPath() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(DisabledSitesPath()), "dead-sites.json")
}

// retryBudget is the time the username scan's second pass may take: ARGUS_RETRY_BUDGET_S seconds (default 90).
func retryBudget() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("ARGUS_RETRY_BUDGET_S")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return social.DefaultRetryBudget
}

// firstProxy is the address handed to wrapped tools: the first -proxy value, or "".
func firstProxy(p []string) string {
	if len(p) == 0 {
		return ""
	}
	return p[0]
}
