# Source gaps: what each collector returns and what its source offers that is dropped

How this was made. The "returned" columns come from the fields the code puts into `Finding.Details` (read from the source files, 2026-12-07).
The "offered but dropped" columns come from the public documentation or public response shapes of each service as known to the
maintainers; **they were not re-verified against the live services from the build environment (its network blocks most hosts)**. Treat each
"dropped" item as a candidate to confirm with a recorded response (`scripts/record-fixture.sh`, see "Recorded fixtures" below) before
building on it.

## Per collector

| Collector | Returns (details keys) | The source also offers, not used |
|---|---|---|
| `social` | existence per site, URL, verification state, family | per-site profile fields (the `profilecard` collector reads them for ~40 sites; the other ~10,000 are existence only) |
| `profiles` GitHub | name, company, location, bio, website, public e-mail, twitter, type, created, last active, repos, followers, following, avatar, SSH keys, commit identities | organisations list (`/users/U/orgs`), starred and watched counts, gists with file names, `hireable`, sponsors listing, GPG keys (`/users/U/gpg_keys`), social accounts (`/users/U/social_accounts`: all linked networks, not only twitter) |
| `profiles` GitLab | name, username, state, web URL, avatar, bio fields | public groups and projects with star counts, `created_at`, `last_activity_on`, social handles, public e-mail |
| `profiles` Keybase | full name, location, bio, proofs, picture | PGP fingerprints and key creation dates, device list (public), sigchain length and first proof date |
| `profiles` npm | maintainer e-mail, packages | per-package versions, publish dates, repository and homepage URLs, download counts |
| `profiles` Hacker News | karma, created, about | submission and comment counts and dates (`/v0/user` item list) |
| `profiles` dev.to | name, summary, location, joined, links | article list with dates and tags, follower counts |
| `profiles` Docker Hub | name, location, company, joined, repositories | image pull counts, last-pushed dates, linked GitHub/Bitbucket |
| `profiles` Mastodon | display name, bio, fields, created, counts | pinned posts, featured tags, `rel=me` verification timestamp per link, moved-to account |
| `profiles` Stack Overflow | name, location, reputation, links | all Stack Exchange sites for the account (`/users/{id}/associated`), badge counts, last access date, tags answered |
| `profiles` Lichess / Chess.com | name, country, bio, links, created, last seen | game counts and ratings by mode, streamer flag, linked profiles |
| `profiles` Reddit | karma, created, trophies | none further without listing posts (the opt-in posts collector) |
| `profiles` registry readers (Hex, MetaCPAN, Launchpad, Lobsters, Duolingo, Kitsu, LeetCode, Codewars, Matrix, Gitea, Commons, Hashnode) | name, bio, location, e-mail, links, dates (as each publishes) | package or contribution lists with dates (Hex, MetaCPAN), invited-by chain (Lobsters, kept), skills and badges |
| `profiles` NuGet / Packagist / Bitbucket (new) | package names, count, downloads, author names stated on packages, workspace name and avatar | per-package versions and dates, repositories of a Bitbucket workspace |
| `profilecard` | og tags, JSON-LD person, bio links, `rel=me`, dates for TikTok/Telegram/Steam/YouTube | follower and post counts where the page prints them (read for some sites only) |
| `people` | LinkedIn public view, ORCID, Wikidata, OpenAlex, GitHub people search | ORCID employments and education with dates, works list; OpenAlex institutions history, topics, citation counts; Wikidata sitelinks and identifiers (P-ids for other registries) |
| `images` | avatar URLs per service | image dimensions and format are read later by the photo stage; avatar *change history* is only in the history store |
| `activity` | offset, likely regions, span, confidence | none (derived) |
| `devtrace` | repositories, languages, topics, stars, organisations, commit e-mails and names, gems, commit time zone | repository creation and last push dates per repo, licence, forks, release tags and dates, package versions with publish dates |
| `keys` | key page, user IDs | key creation and expiry dates, subkeys, signature count, key server last-seen, Ariadne/Keyoxide proof notations inside the key |
| `idproofs` (new) | WebFinger links and aliases, NIP-05 key and relays | none |
| `bskygraph` | follows and followers | list memberships, starter packs, labeller flags, `createdAt` of the account |
| `footprint` | Gravatar profile (name, location, linked accounts, websites), GitHub logins for an e-mail, compromise dates, DNS of the address's domain | Gravatar verified accounts with URLs, interests, phone (when public) |
| `phone` | validity, region, carrier type, chat apps to open | none without a lookup service |
| `breach` | breach names for an address | breach dates and data classes (the public index lists them; names only are kept by design) |
| `codesearch` | whether a public file contains the address | file path, repository, line context (kept out on purpose: it may show other people's data) |
| `mentions` | news titles, dates, sources | none |
| `records`, `sanctions`, `bizreg`, `company` | filings, list matches, register entries, officers (FR), GLEIF relations | OpenCorporates and Companies House need a key (offered as keyed sources); GLEIF "direct parent exception" reasons |
| `domain` | A/AAAA/MX/NS/TXT, SPF/DMARC/DKIM, mail provider, BIMI/MTA-STS/TLS-RPT/SRV/CAA (new), RDAP registrar and dates, certificate names (crt.sh with certspotter fallback), security.txt, site metadata, Wayback, takeover candidates | favicon hash, analytics and ad IDs, technology fingerprints (httpx/whatweb when installed), TLS certificate chain details beyond names, reverse-IP neighbours |
| `keyed` (new) | per service (see docs/COVERAGE.md) | Shodan banners per port, Censys certificates, VirusTotal per-engine verdicts and resolutions, SecurityTrails DNS history, Hunter department/seniority, HIBP pastes |
| `ip` | Shodan InternetDB ports, hostnames, CPEs, tags, vulns; RDAP; geolocation; GreyNoise community | cloud-provider ranges (AWS/GCP/Azure JSON files, public) to name the provider exactly |
| `asn` | prefixes, peers | PeeringDB network record (name, website, NOC e-mail, IX presence): added in this round |
| `sitefiles` | robots.txt, sitemap, security.txt, humans.txt authors | `ads.txt` (names of ad sellers), `.well-known/` listing |
| `docmeta` | author, tool, dates from documents found on the site | embedded e-mails and paths (partly read) |
| `lookalike` | registered look-alike domains | creation dates of each |
| `webhistory` | Wayback snapshots | CDX digests (to tell real changes from re-captures), first and last capture, deleted pages: added in this round; Common Crawl index: added |
| `crypto`, `iddecode`, `uploads`, `contextual` | wallet activity, dates in IDs, file metadata, place and period context | explorers' labelled-address tags are not public |
| `posts*` (opt-in) | posts with dates, engagement, language | see docs/POSTS.md |
| `syswrap` / `syswrapopt` | each tool's output as findings; the full raw output is kept | see "Tool outputs" below |

## Tool outputs

Tools run through `syswrap` keep their raw output (`Report.ToolRuns`) and get a per-tool parser where the format was known: unparsed tools
appear as text lines. Parsers exist for whois, dig, theHarvester, subfinder, whatweb, maigret, holehe, phoneinfoga, sherlock, h8mail,
socialscan, gallery-dl, yt-dlp, dnsx, httpx, katana, amass, linkook, xtf and gitleaks (see `internal/modules/syswrap`). Blackbird and
social-analyzer were not wrapped; this round adds them with typed findings (see docs/COVERAGE.md). Their flags are taken from each
tool's own `--help`; output shapes of tools not installed here are documented guesses and are listed as "unverified" in docs/COVERAGE.md.

## Part 2 targets: present, added, or not feasible without sign-in or a key

| Target | State |
|---|---|
| PyPI | added (package named like the handle; attribution only when the package links back to the typed GitHub/handle). PyPI has no keyless user page: its user pages sit behind a bot check and ARGUS does not get past bot checks |
| crates.io, npm, Hugging Face, Codeberg, Docker Hub, GitLab | present (users). GitLab groups/projects: public projects of the user are added to the GitLab reader |
| RubyGems | present (owner's gems in `devtrace`) |
| Kaggle, itch.io, SoundCloud, Behance, Dribbble | present as profile pages through `profilecard`/og readers; Kaggle's API needs a key |
| Sourcehut | added, existence only (a public git profile at git.sr.ht/~name); no further fields are read because the page structure was not verified |
| Stack Exchange (all sites) | present for Stack Overflow; the network-wide account list is added |
| Codeforces, LeetCode, Chess.com, Lichess, Steam | present |
| Roblox | added (public JSON endpoints; response shapes from documentation, unverified live) |
| TryHackMe | not added: no documented public profile API was found, and a guessed endpoint would be a guess. Offered as a manual lead |
| HackTheBox, CTFtime | not feasible: profile data needs a login (HTB) or a numeric id with no search (CTFtime). Offered as manual leads |
| ORCID, OpenAlex, arXiv | present (`people`) |
| Semantic Scholar, DBLP, Zenodo | added to `people` (name based: results are namesakes until a linked identifier or site agrees) |
| Keybase | present |
| Keyoxide | not added as a reader: it renders proofs that are already inside the key (`keys` reads the key). Notation parsing is listed as the follow-up |
| Mastodon rel=me | present (verified-link reading in `profilecard`/`profiles`) |
| Libravatar | added (avatar exists for an e-mail hash) |
| Nostr | added (NIP-05) |
| Lemmy, Pixelfed, PeerTube | added for `name@server` handles |
| Matrix | present |
| Wayback CDX | present, extended (digests, deleted pages) |
| Common Crawl index | added |
| OpenCorporates, Companies House | need a key: added as optional keyed sources |
| certspotter fallback | present (used when crt.sh fails) |
| subfinder / amass / dnsx / httpx | present (when installed) |
| favicon hash, analytics IDs | added to the site reader |
| security.txt | present |
| PeeringDB | added |
| Shodan, Censys, SecurityTrails, VirusTotal, Hunter, HIBP, GreyNoise | added as optional keyed sources, off until a key is saved in Settings and the source is enabled |
| Blackbird, social-analyzer, SpiderFoot passive | added as typed wrappers; see docs/COVERAGE.md |

## Recorded fixtures

A fixture recorded from a live response is only useful if it contains no personal data. `scripts/record-fixture.sh URL out.json` fetches one
public URL, keeps the JSON structure and replaces string values that look like e-mail addresses, phone numbers, tokens or long ids with
placeholders before writing the file. Fixtures in `testdata/recorded/` were produced that way; those not yet recorded are marked
"shape from documentation" in docs/COVERAGE.md.
