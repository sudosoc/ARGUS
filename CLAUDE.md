# CLAUDE.md — everything to know about SUDOSOC ARGUS

This file is the working memory for whoever (Claude) continues this project. Read it first. **Keep it current**: when something is added, removed or
changed, update the matching section in the same change. It contains no secrets (no passwords, no private plans).

---

## 1. What this is

**SUDOSOC ARGUS** — an API-less OSINT tool in Go with a command line and an embedded web UI. It collects only **public** information from public sources
(no API keys required, **no sign-in, no cookies, no CAPTCHA/limit evasion**), resolves it into people and accounts, scores how well it matches what the
operator typed, and explains every conclusion. Version string in `internal/engine/engine.go` (`Version`).

- Repo: `github.com/sudosoc/ARGUS` (module path `github.com/sudosoc/argus`). Owner: Seif (GitHub `sudosoc`). Licence **AGPL-3.0-only**; header
  `// Copyright (C) 2026 Seif, SUDOSOC` + `// SPDX-License-Identifier: AGPL-3.0-only` on every source file. Name, logos and artwork are reserved (not licensed).
  No code contributions are accepted (see CONTRIBUTING.md).
- Go 1.26, only a few dependencies (`filippo.io/age`, `fatih/color`, `ledongthuc/pdf`, `nyaruka/phonenumbers`, `rwcarlsen/goexif`, `x/image`, `x/text`). The front end is plain
  JavaScript, no framework, no build step, embedded with `go:embed`; static files are baked into the binary, so **rebuild and restart to see UI changes**.
- Ethics (non-negotiable, also in ACCEPTABLE-USE.md): public data only; opt-in for anything that copies content; the operator sees what will be collected
  before it runs; never analyse religion/belief, health, sexual orientation/gender identity or political/trade-union affiliation (`internal/sensitive`);
  similarity is never proof of identity.

## 2. How to work with the user (Seif)

- He writes **Egyptian Arabic**; answer in Egyptian Arabic (code, commits, docs, PRs stay in English). Be concrete, structured, short sentences, and **honest about
  what was and was not tested**. Never claim a live site was read unless it was. State caveats plainly.
- He often says "نفذ" / "ضيفها لـ …" / "خطة 333". **Plan 333** is a private development plan kept as an **age-encrypted file on the `private-notes` branch**
  (`notes.age`, one commit chain, no project files). The password is known to him; he gives it when needed; **never write it anywhere** (not in files, commits,
  branch names). Rule: things he says "add to 333" are added there (decrypt → edit → re-encrypt → push as a normal commit on `private-notes`); nothing in 333
  is executed until he says **"نفذ خطة 333"**. In a new session he says "خطة 333" and sends the password. Decrypt with `age -d` (needs a TTY: use a small
  python `pty` driver, as done before). Do not paste the plan into the repo.
- Standing preferences: commits authored `sudosoc <222065531+sudosoc@users.noreply.github.com>` with **no Claude/Co-Authored-By/Claude-Session trailers** (set
  with `git -c user.name=sudosoc -c user.email=…`); do not commit `_tmp/` (excluded in `.git/info/exclude`); don't invent CLI flags of external tools
  (generic wrappers + `ARGUS_TOOL_<NAME>_BIN/_ARGS`); don't install unknown packages from unverified GitHub repos; declined and **not to be built**: face recognition /
  face search (PimEyes, FaceCheck…), tools that need sign-in or cookies, continuous monitoring of a person, active vulnerability scanners, paid tools.
  He asked to be shown tool research without being refused — list everything found and state my own view; decisions are his.
- He wants the tool strong *and* tidy. He has said the UI is getting crowded; keep sections coherent, avoid duplicate views, hide advanced things.
- Auto mode: act, don't ask unless a decision is genuinely his. After every feature: tests + docs + Arabic strings + screenshots + PR + merge + a report with caveats.

## 3. Environment and git workflow (this matters)

- Sessions run in a cloud container. **Network is limited**: GitHub API and PyPI work; Instagram, Facebook, TikTok, Telegram, Steam, YouTube etc. are **blocked**
  (HTTP 000), DNS often fails. So live readers cannot be tested there; they are tested on saved/mock pages. `scripts/live-check.sh` is for the user to run on a real
  machine (WSL on his Windows PC via MobaXterm) and paste the report back. **Claude cannot reach his computer** unless a Remote Control folder is shared
  (`list_computer_folders` is empty by default).
- GitHub MCP tools are retired: use `gh api` (REST only; GraphQL/`gh pr` porcelain fail). Create a PR with `gh api -X POST repos/sudosoc/ARGUS/pulls -f title=… -f head=… -f base=main -f body=…`
  and merge with `gh api -X PUT repos/sudosoc/ARGUS/pulls/N/merge -f merge_method=squash`. **Deleting branches and force-pushing are denied** (proxy/classifier);
  don't try to work around it.
- Development branch: `claude/wonderful-hawking-hexscu`. PRs are **squash-merged**, so after each merge the local branch is reset to `origin/main`; the remote dev branch still holds
  the pre-squash history, so a push is rejected until you `git fetch origin claude/wonderful-hawking-hexscu && git merge --no-edit origin/claude/wonderful-hawking-hexscu`, resolve any
  conflicts with `git checkout --ours -- <file>` (my side is always the superset), commit, then push. Always `git fetch origin main && git checkout -B claude/wonderful-hawking-hexscu origin/main`
  before starting new work (a stale `origin/main` ref silently drops merged code).
- Local test servers used for UI checks live in `/tmp/claude-0` (not part of the repo): `restart.sh` rebuilds and serves on 18080; Playwright scripts there drive the UI.

## 4. Commands

```bash
go build ./... && go vet ./... && gofmt -l .          # must print nothing for gofmt
go test -race ./...                                    # everything (about 2 minutes: the web tests are slow)
ARGUS_LIVE=1 go test ./internal/app -run Live          # live tests against real services (needs a real network)
for f in internal/web/static/js/*.js; do node --check $f; done
go test -bench=. -benchmem -run=xxx ./internal/correlate ./internal/account
scripts/live-check.sh [--quick]                        # reachability table + per-reader report on a real machine
argus -plan -u NAME -goal identify                     # what would be collected, sends nothing
argus -doctor                                          # optional tools present/missing
argus -web 127.0.0.1:8080 -web-token <16+ chars>       # web UI (scripts/argus-ui.sh picks a port + token and opens the browser)
./install.sh  ./update.sh  ./uninstall.sh              # Linux/WSL installer (venvs under a tools dir for python tools)
```

CLI flags worth knowing: `-u -n -e -p -d -ip -c -l -a -asn -w -coords -date-from -date-to -file -notes-file`, `-modules`, `-goal`, `-plan`, `-no-pivot`, `-pivot-depth`,
`-max-pivots`, `-cache-dir`, `-demo`, `-snapshot`, `-bundle-seal/-open`, `-aggressive`, `-verify`, `-derive`, `-site-tier`, `-o dir -formats json,csv,…`, `-proxy`, `-web`, `-doctor`, `-list-modules`, `-selftest-sites`, `-update`.

Environment variables: `ARGUS_CASES` (case dir), `ARGUS_SETTINGS_DIR/KEY`, `ARGUS_NO_HISTORY=1`, `ARGUS_HISTORY=path`, `ARGUS_CACHE_TTL` (s, 0 = off), `ARGUS_HOST_INTERVAL_MS`,
`ARGUS_INSTAGRAM_POSTS` (≤200), `ARGUS_TOOL_<NAME>_BIN/_ARGS`, `ARGUS_TOOL_INSTALOADER_BIN`, `ARGUS_OCR_LANGS`, `ARGUS_DATA`, `ARGUS_BROWSER`, `ARGUS_CONTACT`, `ARGUS_LIVE*`.

## 5. Architecture (Go)

`cmd/argus` (CLI; `-web` starts the server) → `internal/app.Build(Options)` wires every module into `internal/engine.Engine`. Docs: `docs/ARCHITECTURE.md`, `docs/WRITING-A-MODULE.md`.

**Engine pipeline** (`internal/engine/engine.go`, `Run`): `Enrich(target)` → plan (which modules can run; **opt-in modules run only when named**; `-goal`/web goals pick sets) → run all
modules **in parallel** over one shared worker pool (`runTarget`; each emits findings; panics are recovered; per-module live state via `OnModule`) → **pivot rounds** (strong
discovered entities are followed by a narrow module set: email→footprint, domain→domain, ip→ip, username→social+profiles; limited to the modules the operator chose) →
`enrichStage` (post-pass enrichers: profilecard reads every account the username scan found) → `collectEntities` → `collectPosts` (moves `Finding.Posts` into `Report.Posts`) →
`evidenceStage` (ids e1…; findings keep only `EvidenceIDs`; evidence of unkept findings is retained) → `photoStage` (download, dhash, EXIF, OCR) → `identityStage` (resolve records
into people, `Link` marks "may be the same person") → `locationStage` → `archiveStage` → `cloneStage` → `timelineStage` → `accountStage` (accounts + history + timeline events) →
`correlateStage` (correlations, relations, findings with account entities) → `collectEntities` again → `insights.Build` → leads, settings, sort, integrity digest.

**Packages**
- `models`: Target, Finding(+Record, Posts, PostSource, Evidence/EvidenceIDs), Entity, Report, Identity/Fact/Related/Comparison/Signal, Post/PostSource, Account/Link/Claimed/Change/Activity/
  Correlation/CorrSignal/Relation/Evidence, Insights (+Content, Engagement, Persona, Authenticity…), Photo, TimelineEvent, GeoSummary.
- `httpx` (HTTP client: UA rotation, retries, proxies), `pool` (bounded workers), `scanner` (module interface: `Name/Description/CanRun/Scan`), `util` (GetJSON…).
- `fetch` — **the one way to read a public page**: `fetch.For(client).Get(ctx, url, Options)`; public hosts only (`media.CheckURL`, redirects by hand, each re-checked), per-host
  rate limit (`HostInterval` 600 ms, 2 at once), bounded cache (256 pages / 48 MB / 10 min), outcome names (`ok, not_found, sign_in, challenge, rate_limited, blocked, timeout, network,
  unsafe, error`), and `Evidence` (url, time, status, access, SHA-256). `fetch.Rewrite` is a test hook; tests set `fetch.CacheTTL=0`, `HostInterval=0`, `media.AllowPrivateHostsForTests(true)`.
- `account` (one record per public account: merges findings with a Record or PostSource, classifies links, claimed accounts from bio text/links/verified sites, activity, history),
  `history` (local JSON of earlier readings, ≥5 min apart, 30 per account, 0600), `correlate` (pair signals with weight/source/reason, stylometry, relations), `identity`
  (resolver: strong keys, same photo, same name + supporting facts; **never merges two accounts on one platform**; `Compare`, `CompareWithAccounts`, `Link`).
- `insights` (rule-based, no model: brief, actions, persona, authenticity, associates, hidden links, life timeline, movement, content, explanations), `sensitive` (word list +
  `Scrub` backstop), `plan` (goals, per-module "reads / sends to / weight", opt-in flag), `output` (console, JSON/CSV/TXT/HTML/PDF/GraphML/STIX/MISP/SpiderFoot/Maltego/MD/SQL/**evidence**/**accounts**/**timeline** (Timesketch CSV)/**brief** (one-page PDF)),
  `web` (server, cases, scans/SSE, plan/compare endpoints, image + tile proxies, settings), `settings` (AES-256-GCM key store), `doctor`, `health` (Source status probes),
  `media` (image fetch/hash/EXIF/OCR, **SSRF guard `CheckURL`**), `files/doc/cvparse/extract/jsonld/geo/intel/leads/openpgp/rdap/probe/browser/sitesync`.

**Modules** (`internal/modules/*`, registered in `app.Build`): social (10k+ username sites), profiles, **profilecard**, people, images, activity, devtrace, keys, bskygraph, footprint, phone,
breach, codesearch, mentions, records, sanctions, bizreg, company, domain, ip, asn, sitefiles, docmeta, lookalike, webhistory, dorks, syswrap (external CLIs: whois, dig, theHarvester, subfinder,
whatweb, maigret, holehe, phoneinfoga, sherlock, spiderfoot, h8mail, facebook-scraper and a few social tools whose default commands are guesses to override), crypto, iddecode, uploads, contextual.
**Opt-in (copy content; never in any goal; run only when ticked/named):** `postsmastodon, postsbluesky, postsgithub, postsreddit, postsinstagram (Instaloader), poststelegram`, plus (wave 2, `posts/places.go` + `posts/feeds.go`, mock-tested only) `postshackernews, poststackoverflow` (numeric id), `postslemmy` (name@server), `postswikipedia, postsyoutube` (UC… id), `postsmedium, postssubstack, postswordpress, poststumblr, postsdevto` (`plan.IsOptional` is prefix-based on `posts`; `collector.atHost` allows name@server), and `secretscan` (clones public repos of the typed GitHub user), `syswrapopt` (socialscan, yt-dlp metadata, gallery-dl metadata, linkook = related addresses/e-mails as low-confidence leads, xtf = X profile card via the FxTwitter mirror (x-tweet-fetcher pinned at reviewed commit e1a668d, `--user-info` only; the typed name goes to a third party; error output becomes a gap), found-results format only seen from its `--help`/docs; a second `syswrap` instance with `Config.Optional`; `syswrap.Split` sorts `-tools` names between the two).
**Plan 333 progress** (the plan itself is private): wave 2 items 2 (posts sources), 7 (timeline CSV, one-page brief) and 4 (evidence: `-snapshot` WARC+screenshot in `internal/snapshot`+`internal/warc`, `-bundle-seal/-bundle-open` age passphrase bundles in `internal/bundle`; docs/EVIDENCE-KEEPING.md; new dependency `filippo.io/age`) done, opt-in `-timestamp` (OpenTimestamps, hash only) and `-archive-save` (Archive.org) in `snapshot/third.go`, mock-tested only; wave 2 item 8 partly: `Dockerfile`, `.github/workflows/release.yml` (checksums + CycloneDX SBOM; not yet run), CI docker job, `argus -demo` (`internal/demo`); docs/DISTRIBUTION.md; cross-case local search (`web/casesearch.go`, cases drawer); amass passive in `syswrap/discovery.go` (flags from `--help`, run offline only up to the resolver step), EU + UK sanctions lists (`sanctions/lists2.go`, parsers written from the published schemas, mock-tested only; header-based UK CSV) and GLEIF parent/children relations (`company/gleif.go`); hypothesis board (`models.Hypothesis`, `web/hypotheses.go`, `sec-hypotheses.js` under Insights, Markdown export; analyst-only, nothing computed); wave 1 done = dnsx, httpx, katana (robots.txt guard) in `syswrap/discovery.go`; socialscan, yt-dlp, gallery-dl in `syswrap/optional.go`. Their flags were read from each tool's `--help`; socialscan's and gallery-dl's output shapes were seen in real runs (offline), the others only from documentation. opt-in disk cache `fetch/disk.go` (`-cache-dir`), e-mail pattern inference (`internal/emailpattern`, `engine/emailpattern.go`). opt-in `secretscan` (`internal/modules/secretscan`: shallow clone of ≤5 own public repos + `gitleaks --redact`; tested with the real gitleaks on a local repo), gallery-dl pictures become image entities (≤12, fingerprinted by the normal photo stage). Not yet: checkpoint/resume (needs engine redesign). SingleFile deferred by the user until Node version compatibility is checked (needs a newer Node than 22: `CloseEvent is not defined`). Wave 3 reviewed and NOT built (code read at these commits): gosearch f512612 (always queries ProxyNova leaked passwords, weakpass hash cracking, Hudson Rock; no switch; duplicates our social module), ExifLooter b8cc568 (thin wrapper over `exiftool`, writes `images/`, duplicates photoStage EXIF), Refloow-Geo-Forensics (Electron GUI, no CLI), MailAccess d5fef81 (Docker/Postgres backend, `login` for a key, sign-up probing and credential-risk scores); `uncover` needs API keys. The user declined `uncover`.

**profilecard**: ~40 sites read as a visitor sees them (og tags, JSON-LD, TikTok/Telegram/Steam/Linktree/YouTube specifics, `rel=me`), follows up to two bio sites (verified only if the site links
back; then its domain and account handles become strong leads), expands shorteners, reads dates (TikTok, Steam, YouTube), and the **enricher** reads up to 60 accounts the username scan found
(drops sign-in/challenge/soft-404 pages). Only the username/alias the operator typed is used, never derived ones.
**posts**: Mastodon (skips `noindex`), Bluesky (skips `!no-unauthenticated`), GitHub, Reddit (skips adult-marked), Telegram public channel preview (`t.me/s/name`, channel card + forwards),
Instagram via `instagram.py` run with the Instaloader venv's python in a **clean environment, never logged in**. Caps: ~150 items, 1 request/second, stop at the first refusal.

## 6. Web UI (plain JS, global `UI`)

- Files in `internal/web/static/js`: `core.js` (helpers, `UI.api`, hints, TYPES, MODULE_NEEDS/ORDER), `state.js` (scan lifecycle, SSE events: finding/progress/modules/identities/done, live collector panel,
  image queue `UI.queueImg` — **pictures load two at a time** because browsers allow six connections and slow image hosts once starved Stop/open-case), `model.js` (derived model `UI.M()`), `nav.js` (three levels: **6 groups** in the top bar (`UI.GROUPS`: Overview, Subject, Digital presence, Media & place, Analysis, Case file; keys 1-6) → the group's **pages** in a row under it (the old main views, `UI.defineTab`; `UI.go(tab, sec)` and `ALIAS` still work) → each page's **sections** in the left rail; `UI.copyAlert` shows the 'possible copied profile' panel; `UI.extendTab(page, sections)` lets a file add sections to a page defined earlier: the social-profile sections (Profile analysis, Declared links, Activity events, Social circle, Cross-platform matching) are written in `sec-footprint.js` but live on the Accounts page), `kit.js` (`UI.kit`: panel, stats, table, bars, kv, chips, hint, empty…), `drawer.js` (details drawer, entity/finding/photo), `form.js` + `plan.js` (question + "what will be collected"
  step), `cases.js` (saved cases, compare drawer), `sec-*.js` (tabs: overview, insights, identity, footprint, infrastructure, media, **posts**, **accounts**, graph, location, timeline, exposure, findings, evidence,
  reports), `v-*.js` (views: identity dossier, graph canvas, photos, location…), `settings.js`, `shell.js`, `i18n.js` + `i18n-ar.js`.
- **CSP is strict**: no inline script/style, never `innerHTML` with data (use `textContent`/`el()`), links via `UI.safeHref`. Auth: random token → HttpOnly cookie; CSRF header `X-Requested-With`; foreign Host/Origin rejected.
- **Arabic**: `UI.AR` maps exact English strings (with `{}` placeholders) to Arabic; `i18n.js` translates text nodes and attributes live; `internal/web/i18n_test.go` checks the dictionary. Every new visible string needs an entry.
  Go-generated sentences (insights text, signal details) stay English by design (known gap).
- API: `GET /api/info, /api/scans, /api/scans/{id}, /events (SSE), /export?format=, /compare?a=&b=, /api/health, /api/cases, /api/img, /api/tile/…`; `POST /api/scans, /api/plan, /scans/{id}/cancel, /notes, /api/uploads,
  /api/cases/{id}/open`; settings under `/api/settings`. The image proxy bounds concurrency (6), times out at 12 s and remembers failures for 3 minutes.

## 7. Feature map (what each piece answers)

- **Question + plan step**: the form asks what to find out (identify / verify / exposure / infrastructure / everything); `POST /api/plan` returns the smallest collector set, what each reads, where it sends, rough request count;
  the operator ticks before anything runs. Pivots stay inside the chosen collectors. `-goal`, `-plan` on the CLI.
- **Insights** (`docs/INSIGHTS.md`): brief, next actions, persona, authenticity, associates, hidden links, life timeline, movement, content, explanations; all rule-based and reproducible; protected topics withheld.
- **Compare people**: pictures side by side, weighted signals for and against, account-level correlations, advice; the resolver keeps same-platform accounts apart so "may be the same person" is shown, not merged.
- **Accounts / correlations / history / evidence** (`docs/ACCOUNTS.md`): see section 5; weights: cross-reference both ways 0.95 (one way 0.55, confirmed 0.8), identifiers 0.85–0.9, shared personal site 0.5
  (link page 0.6, shop 0.2), same picture 0.5 / near 0.3 (default avatars ignored), handle 0.15–0.4 by length, name 0.3/0.15, against 0.2, writing ≤ 0.25; score cap 0.99; without an owner statement or shared
  identifier/site a pair is never "likely/same"; writing alone never lists a pair;
  a same-username pair with no cross-reference, identifier, picture or link is **not listed** (`correlate.handleOnly`), whatever the handle length or names.
- **Posts** tab: feed (search), sources (why partial), activity (months/hours/weekdays/engagement), topics & people; protected topics excluded from analysis (raw posts shown as evidence).
- **Exports**: `evidence` (JSON package, schema `argus.evidence/1`) and `accounts` (CSV) in addition to the usual formats.
- **Insights and exports never include what `sensitive` withholds.**

## 8. Testing approach

- Unit tests next to code; fakes for scanners (`fake` in `internal/engine/engine_test.go`); mock public pages with `httptest` + `fetch.Rewrite` (host's first label → path prefix);
  end-to-end `internal/app/integration_test.go` (real profilecard + poststelegram on mock pages; `ARGUS_TEST_DUMP=path` writes the report JSON for UI checks); `internal/web` tests start the real server.
- Performance/memory: `correlate` 300 accounts/12k posts ≈ 245 ms, 92 MB allocated; `account.Build` ≈ 14 ms, 16 MB; fetch cache bounded; tests assert bounds.
- UI is checked by Playwright against a server on a test cases dir (en and ar, desktop and 390 px), scanning for page errors, `[object|undefined|NaN`, and horizontal overflow.
- **Not tested live**: Instagram, Facebook, TikTok, Telegram, Steam, YouTube, Threads, Linktree readers and Instaloader against the real sites (network blocked in the sandbox). Always say so.

## 9. Known gaps and ideas not yet done

- Go-generated insight text is English in the Arabic UI. A translation-by-key scheme would fix it.
- Mastodon/Bluesky/GitHub/Reddit API reads have no `Evidence` records (they use `util.GetJSON`, not `fetch`).
- X/Twitter is not read (needs JavaScript/sign-in). Facebook/Instagram mostly show sign-in walls to visitors.
- `profilecard` produces many "coverage gap" entries when a site walls it (up to ~40 per username); consider grouping them in the UI.
- The UI has many tabs; consolidation is wanted (see the user's note about crowding).
- `live-check.sh` also looks for Go in `~/.local/go` and `/usr/local/go`, and prints the last console lines of a failed run (without this it
  silently fell back to an old installed binary on the user's machine and every run failed with no reason).
- Live check (2026-12-02, user's WSL) showed: readers for Telegram (channel 9M followers, 80 posts), Instagram (Instaloader, 24 posts) and Threads work; a bare username
  (e.g. `telegram`) matches *different people* on ~20 sites, so correlations between them are noise (130-230 pairs "possible 49%"). Fixed: names that only contain the handle
  no longer count as a name signal; "User not found" titles served with HTTP 200 are now not_found. Handle-only pairs are now dropped (done). Coverage gaps are grouped in the Coverage view: one line per search (main or followed
  lead), inside it one row per site and kind (blocked / sign-in wall / rate limited / unreachable), pages on demand (done). A short (≤4) or common typed username/alias is warned about before the run (`plan.UsernameWarnings`:
  plan drawer, `-plan`, CLI run) (done). Was to do: group the per-site "coverage gap" rows; show Reddit 403 / Facebook 400 as "blocked" once, not per page.
- Live check: Bluesky posts (198) + relations work live; Mastodon `gargron@mastodon.social` returned 0 because the account is `noindex` (correct, honoured). Zero-item posts results with a reason are now shown as a gap (StatusError + `error`), not a silent 0.
- Live check (2026-12-04, user's WSL, `-d example.org`): dnsx, httpx, katana, subfinder (564 names, many junk/unverified), amass passive, theHarvester all ran live. Found and fixed: a Cloudflare anycast IP produced a 30% "most likely location San Francisco" and a "Fix: Open ports" action; CDN edge addresses (`ip.cdnProvider`) are now flagged, skipped by `locationStage`, and a CDN-tagged Shodan result is category `network`, not `exposure`. Not yet checked: which 2 syswrap errors/1 domain error occurred (asked the user for the JSON).
- Live check (2026-12-04, user ran `-u USERNAME`, a literal placeholder, so results were noise) exposed and fixed: profilecard treated the platform's own links (home page, footer socials such as instagram.com/deviantart) as the person's bio site, claims and strong pivot leads (`ownLinks`); the same-picture group scored 85% for 22 unrelated sources (now >6 sources = 0.4 with a caveat, plus `letter_avatar`/`share.png`/`/og/` are not portraits); social treats bot-check/login/suspension titles as walls (`isWall`, title only); `fetch` converts non-UTF-8 pages to UTF-8 (`charset.go`, evidence hash stays on the served bytes); Go http2 "unhandled response frame" log noise is dropped in `cmd/argus`; generic words (username, name, example…) join the common-username warning. Tested on mock data only.
- Live check (2026-12-04, `-u Seif`, a common name) exposed and fixed: bot-check titles arrive entity-encoded (`you&#39;re`) and may sit in `og:title` (`social.isWall` now unescapes and checks both); 200 pages titled "User not found"/"não existe" are absent for sites with no marker (`isMissingTitle`); social now decodes non-UTF-8 bodies (`fetch.ToUTF8`; the first fix only covered `fetch`); maigret ran with its default recursion and attributed other people's accounts found on pages (`--no-recursion`, flag verified in `maigret --help`); a short/common username as the *only* input no longer pivots (`engine.weakSeed`, noted in `Report.Skipped`); unavatar.io proxy copies no longer count as an independent site for same-picture groups, plus `noimage|avatar-other|identicon` placeholders; extra words after the options (e.g. `-u Seif Alsayed`) are warned about. Mock-tested only.
- Strength levels (2026-12-04): `-site-tier` / the form now has five nested levels `quick, core, extended (default), wide, all` (`social.LevelNames`, `ParseLevel`, `Site.inLevel`); a result whose URL is a search endpoint (`/search`, `?q=`…) is capped at 0.45 confidence (`social.isSearchURL`). UI audit (report fields vs visible text): everything is shown in tables/drawers/raw JSON; the only gap found was map coordinates, now columns in Location > Geographic correlation. Mock-tested only.
- Hardening round (2026-12-04, after a real run on v0.3.0; all fixture/mock tested, none live): **P1** `internal/pagecheck` rejects sign-up/log-in/landing/parked/"no such account" pages and brand images as accounts, names or pictures (used by social, profiles, profilecard, enrich). **P2** social: status-only signatures are always canary-checked (`Details["verification"]`, `["unverified"]`), one hit per site family (`familyKey`), unverified hits hidden in the UI behind "Show unverified hits" (`UI.unverified`). **P3** identity: merges only on identifier/link/same site/same picture (≤4 records)/name + two facts; a shared handle never merges or counts as support; `Identity.Merges` lists the evidence, `POST /api/scans/{id}/identities/split` undoes one (`Report.Splits`, `identity.Options{Never}`). **P4** engine: a domain named after the typed handle is a pivot lead (`handleDomain`); other leads are held back and offered while candidates are ambiguous; e-mail domains of other candidates do not leak through `pivotFilter`. **P5** `geo.Sample` gates: a time zone needs 80 events / 10 days / 21 days span, weekday claims 100 events / 28 days; `GeoSummary.TZNote`, local-weekday counting in `insights/persona.go`. **P6** `models.CauseOf/Transient` name the cause of every `Failure` (`Failure.Cause`); httpx obeys `Retry-After` (≤6 s), caps 6 simultaneous requests per host, `Request.NoRetry`; social retries transient failures (connection, 429, 5xx) in a second pass after `retryPause`, never bot checks/sign-in walls/403; `social.Config.OnlySites` + `ScanRequest.RetrySites` back the Coverage "Retry failed checks only" button (a new case). **P7** collectors with a `ModuleRun` count as finished in saved/stopped cases; `GET /api/health?stream=1` streams NDJSON, one attempt and 8 s per service (`health.Stream`); the gap badge opens Evidence > Collection coverage. **P8** `models.Record.AltNames` + `identity.setNames`: commit author name lists keep every spelling (fullest name leads, handles/bots/e-mails dropped, deterministic order).
- Second hardening round (2026-12-05, after a real run `-u sudosoc`, tier all; fixture/mock tested, none live): **dedupe** `internal/siteid` (`Family`) + `engine.dedupeSiteFamilies` collapse one account on one site (Peoople ×4) before every view/count; **names** `pagecheck.NameFor` is the one gate for page titles as names (strips "X on Site", "X at Site", "X's profile", "X - Site"; rejects "About - …", truncated titles, handles, marketing; used by profilecard, profiles, identity backstop, account); **offers** `Report.Offers` (`models.Offer`): a lead whose collector was not chosen (domain under goal identify; the web UI always sends an explicit module list) is recorded with its reason and `UI.offersPanel` gives a one-click "Check this …" that shows the plan first; **identity** compare verdicts `same/likely` need a strong signal (`isStrongSignal`), same handle weighs 0.25, `Comparison.Missing`/`Related.Missing` list absent evidence, a handle shown as a name is no contradiction (`handleLike`); **time zone** `geo.InferRange`/`TZEstimate.Lo/Hi/Range/QuietUTC/Fit` (sleep centre 02:00–08:00 local, confidence ≤ 0.5), `Schedule.QuietDays/ZoneRange` (days off read from the data, no Sat/Sun assumption); **coverage** `Report.Coverage` (`models.CoverageOf`: by_design = bot check/sign-in/403, dead, real), `Failure.Detail` (`TLSDetail`), dead DNS definitions confirmed twice + a control lookup and disabled after two runs ≥1 h apart (`social/dead.go`, `dead-sites.json`), certificate verification is never relaxed; **fetch** a status outside 100–599 (Last.fm answers 600) is `Blocked` with the page's own words in the evidence note; **images** unavatar 429 stops further resolver calls, falls back to `github/gitlab .png` and the og:image of public profile pages (`ownAvatar`), and reports "photos unavailable" (rate_limited gap, callout in the Photos view).
- Third round (2026-12-07; all fixture/mock tested, none live). **UI**: five pages (`pg-summary, pg-people, pg-infra, pg-media, pg-evidence`, built in `nav.js` `pages()` from the registered views; section ids `<oldTab>.<sec>`; `UI.go` still accepts old names), `sec-summary.js` first screen, empty sections folded under "Not collected (N)", form with presets + Advanced fold + preview, `capabilities.js` drawer from `GET /api/capabilities` (`internal/web/capabilities.go`, `plan.CatalogOf` in `plan/catalog.go`: group, label, tools, key; **every new collector needs a `meta` entry in `plan.go`, a catalog entry, `MODULE_NEEDS/ORDER` in `core.js` and an AR string**). Audit and before/after shots: `docs/UI-AUDIT.md`, `docs/ui-audit/`. **Correctness**: `Finding.Attribution` (`engine/attribution.go`: existence vs belonging), `pagecheck.StructuredName` (lenient, for API names) vs `NameFor` (strict, page titles), `pagecheck/brandimage.go` + `Photo.Brand` (brand/default pictures are never compared; `ARGUS_BRAND_HASHES`), `internal/tlsdiag` + `engine/tlsstage.go` (`Report.TLSHosts`, diagnosis only, verification never relaxed), signature-less username hits checked against a random name (`social.sameShape`), commit UTC offsets as time-zone evidence (`devtrace/offsets.go`, `GeoSummary.CommitTZ`), JSON-LD Person location in profilecard. **Sources**: `idproofs` (WebFinger + Nostr NIP-05 on the address's own domain), domain `mailpolicy.go` (BIMI, MTA-STS, TLS-RPT, SRV, CAA through `dns.google` DoH), `profiles/registries.go` (NuGet owner, Packagist vendor, Bitbucket workspace; existence only). Sources listing with cost: docs/COVERAGE.md "Sources added in this round". "Coverage by source" already exists as Evidence > Source coverage (do not add a second one).
- Fourth round (2026-12-07; fixture/mock tested, **nothing recorded or run live**). **Part 1**: `profiles/githubname.go` (name fallbacks: profile page, README, commit author names; `Details["name source"]`), brand pictures hidden by default (`pagecheck.BrandImage`, `brandhashes.txt` shipped EMPTY, `argus -brand-hash URL|file` prints a hash to add; the UI bug was `photoList` dropping `brand`), `identity.pairWhy` for same-platform duplicates, commit-offset reason (`Details["why not"]` keeps a not_found finding; fallback to `/repos/<r>/commits?author=` is a guess about GitHub removing commits from PushEvent), `Failure.URL` for TLS host naming, self-test (`internal/selftest`, `POST /api/selftest`, button in Source status). **Part 2**: `docs/SOURCE-GAPS.md` (audit), `scripts/record-fixture.sh` + `sanitize-fixture.py`, `profiles/registries2.go` (PyPI, Roblox, Sourcehut, GitLab projects, Fediverse name@server), stack network, `people/research.go` (DBLP, Semantic Scholar, Zenodo), `webhistory/changes.go` (removed pages, Common Crawl), `asn/peeringdb.go`, `domain/favicon.go`, Libravatar in idproofs, `keyed` module (Shodan, Censys, GreyNoise, VirusTotal, SecurityTrails, Hunter, HIBP, Companies House, OpenCorporates; off until key saved AND switched on; `web/capabilities.go keyStates`), `syswrap/usernametools.go` (Blackbird, social-analyzer, shapes unverified), typed SpiderFoot events, `withProvenance` (every wrapped finding has `tool` + `command`). Not built: Keyoxide notation parsing, HackTheBox/CTFtime/TryHackMe (no documented public API or login), Kaggle/itch.io/SoundCloud/Behance/Dribbble beyond profilecard. **Part 3**: `internal/dossier` + `models.Dossier` + `sec-dossier.js` (Identity > Person dossier). **Part 4**: state/cause columns in Evidence > Source coverage; `scripts/regress-sudosoc.py`; COVERAGE.md lines for every new source. Rule kept: a new collector needs `plan.go` meta + catalog + `MODULE_NEEDS/ORDER` + AR string + COVERAGE.md line.
- Plan 333 (private) holds the agreed next integrations and ideas; open it only on his word.

## 10. Where things are documented

`README.md` (overview, screenshots gallery, flags), `docs/ARCHITECTURE.md`, `docs/ACCOUNTS.md`, `docs/COLLECTION.md`, `docs/POSTS.md`, `docs/PROFILECARD.md`, `docs/INSIGHTS.md`, `docs/COMPARING-CASES.md`, `docs/COVERAGE.md`, `docs/EVIDENCE-KEEPING.md`, `docs/DISTRIBUTION.md`,
`docs/WRITING-A-MODULE.md`, `ACCEPTABLE-USE.md`, `SECURITY.md`, `NOTICE.md`, screenshots in `docs/screenshots` (numbered; add a row to the README gallery when adding one).
