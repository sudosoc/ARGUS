// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Command argus is an API-less OSINT reconnaissance tool (CLI and web UI).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/demo"
	"github.com/sudosoc/argus/internal/doctor"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/files"
	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/social"
	"github.com/sudosoc/argus/internal/output"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/settings"
	"github.com/sudosoc/argus/internal/snapshot"
	"github.com/sudosoc/argus/internal/web"
)

func main() {
	log.SetOutput(quietLog{os.Stderr})
	os.Exit(run())
}

// quietLog drops the Go HTTP/2 client's own complaints about frame types it does not know (some CDNs send them);
// they are harmless and drown the scan output. Everything else on the standard logger is passed through.
type quietLog struct{ w *os.File }

func (q quietLog) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "unhandled response frame type") {
		return len(p), nil
	}
	return q.w.Write(p)
}

func run() int {
	def := app.Defaults()
	var (
		fullName   = flag.String("n", "", "full name")
		username   = flag.String("u", "", "username / handle")
		email      = flag.String("e", "", "email address")
		phone      = flag.String("p", "", "phone number (international format, e.g. +15551234567)")
		domain     = flag.String("d", "", "domain, website or social-profile URL")
		ipAddr     = flag.String("ip", "", "IP address")
		company    = flag.String("c", "", "company / organisation name")
		location   = flag.String("l", "", "location (city / country) to focus searches")
		alias      = flag.String("a", "", "nickname / alias / known-as")
		asnFlag    = flag.String("asn", "", "autonomous system number, e.g. AS13335")
		wallet     = flag.String("w", "", "Bitcoin or Ethereum wallet address")
		coordsFlag = flag.String("coords", "", "a place as latitude,longitude (decimal degrees): nearby pictures and places, links to map and photo search")
		dateFrom   = flag.String("date-from", "", "start of a period of interest, YYYY-MM-DD (news, archive copies and searches in that period)")
		dateTo     = flag.String("date-to", "", "end of the period, YYYY-MM-DD (default: same day)")
		fileArgs   multiFlag
		notesFile  = flag.String("notes-file", "", "file with text to treat as a profile: a CV, a LinkedIn page you copied from your own browser, a bio")
		contact    = flag.String("contact", "", "your contact e-mail, sent only to sec.gov in the User-Agent (the SEC requires it) for the records module")
		useBrowser = flag.Bool("browser", false, "read LinkedIn public profiles with your installed Chrome/Edge (headless, logged out) when plain HTTP is refused")
		aggress    = flag.Bool("aggressive", false, "maximum coverage: derive usernames, verify hits, deeper and wider pivoting, more dorks")
		depth      = flag.Int("pivot-depth", def.PivotDepth, "rounds of following discovered leads")
		discover   = flag.Bool("discover", false, "automatic discovery: keep following confirmed leads while they produce new evidence (up to -max-depth); unconfirmed leads wait for your approval; everything is logged")
		maxDepth   = flag.Int("max-depth", 5, "with -discover: most rounds of following")
		discBudget = flag.Duration("discover-budget", 0, "with -discover: time allowed for the following rounds, e.g. 10m (0 = no limit)")

		webAddr  = flag.String("web", "", "start the web UI on this address instead of scanning (e.g. 127.0.0.1:8080)")
		webToken = flag.String("web-token", "", "access token for the web UI (default: random, printed at startup)")
		webMax   = flag.Int("web-max-scans", 2, "maximum concurrent scans in the web UI")

		modules    = flag.String("modules", "", "comma-separated modules to run (default: all applicable)")
		showVer    = flag.Bool("version", false, "print version and exit")
		snapURL    = flag.String("snapshot", "", "keep a dated copy of one public page as evidence (WARC + SHA-256 manifest) in the -o directory (default ./snapshots), then exit")
		snapShot   = flag.Bool("screenshot", false, "with -snapshot: also save a PNG with your local Chrome/Edge")
		snapOTS    = flag.Bool("timestamp", false, "with -snapshot: send only the SHA-256 of the WARC to public OpenTimestamps calendars and keep the .ots proof (opt-in; contacts a third party)")
		snapSave   = flag.Bool("archive-save", false, "with -snapshot: also ask the Internet Archive to save the page (opt-in; sends the page address to archive.org)")
		bundleSeal = flag.String("bundle-seal", "", "encrypt a case/report file with a passphrase (age format) so it can be shared, then exit")
		bundleOpen = flag.String("bundle-open", "", "decrypt a bundle made with -bundle-seal, then exit")
		bundleOut  = flag.String("bundle-out", "", "output file for -bundle-seal / -bundle-open (never overwrites; passphrase from ARGUS_BUNDLE_PASSPHRASE or stdin)")
		cacheDir   = flag.String("cache-dir", "", "keep read pages on disk (0600, one hour by default, 200 MB at most) so a repeated run is faster and lighter on the sites; off unless set (or ARGUS_CACHE_DIR)")
		demoFlag   = flag.Bool("demo", false, "add a fictional training case to the saved cases (nothing is collected) and exit")
		doctorFlag = flag.Bool("doctor", false, "check the optional external tools and report what is missing")
		updateFlag = flag.Bool("update", false, "update this installation (runs update.sh from the source checkout) and exit")
		listMods   = flag.Bool("list-modules", false, "list modules and exit")
		goalFlag   = flag.String("goal", "", "collect only what answers one question: identify | verify | exposure | infrastructure (default: every collector that applies)")
		planOnly   = flag.Bool("plan", false, "show what would be collected, from which of your inputs and where it would be sent, then exit without collecting")
		brandHash  = flag.Bool("brand-hash", false, "print the perceptual hash of each picture address or file given after the options (to list site default pictures in ARGUS_BRAND_HASHES), and exit")
		selfTest   = flag.Bool("selftest-sites", false, "test every social site against a known account, disable unreliable ones, and exit")
		allSites   = flag.Bool("all-sites", false, "use every social site, including ones a self-test disabled")
		workers    = flag.Int("workers", def.Workers, "concurrent workers in the shared pool")
		inflight   = flag.Int("inflight", 0, "maximum simultaneous HTTP requests (default 110; lower it on weak networks)")
		timeout    = flag.Duration("timeout", def.Timeout, "per-request timeout")
		retries    = flag.Int("retries", def.Retries, "retries on transient network errors / 429 / 5xx")
		proxies    = flag.String("proxy", "", "comma-separated proxies (http://, socks5://), rotated round-robin")
		proxyFile  = flag.String("proxy-file", "", "file with one proxy URL per line")
		insecure   = flag.Bool("insecure", false, "skip TLS certificate verification")
		sitesFile  = flag.String("sites", "", "custom site list in WhatsMyName JSON format")
		categories = flag.String("categories", "", "restrict social sites to these categories (comma-separated)")
		siteTier   = flag.String("site-tier", "all", "scan strength, how many username sites to probe: quick (about 480 most popular), core (about 1,100), extended (about 3,200), wide (about 5,400, adds non-forum sites), all (about 10,600, default: nothing is left out)")
		verify     = flag.Bool("verify", false, "re-test hits with a random canary username to drop false positives")
		derive     = flag.Bool("derive", false, "derive candidate usernames from the full name")
		noPivot    = flag.Bool("no-pivot", false, "do not follow discovered emails/domains/IPs/usernames")
		noEarly    = flag.Bool("no-early-pivot", false, "wait for the whole first pass before following any lead (by default e-mails, domains and IPs the person stated are followed as soon as they appear)")
		noSiteHist = flag.Bool("no-site-history", false, "check sites in the site list's order and keep no record of how each answered (by default sites that usually answer quickly go first and usually blocked or slow ones last; none is skipped for it)")
		noEarlyEn  = flag.Bool("no-early-enrich", false, "wait for the whole first pass before reading the found accounts' own profile pages (by default each account is read as soon as it is found)")
		maxPivots  = flag.Int("max-pivots", def.MaxPivots, "maximum discovered leads to follow")
		noWayback  = flag.Bool("no-wayback", false, "send nothing to the Internet Archive (domain module, archive history, profile history)")
		noFollow   = flag.Bool("no-follow-posts", false, "do not copy the public posts of the accounts found for the best-matching person")
		outDir     = flag.String("o", "", "output directory for reports (omit to skip export)")
		formats    = flag.String("formats", "json,csv,txt", "report formats: "+output.Formats)
		verbose    = flag.Bool("v", false, "keep not-found/error records in exported reports")
		dorkEngine = flag.String("dork-engines", strings.Join(def.DorkEngines, ","), "search engines for dorking, tried in order")
		maxDorks   = flag.Int("max-dorks", def.MaxDorks, "maximum dorks to run")
		dorkDelay  = flag.Duration("dork-delay", def.DorkDelay, "minimum delay between requests to one search engine")
		tools      = flag.String("tools", "", "external tools for the syswrap module (default: all installed)")
		toolsFile  = flag.String("tools-file", "", "JSON file defining extra external-tool wrappers")
		toolCap    = flag.Duration("tool-timeout", 0, "cap on any external tool runtime (0 = per-tool default)")
		noColor    = flag.Bool("no-color", false, "disable colour output")
		quiet      = flag.Bool("quiet", false, "print only the final result: with -o the written paths, otherwise one summary line (errors still go to standard error)")
		jsonOut    = flag.Bool("json", false, "with -plan or -doctor: print JSON instead of text (a plan lists collectors, what each reads and where it sends; typed values are never included)")
		exitCodes  = flag.Bool("exit-codes", false, "stable exit codes for scripts (or ARGUS_EXIT_CODES=1): 0 ok, 1 failed, 2 bad input, 3 finished with real coverage gaps, 4 several people match, 130 interrupted")
		complete   = flag.String("completion", "", "print a shell completion script (bash, zsh or fish) generated from this program's flags, then exit")
		netCheck   = flag.Bool("net", false, "with -doctor: also check name resolution, HTTPS through your proxy and the clock (sends two DNS lookups and one HEAD request to api.github.com; nothing about any investigation)")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: argus [options]\n       argus -web 127.0.0.1:8080\n\nAll identifiers are optional; with none given on a terminal you are prompted.\n\n")
		flag.PrintDefaults()
	}
	flag.Var(&fileArgs, "file", "analyse a picture, PDF, Word/Excel/PowerPoint/OpenDocument, text or video file (repeatable); read locally, nothing is uploaded")
	flag.Parse()
	if *contact != "" {
		_ = os.Setenv("ARGUS_CONTACT", *contact)
	}

	if *complete != "" {
		if err := writeCompletion(os.Stdout, *complete, "argus", flag.CommandLine, completionValues()); err != nil {
			fmt.Fprintln(os.Stderr, "argus:", err)
			return exitInput
		}
		return 0
	}
	if *showVer {
		v := "SUDOSOC ARGUS " + engine.Version
		if engine.Commit != "" {
			v += " (" + engine.Commit
			if engine.BuildDate != "" {
				v += ", built " + engine.BuildDate
			}
			v += ")"
		}
		fmt.Println(v)
		fmt.Println("Copyright (C) 2026 Seif, SUDOSOC. Licensed under the GNU AGPL-3.0-only. Source: https://github.com/sudosoc/ARGUS")
		return 0
	}
	if code, ok := trustCommands(); ok {
		return code
	}
	if *doctorFlag {
		return runDoctor(*netCheck, *jsonOut, *webAddr)
	}
	if *cacheDir != "" {
		fetch.DiskDir = *cacheDir
	}
	if *demoFlag {
		dir := web.DefaultCaseDir()
		if id := web.SaveCase(dir, demo.Report()); id != "" {
			fmt.Println("demo case saved:", id, "in", dir, "(open it from the web UI's case list)")
			return 0
		}
		fmt.Fprintln(os.Stderr, "error: could not save the demo case")
		return 1
	}
	if *snapURL != "" {
		return runSnapshot(*snapURL, *outDir, *snapShot, snapshot.Extra{Timestamp: *snapOTS, Archive: *snapSave})
	}
	if *bundleSeal != "" {
		return runBundle(true, *bundleSeal, *bundleOut)
	}
	if *bundleOpen != "" {
		return runBundle(false, *bundleOpen, *bundleOut)
	}
	if *updateFlag {
		return runUpdate(flag.Args())
	}

	ui := output.NewConsole(*noColor)
	if extra := flag.Args(); len(extra) > 0 && !*brandHash {
		ui.Warn("ignored extra words after the options: %s. Put a value that has spaces in quotes, e.g. -n \"First Last\"; -u takes one handle.", strings.Join(extra, " "))
	}

	proxyList := splitCSV(*proxies)
	if *proxyFile != "" {
		lines, err := readLines(*proxyFile)
		if err != nil {
			ui.Error("proxy file: %v", err)
			return 2
		}
		proxyList = append(proxyList, lines...)
	}

	opts := app.Options{
		Workers: *workers, Timeout: *timeout, Retries: *retries, Proxies: proxyList, Insecure: *insecure, InFlight: *inflight,
		Modules: splitCSV(*modules), Derive: *derive, KeepAll: *verbose,
		NoPivot: *noPivot, NoEarlyPivot: *noEarly, NoEarlyEnrich: *noEarlyEn, NoSiteHistory: *noSiteHist, MaxPivots: *maxPivots, PivotDepth: *depth, Discover: *discover, MaxDepth: *maxDepth, DiscoverBudget: *discBudget, NoWayback: *noWayback, NoFollowPosts: *noFollow, Aggressive: *aggress, Browser: *useBrowser,
		SiteTier: parseTier(*siteTier), SitesFile: *sitesFile, Categories: splitCSV(*categories), Verify: *verify,
		DorkEngines: splitCSV(*dorkEngine), DorkDelay: *dorkDelay, MaxDorks: *maxDorks,
		Tools: splitCSV(*tools), ToolsFile: *toolsFile, ToolTimeout: *toolCap,
	}

	if *goalFlag != "" && len(opts.Modules) == 0 && *webAddr == "" {
		g := plan.GoalByID(*goalFlag)
		if g.ID != *goalFlag {
			ui.Error("unknown goal %q: use identify, verify, exposure, infrastructure or everything", *goalFlag)
			return 2
		}
		opts.Modules = g.Modules
	}

	opts.HistoryPath = history.DefaultPath() // earlier readings of public profiles, on this machine only (ARGUS_NO_HISTORY=1 turns it off)

	// A closed terminal sends SIGHUP: stop cleanly so what was found is kept. A program started with nohup ignores it on purpose.
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		sigs = append(sigs, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), sigs...)
	defer stop()

	opts.AllSites = *allSites
	if *brandHash {
		return runBrandHash(ctx, ui, flag.Args(), *timeout)
	}
	if *selfTest {
		return runSelfTest(ctx, ui, opts, *timeout)
	}
	if *webAddr != "" {
		return runWeb(ctx, ui, opts, *webAddr, *webToken, *webMax, *outDir)
	}

	if st, serr := settings.Open(settings.DefaultDir()); serr == nil {
		opts.Keys = st.Resolve // API keys saved in the web UI settings (or environment variables) for tools that need them
	}
	built, err := app.Build(opts)
	if err != nil {
		ui.Error("%v", err)
		return 2
	}
	eng := built.Engine
	if *goalFlag != "" && eng.Meta != nil {
		eng.Meta["goal"] = *goalFlag
	}

	if *listMods {
		for _, s := range eng.Scanners() {
			fmt.Printf("%-10s %s\n", s.Name(), s.Description())
		}
		return 0
	}

	target := models.Target{
		FullName: *fullName, Username: *username, Email: *email, Phone: *phone,
		Domain: *domain, IP: *ipAddr, Company: *company, Location: *location,
		Alias: *alias, ASN: *asnFlag, Wallet: *wallet, Notes: readNotes(*notesFile),
	}
	target.Coords, target.DateFrom, target.DateTo = *coordsFlag, *dateFrom, *dateTo
	for _, p := range fileArgs {
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			ui.Error("file %s: %v", p, rerr)
			return 2
		}
		a, aerr := files.Analyze(context.Background(), filepath.Base(p), data)
		if aerr != nil {
			ui.Error("file %s: %v", p, aerr)
			return 2
		}
		target.Files = append(target.Files, a.ID)
	}
	if target.IsEmpty() && isTerminal(os.Stdin) {
		target = promptTarget()
	}

	if *planOnly {
		if err := engine.Enrich(&target, false, 0); err != nil {
			ui.Error("%v", err)
			return 2
		}
		run, skipped, perr := eng.Plan(target)
		if perr != nil {
			ui.Error("%v", perr)
			return 2
		}
		doc := buildPlanDoc(target, run, skipped, plan.StageOptions{Pivot: !*noPivot, NoArchive: *noWayback, FollowPosts: !*noFollow})
		if *jsonOut {
			if err := printPlanJSON(os.Stdout, doc); err != nil {
				ui.Error("%v", err)
				return exitFailed
			}
			return 0
		}
		printPlanText(os.Stdout, doc)
		return 0
	}

	if !*quiet {
		ui.Banner(engine.Version)
	}
	for _, w := range plan.UsernameWarnings(target.Username, target.Alias) {
		fmt.Fprintln(os.Stderr, "Warning: "+w)
	}
	if !*quiet {
		eng.OnFinding = ui.Finding
		eng.OnProgress = ui.Progress
		eng.OnModule = func(l engine.ModuleLive) {
			took := time.Duration(0)
			if !l.Ended.IsZero() {
				took = l.Ended.Sub(l.Started)
			}
			ui.Module(l.Name, l.State, l.Found, l.Errors, l.Now, l.Error, took)
		}
		ui.Info("loaded %d social platforms, %d workers, %d proxies", built.SocialSites, *workers, len(proxyList))
	}
	rep, err := eng.Run(ctx, target)
	if err != nil {
		ui.Error("%v", err)
		return exitFailed
	}
	if !*quiet {
		ui.Summary(rep)
		if st := fetch.Stats(); fetch.DiskDir != "" {
			ui.Info("pages: %d from the cache, %d confirmed unchanged by the site, %d read in full", st.FromCache, st.Revalidated, st.Fetched)
		}
	}

	if *outDir != "" {
		base := "argus_" + rep.StartedAt.Format("20060102_150405")
		paths, err := output.Export(trustPrepare(rep), *outDir, base, splitCSV(*formats))
		for _, p := range paths {
			if *quiet {
				fmt.Println(p)
			} else {
				ui.Info("wrote %s", p)
			}
		}
		if err != nil {
			ui.Error("export: %v", err)
			return exitFailed
		}
	} else if *quiet {
		fmt.Println(quietSummary(rep))
	}
	return exitFor(rep, exitCodesOn(*exitCodes))
}

// runSelfTest probes each social site with a known account and a random one,
// prints a verdict summary, and stores the unreliable sites so later scans
// skip them (they would only add false results).
func runSelfTest(ctx context.Context, ui *output.Console, opts app.Options, timeout time.Duration) int {
	opts.AllSites = true
	hc, err := httpx.New(httpx.Options{Timeout: timeout, Retries: 1, Proxies: opts.Proxies})
	if err != nil {
		ui.Error("%v", err)
		return 2
	}
	sm, err := social.New(social.Config{SitesFile: app.ResolveSites(opts.SitesFile)})
	if err != nil {
		ui.Error("%v", err)
		return 2
	}
	sites := sm.Sites()
	ui.Info("self-testing %d sites (one known + one random account each)…", len(sites))
	res := social.SelfTest(ctx, hc, sites, 40, func(done, total int) { ui.Progress("selftest", done, total) })
	if ctx.Err() != nil {
		ui.Warn("interrupted; nothing saved")
		return 130
	}
	counts := map[string]int{}
	var disable []string
	for _, h := range res {
		counts[h.Status]++
		if h.Status == social.HealthBroken || h.Status == social.HealthNoisy {
			disable = append(disable, h.Site)
		}
	}
	ui.Info("ok=%d broken=%d noisy=%d blocked-from-here=%d untested=%d", counts[social.HealthOK], counts[social.HealthBroken],
		counts[social.HealthNoisy], counts[social.HealthBlocked], counts[social.HealthUntested])
	path := app.DisabledSitesPath()
	if path == "" {
		ui.Warn("no data directory; set ARGUS_DATA to save the result")
		return 1
	}
	if err := social.SaveDisabled(path, disable); err != nil {
		ui.Error("saving %s: %v", path, err)
		return 1
	}
	ui.Info("disabled %d unreliable sites -> %s (use -all-sites to ignore, delete the file to reset)", len(disable), path)
	return 0
}

// runWeb starts the browser UI and blocks until interrupted.
func runWeb(ctx context.Context, ui *output.Console, opts app.Options, addr, token string, maxScans int, reportDir string) int {
	// The token may come in the environment (argus-ui.sh and the automatic restart do that), where other accounts cannot read it
	// as they can read a command line. It is removed so that tools started later do not inherit it.
	if v := os.Getenv("ARGUS_WEB_TOKEN"); v != "" {
		if token == "" {
			token = v
		}
		os.Unsetenv("ARGUS_WEB_TOKEN")
	}
	srv, err := web.New(ctx, web.Config{Addr: addr, Token: token, Base: opts, MaxRunning: maxScans, ReportDir: reportDir, CaseDir: web.DefaultCaseDir()})
	if err != nil {
		ui.Error("web: %v", err)
		return 2
	}
	ui.Banner(engine.Version)
	if !srv.Loopback() {
		ui.Warn("listening on a non-loopback address: traffic is plain HTTP. Put it behind TLS (reverse proxy / SSH tunnel) and keep the token secret.")
	}
	err = srv.Run(ctx, func() {
		ui.Info("web UI ready — open this URL (contains your access token):")
		fmt.Println("\n    " + srv.URL() + "\n")
		ui.Info("press Ctrl-C to stop")
	})
	if err != nil {
		ui.Error("web: %v", err)
		return 1
	}
	return 0
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func readLines(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out, nil
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func promptTarget() models.Target {
	in := bufio.NewReader(os.Stdin)
	ask := func(label string) string {
		fmt.Fprintf(os.Stderr, "%s (Enter to skip): ", label)
		s, _ := in.ReadString('\n')
		return strings.TrimSpace(s)
	}
	return models.Target{
		FullName: ask("Full name"), Username: ask("Username"), Email: ask("Email"), Phone: ask("Phone"),
		Alias: ask("Nickname / alias"), Domain: ask("Domain / website / profile URL"), IP: ask("IP address"),
		ASN: ask("ASN"), Wallet: ask("Crypto wallet"), Company: ask("Company"), Location: ask("Location"),
	}
}

// readNotes loads the -notes-file text (silently empty when unset or unreadable).
func readNotes(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[!] notes-file:", err)
		return ""
	}
	return string(b)
}

// parseTier maps -site-tier (a level name or number) to the social module's strength level.
func parseTier(s string) int { return social.ParseLevel(s) }

// runDoctor reports the optional tools, the data the binary found and, with diagnosis checks, what is wrong with this machine.
func runDoctor(netCheck, asJSON bool, webAddr string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cache := fetch.DiskDir
	if cache == "" {
		cache = os.Getenv("ARGUS_CACHE_DIR")
	}
	env := doctor.RealEnv(engine.Version, engine.Commit, web.DefaultCaseDir(), settings.DefaultDir(), cache, webAddr)
	ds := doctor.RunLocal(ctx, env)
	if netCheck {
		ds = append(ds, doctor.RunNet(ctx, env)...)
	}
	tools := doctor.Check(doctor.LookPath)
	if asJSON {
		out := struct {
			Version string             `json:"version"`
			Commit  string             `json:"commit,omitempty"`
			Checks  []doctor.Diagnosis `json:"checks"`
			Tools   []doctor.ToolState `json:"tools"`
		}{engine.Version, engine.Commit, ds, doctor.States(tools)}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else {
		fmt.Printf("SUDOSOC ARGUS %s", engine.Version)
		if engine.Commit != "" {
			fmt.Printf(" (%s)", engine.Commit)
		}
		fmt.Println()
		if sm, err := social.New(social.Config{SitesFile: app.ResolveSites("")}); err == nil {
			fmt.Printf("username sites loaded: %d (extended depth; -site-tier all adds the template forums)\n", sm.SiteCount())
		}
		if src, err := doctor.FindSource(); err == nil {
			fmt.Println("installed from:       ", src)
		}
		fmt.Println()
		doctor.PrintDiagnoses(os.Stdout, ds)
		if !netCheck {
			fmt.Println("[i] network checks were not run: add -net to check DNS, HTTPS through your proxy and the clock (two lookups and one HEAD request to api.github.com)")
		}
		fmt.Println()
		doctor.Print(os.Stdout, tools)
	}
	if doctor.Worst(ds) == doctor.StatusFail {
		return exitFailed
	}
	return 0
}

// quietSummary is the one line -quiet prints when nothing is exported.
func quietSummary(rep *models.Report) string {
	found := 0
	for _, f := range rep.Findings {
		if f.Status == models.StatusFound {
			found++
		}
	}
	line := fmt.Sprintf("%d findings, %d people, %d accounts", found, len(rep.Identities), len(rep.Accounts))
	if rep.Coverage != nil && rep.Coverage.Real > 0 {
		line += fmt.Sprintf(", %d checks failed for real reasons", rep.Coverage.Real)
	}
	if rep.Ambiguity != "" {
		line += ", several people match"
	}
	if rep.Interrupted {
		line += ", interrupted (partial)"
	}
	return line
}

// runUpdate hands over to update.sh in the source checkout recorded at install time.
func runUpdate(args []string) int {
	src, err := doctor.FindSource()
	if err != nil {
		fmt.Fprintln(os.Stderr, "argus:", err)
		return 1
	}
	cmd := exec.Command("bash", append([]string{filepath.Join(src, "update.sh")}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "argus:", err)
		return 1
	}
	return 0
}

// multiFlag collects a repeatable string flag.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// runBrandHash prints "hash  source" for every picture given, so the hashes of default or brand pictures can be listed in
// ARGUS_BRAND_HASHES. Addresses are fetched through the same guarded client as every picture; files are read locally.
func runBrandHash(ctx context.Context, ui *output.Console, args []string, timeout time.Duration) int {
	if len(args) == 0 {
		ui.Error("give one or more picture addresses or files after -brand-hash")
		return 2
	}
	hc, err := httpx.New(httpx.Options{Timeout: timeout, Retries: 1})
	if err != nil {
		ui.Error("%v", err)
		return 2
	}
	code := 0
	for _, a := range args {
		var img *media.Image
		if strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://") {
			img, err = media.Fetch(ctx, hc, a)
		} else {
			var data []byte
			if data, err = os.ReadFile(a); err == nil {
				img, err = media.AnalyseBytes(ctx, a, data, 20<<20)
			}
		}
		if err != nil || img == nil {
			ui.Error("%s: %v", a, err)
			code = 1
			continue
		}
		fmt.Printf("%s  %dx%d  %s\n", img.DHashHex(), img.Width, img.Height, a)
	}
	return code
}
