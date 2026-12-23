# Architecture

This page explains how SUDOSOC ARGUS is put together, so you can find your way around the code, change it, or add to it. For what the tool collects see [COVERAGE.md](COVERAGE.md); to add a collector see [WRITING-A-MODULE.md](WRITING-A-MODULE.md); to compare investigations see [COMPARING-CASES.md](COMPARING-CASES.md).

## The shape of it

```
 cmd/argus                one binary: CLI, web server, doctor, updater
    │
    ├── internal/app      builds an Engine: registers every module, wires proxies, keys, HTTP client
    │        │
    │        ▼
    │   internal/engine   plans which modules run, runs them, follows leads, then the analysis stages
    │        │                      │
    │        │                      └── internal/modules/*   one package per collector family (38 packages, 59 registered collectors)
    │        ▼
    │   models.Report ──► internal/output    HTML, JSON, CSV, Markdown, SQL, STIX, MISP, Maltego, GraphML…
    │
    └── internal/web      HTTP API + embedded browser UI (static/), cases, uploads, settings
```

Everything a run produces is one `models.Report`: the target, the findings, the entities, the people (identities), the photos, the timeline and location analysis, the manual leads, the raw tool runs and an integrity digest. The CLI prints it, the web server streams it and saves it as a case, and the exporters write it out. Nothing else is stored.

## Packages

| Package | Role |
|---|---|
| `cmd/argus` | Flags, the interactive prompt, `-web`, `-doctor`, `-update`, `-selftest-sites`. Builds `app.Options` and starts either a scan or the web server. |
| `cmd/sitesync` | Maintainer tool that regenerates the embedded username-site list from WhatsMyName, Sherlock and Maigret. |
| `internal/models` | The data types: `Target`, `Finding`, `Entity`, `Report`, `Identity`, `Photo`, `ToolRun`. No logic, so every other package can import it. |
| `internal/scanner` | The `Scanner` interface every module implements, and `Deps` (HTTP client, worker pool, progress callback). |
| `internal/engine` | Planning, running, pivoting and the post-collection stages (below). |
| `internal/app` | `Build(Options)`: creates the engine and registers modules in one place for both front ends. |
| `internal/modules/*` | The collectors. Each depends only on `models`, `scanner` and shared helpers. |
| `internal/httpx` | The one HTTP client: retries, proxy rotation, body caps, browser-like headers, per-host politeness. |
| `internal/pool` | The shared worker pool all concurrent work runs on. |
| `internal/identity` | Identity resolution: groups records into separate people and scores them against your inputs. |
| `internal/geo` | Geocoding (OpenStreetMap Nominatim) and location clustering. |
| `internal/media` | Safe picture download (SSRF-guarded), hashes, EXIF, OCR, `exiftool`. |
| `internal/files` | Analysis of uploaded pictures, documents and videos. |
| `internal/extract`, `internal/cvparse`, `internal/jsonld`, `internal/doc` | Text extraction: e-mails, phones, links, CV structure, structured data, PDFs. |
| `internal/intel`, `internal/rdap`, `internal/openpgp`, `internal/probe` | Domain/IP helpers, registration data, PGP keys, fetching a site as a browser would and reading its TLS certificate. |
| `internal/insights` | The conclusions stage: brief, next actions, persona, authenticity, associates, hidden links, life timeline, movement and per-fact reasoning, by fixed rules (see [INSIGHTS.md](INSIGHTS.md)). |
| `internal/fetch` | The one way to read a public page: public hosts only, per-host rate limit, short cache, named access results and evidence with a SHA-256. |
| `internal/account` | Builds one record per public account from the findings: links, claimed accounts, activity, history. |
| `internal/history` | Local file of earlier profile readings, to say what changed. |
| `internal/correlate` | Weighs which accounts may be one person's (weights, sources, reasons) and finds relations. |
| `internal/modules/profilecard` | The built-in reader of public profile pages (Instagram, TikTok, Telegram, Steam, Linktree…) that follows a bio's site and trusts it only when it links back; see [PROFILECARD.md](PROFILECARD.md). |
| `internal/modules/posts` | The opt-in collectors that copy public posts (22 sources: Mastodon, Bluesky, GitHub, Reddit, Telegram, Instagram and more) without signing in; see [POSTS.md](POSTS.md). |
| `internal/plan` | The question (goal) behind a run and what each collector reads and sends: the plan shown before anything is collected. |
| `internal/sensitive` | The word list that keeps religion, health, sexual orientation and political affiliation out of everything ARGUS derives. |
| `internal/leads` | The pre-filled manual links for sources that need a login or payment. |
| `internal/output` | Every export format. |
| `internal/settings` | Encrypted API keys and the language/model choice. |
| `internal/web` | The server: JSON API, Server-Sent Events, uploads, cases, settings, the embedded UI. |
| `internal/doctor`, `internal/health`, `internal/sitesync` | Tool check, service reachability, site-list sync. |

## What happens in a run

`engine.Run(ctx, target)`:

1. **Enrich** (`planner.go`). Validate and normalise every input (domains, e-mails, phones, wallets, coordinates, dates), turn a pasted profile link into a username, derive aliases from the e-mail and name, and add the domain behind a non-public e-mail address.
2. **Plan.** Ask each registered module `CanRun(target)`. Modules that cannot run are listed as *skipped* with the reason, not hidden.
3. **Run the first pass.** Every chosen module's `Scan` runs on the shared pool. Modules report through `emit(finding)`; the engine stamps the module name and time, extracts entities from the details, and forwards each finding live (that is what the UI streams).
4. **Pivot.** The strong new entities the first pass found (an e-mail on a GPG key, a domain on a profile, a handle in a bio) become new targets, up to `-pivot-depth` rounds and `-max-pivots` leads. Only the best-matching identity's leads are followed automatically; if the match is ambiguous, none is, and the held-back leads are listed under "pivot: offered, not followed" so the operator can act on them. One exception: a domain whose registrable name is the typed handle (`sudosoc.com` for `sudosoc`, also when it comes only from an e-mail that is not confirmed) is followed as a **lead** even while the candidates are ambiguous, because a domain check reads the domain, not a person; every finding it produces carries `lead` in its details. A domain from a candidate's own e-mail address belongs to that candidate like the e-mail does. Each followed lead records `via` so the graph can show where it came from.
5. **Post-collection stages** (in this order, each a method on `Engine`):
   - `collectEntities`: the de-duplicated list of everything found.
   - `photoStage`: download every picture, hash it, group identical ones.
   - `identityStage`: resolve people, score them, mark confirmed facts.
   - `locationStage`: geocode every location clue, cluster, score, report conflicts.
   - `archiveStage`: Internet Archive first/last capture of profiles and the domain.
   - `cloneStage`, `timelineStage`: copies of pictures and the dated-event timeline.
   - `insights.Build`: the conclusions (brief, actions, persona…), stored in `Report.Insights`.
6. **Finish.** Manual leads, interrupted flag, settings used, the integrity digest (SHA-256 of target, entities and findings).

Everything that can fail is recorded: a check that could not run is a *failure* in the report (shown as a coverage gap), never silence. The complete output of every external tool is kept whole in `tool_runs`.

The run also records when things happened, for the run timeline: each collector run's start (`modules[].started_at`) next to its duration, the stages of the run (`phases`: the first pass, each round of following leads, the enrichers, the analysis) and when each lead was followed (`discovery.steps[].at`). A collector that checks many sites one by one (social) reports each check's start, duration and outcome (`ok`, `slow`, `blocked`, `error`, `timeout`) through `scanner.Deps.Timing` into `modules[].sites`; this is measured while checking and costs no extra request. Cases saved before these fields existed simply lack them.

## Modules

A module is a Go package with a type implementing `scanner.Scanner` (see [WRITING-A-MODULE.md](WRITING-A-MODULE.md)). Modules never call each other; they only read the `Target` and emit `Finding`s. The engine decides when they run. The list lives in one place, `app.Build`, and is the same for the CLI and the web UI.

Two modules wrap other programs. `syswrap` runs external tools (`maigret`, `sherlock`, `holehe`, `theHarvester`, `subfinder`, `whatweb`, `h8mail`, SpiderFoot, the social-media collectors, anything in `-tools-file`) with `os/exec`, never through a shell, with validated arguments, a timeout, and optional API keys passed only in the environment. `uploads` and `context` do not touch the network for the files you supply.

## The web server

`internal/web` serves a small JSON API and the embedded UI.

- **Locked down by default.** Binds to loopback, needs a random access token (exchanged for an HttpOnly SameSite=Strict cookie), rejects foreign `Host`/`Origin`, requires an `X-Requested-With` header on writes, and sends a strict Content-Security-Policy (no inline script, no external assets).
- **Scans.** `POST /api/scans` starts one; `GET /api/scans/{id}/events` streams findings as Server-Sent Events; `GET /api/scans/{id}` returns the current state; exports at `/api/scans/{id}/export?format=…`.
- **Cases.** A finished scan is saved as `<started>_<random>.json` under the user's config directory (`~/.config/argus/cases`, or `ARGUS_CASES`), mode 0600. `GET /api/cases` lists them; `GET /api/cases/{id}` returns a report; `POST /api/cases/{id}/open` re-opens one.
- **Uploads.** `POST /api/uploads` reads the file body, analyses it locally (`internal/files`) and returns the analysis; a scan then refers to the upload by id.
- **Settings.** `GET/PUT /api/settings…` reads and writes the encrypted settings; keys are never returned.
- **About and updates.** `GET /api/about` reports the version, build and where data is kept. `POST /api/update/check` runs `update.sh --check` in the source checkout recorded at install time; `POST /api/update` runs `update.sh --fast` there and `GET /api/update/events` streams its output (Server-Sent Events). Both writes pass the same token, host and CSRF checks as every other write, refuse while a scan or another update runs, and are disabled with a reason when no checkout or `update.sh` is recorded. For a system install run by a non-root server, `update_sudo.go` decides how update.sh gets administrator rights: passwordless sudo (`sudo -n -k true`) runs it directly; otherwise `POST /api/update` takes `{"password": …}`, only from a loopback address with no forwarding header, checks it with `sudo -k` and `sudo -A -v` through a one-shot askpass helper (3 wrong passwords per 10 minutes), then runs update.sh with `ARGUS_SUDO_ASKPASS=1`, `SUDO_ASKPASS` (a helper script in a private 0700 folder, removed afterwards) and the password in `ARGUS_SUDO_PW` for that child only. The password is kept as bytes, redacted from every output line and overwritten when the update ends; update.sh runs in a session of its own (`setsid`), so sudo can never ask on the server's terminal. When the update installed a build of another commit, the server replaces itself with it (`update_restart.go`, `exec`: same process id, address and access token) and the page reloads once the server answers again; `ARGUS_NO_AUTO_RESTART=1`, a build without a version stamp or a failed exec leaves the old process running and the page shows the commands to start the new version. update.sh and install.sh give files in the checkout back to its owner after a run with sudo, so a later update from the page can still use git there.
- **Image proxy.** `GET /api/img` serves only pictures a scan discovered (or you uploaded), fetched by the server, so the browser never contacts a third-party host.

## The front end

Plain JavaScript and CSS under `internal/web/static`, no framework and no build step. Everything hangs off one global `UI`.

- `core.js`: helpers, `UI.api`, icons, tooltips, the dictionaries that name modules and categories.
- `state.js`: the live state of one scan (`UI.S`) and the header.
- `model.js`: `UI.M()`, a cached model derived from the findings (accounts, shared identifiers, graph, conflicts, duplicates, validation). Sections read this model; they do not recompute.
- `kit.js`: building blocks (panels, tables, KPI strips, finding lists).
- `nav.js`: the two-level navigation. A main view is registered with `UI.defineTab({id, label, sections:[…]})`; a section is either a legacy full-page view or a `render(page, M)` function.
- `sec-*.js`: one file per main view. `v-*.js`: the original full-page views (identity, graph, photos…).
- `i18n.js`, `i18n-ar.js`: the language layer (below). `uploads.js`: file inputs.
- `settings.js`: the Settings page (sections registered with `UI.settingsSection`, a search box, its own hash `#settings/<section>`). `prefs.js`: browser preferences (`argus_prefs`) and the notification preferences (`argus_notify_prefs`, `UI.notifyPrefs()`). `settings-appearance.js`: the theme editor; templates in `static/themes.json`, the dark and light slots in `argus_themes_v1`, applied before first paint by `theme.js`. `settings-about.js`: version and the update panel. Styles: `css/settings.css`.
- `entmenu.js`: the menu of a value. A renderer marks the element that shows a value with `UI.tagEntity(node, type, value)` (or `K.table`'s `entity(row)` option); right-click, a long press or `Shift+F10` opens actions fitted to the kind of value, each one an action the interface already has.
- `lightbox.js`: `UI.viewPhoto(p, siblings)`, the full-screen picture viewer (zoom, pan, previous/next, what the case knows about the picture). `UI.showPhoto` in `detail.js` stays the drawer view.
- `vlist.js`: `UI.windowRows` draws only the visible rows of a table above `UI.BIG` (300) rows, with spacer rows keeping the scroll height; `UI.inSlices` draws a long list over a few frames. Both draw everything before printing. Smaller tables never use them.
- `tour.js`: the first-run tour (`UI.startTour`), remembered in `localStorage` as `argus_tour_v1`. Styles for these four: `css/interactions.css`.
- `notify.js`: the notification centre. Every part of the interface reports through `UI.notify({kind, title, body, severity, action, key, group, …})`; the bell in the top bar (key `b`) opens a panel with one section per kind (Runs, Leads, Errors and blocks, Updates, System) plus All, each with its unread count. Items are kept in this browser's `localStorage` (`argus_notify_v1`, at most 500, removed after the days chosen in Settings > Notifications unless pinned) and every open tab follows changes. The run watcher reads the list of investigations the page already polls and the finished report, so nothing is invented and no extra polling is added. Styles: `css/notify.css`.
- `sec-runtime.js`: the run timeline on the Evidence page (after Collection coverage): collectors and the social collector's site checks on one time axis, drawn only while in view, with stage markers, zoom and pan, and a table view. Styles: `css/runtime.css`.

**Security rule for the whole front end:** scraped text (titles, URLs, bios, snippets) is only ever inserted with `textContent` or `setAttribute`, never `innerHTML`, and links are limited to `http(s)` with `rel="noopener noreferrer"`.

### Language

English is the source language of every string. In Arabic mode (`Settings → Language`, stored in the browser, page reloads) `i18n.js` sets `lang="ar" dir="rtl"`, replaces the interface's own words found in the dictionary `i18n-ar.js`, and keeps doing so as the page changes (a `MutationObserver`). A dictionary key containing `{}` stands for any carried-over text, for example `"{} findings"`. Data from sources is never translated. To translate a new string, add its exact English text to the dictionary; a Go test checks the dictionary stays consistent.

## Data and privacy

Cases and settings live under the user's config directory with restrictive permissions. Reports include everything a module returned; they contain personal data, so treat the cases folder and exports accordingly. API keys are stored in an AES-256-GCM encrypted file (the key sits beside it, or `ARGUS_SETTINGS_KEY`); they are never sent to the browser and never enter a report.

## Testing

`go test ./...` covers the engine, every module (with local fake servers, fake binaries for external tools), the exporters, settings, uploads and the web API. There is no automated test of the browser UI yet; it is checked by hand and with Playwright scripts.
