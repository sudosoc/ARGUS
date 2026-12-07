# What SUDOSOC ARGUS collects — and what it cannot

This is the honest coverage map. "Collected" means the tool does it automatically from public, unauthenticated sources. "Manual" means it needs a login, a CAPTCHA or payment; argus does not (and will not try to) bypass those, and instead prints a pre-filled link under **Coverage → Manual leads** in the web UI and in the reports.

Nothing here can promise *everything* about a person: private accounts, data behind logins, and information that was never published are out of reach by design. The tool's job is to find everything that is publicly findable without credentials, show its provenance and confidence, and tell you exactly what it could not check.

## Per identifier

| You give | Collected automatically | Main sources | Manual / not possible |
|---|---|---|---|
| **Username** | presence on up to 10,600 platforms (WhatsMyName + Sherlock + Maigret, `-site-tier quick|core|extended|wide|all`); Bluesky social circle; activity-hours time zone (GitHub, Hacker News, Reddit, Wikipedia…); profile data (real name, location, bio, company, websites, linked accounts, public e-mails, commit e-mails, SSH-key presence) from ~22 platforms; profile **pictures**; cross-platform picture matching; 13 link-in-bio hubs (Linktree, Beacons, bio.link, Carrd, about.me…) where people list their other accounts themselves; display name, bio and picture from ~27 more creative, writing, music, video, streaming and creator platforms (Medium, Substack, Vimeo, SoundCloud, Behance, Dribbble, Kaggle, Patreon…) and Hashnode | WhatsMyName list, GitHub, Keybase, GitLab, Codeberg, npm, Hugging Face, crates.io, Docker Hub, Mastodon, Bluesky, Telegram, Steam, Reddit, Hacker News, DEV, Stack Overflow, Wikipedia, Lichess, Chess.com, Codeforces, Gravatar | Instagram, X, Facebook, TikTok, Threads, LinkedIn, Snapchat (login / anti-bot) → manual links |
| **Nickname / alias** | handle variants probed everywhere; exact-phrase web search | as above + Brave/Bing | — |
| **Full name** | sanctions screening (OFAC SDN, UN, EU and UK lists, names only); candidate person records (employers, schools, location, interests, e-mail, websites, photo) from ORCID, Wikidata, OpenAlex, Crossref, Wikipedia, GitHub, personal sites and CV PDFs (names matched across Arabic/Latin spellings and nicknames), resolved into separate identities and scored against your other inputs; name dorks; derived usernames in aggressive mode | public registries, search engines | LinkedIn (blocks automated access; optional `-browser` reads the logged-out view where LinkedIn allows it, but e-mail and CV are never in that view: paste your own logged-in view), people-search sites, Facebook (login) → manual links |
| **E-mail** | mail provider & MX; Gravatar profile **and picture**; the OpenPGP key published for it (names and other addresses on it, creation date); public source files containing it; GitHub accounts publishing it (verified) and commits authored with it; stealer-log exposure (counts/dates only); verified web mentions; the domain behind it when not a public provider | DNS, Gravatar, GitHub, Hudson Rock public index, search engines | account-existence checks on other sites (holehe wrapper if installed), breach databases (paid) → manual links |
| **Phone** | validity, country, area, line type, original carrier, time zones, formats; verified web mentions | libphonenumber (offline), search engines | owner / caller-ID (Truecaller, Sync.ME need login) → manual links; WhatsApp/Telegram deep links |
| **Domain / URL** | DNS, SPF/DMARC/DKIM, mail provider, SaaS in use (TXT tokens), RDAP registration and contacts, subdomains (CT logs + passive DNS) resolved with wildcard detection, takeover candidates, website title/tech/headers/cookies/tracking IDs, contacts and social links on the site, robots/sitemap/security.txt, TLS certificate, archived sensitive-looking URLs, analytics / ad / pixel IDs across the archived history of the site, registered look-alike domains (typos, homographs, keyword phishing names), stealer-log counts | DNS, RDAP, crt.sh, certspotter, HackerTarget, Internet Archive, Hudson Rock, the site itself | historical DNS, reverse WHOIS, Shodan/Censys deep data (paid/login) → manual links |
| **IP** | reverse DNS, ASN, RDAP owner and abuse contact, approximate location, ports/CVEs already indexed by Shodan InternetDB (no scanning by argus), GreyNoise classification, co-hosted domains, TLS certificate and web banner | DNS, RDAP, InternetDB, GreyNoise, HackerTarget | active port scanning (deliberately not done) |
| **ASN** | holder, announced prefixes, BGP neighbours, registration contacts | RIPEstat, RDAP | — |
| **Company** | likely websites verified against the page, official legal-entity records (GLEIF), Wikipedia/Wikidata, GitHub organisation, company dorks | GLEIF, Wikipedia, Wikidata, GitHub | OpenCorporates, Crunchbase, LinkedIn (CAPTCHA/login) → manual links |
| **Wallet (BTC / ETH)** | balance, transaction counts, first/last activity, contract status, ENS name, scam-report dorks | mempool.space, Blockscout | clustering and abuse databases (account) → manual links |
| **Pasted profile / post links** | creation time hidden in X, Discord, TikTok, Instagram, Bluesky, LinkedIn and Mastodon IDs (offline) | the link itself | — |
| **Location** | narrows searches, parses local phone numbers, corroborates profiles | — | — |

## Identity and accuracy

Facts are grouped per *person*, never blended across people who share a name or handle. See "Identity resolution" in the README for the rules (what links records, what never does, how scores and ✔ confirmations work). What the system will not do: pretend a name is enough. With only a common name it returns several candidates and says so; add a location, employer, e-mail or username and the best match separates from the rest.

Two records are put in one person only on evidence that is not free to fake: a shared unique identifier (e-mail, phone, ORCID, Wikidata…), a link from one profile to the other, the same personal website (not a shared link service such as linktr.ee), the same profile picture (while at most four records carry it), or the same name plus **two** independent matching facts (place, employer, school, e-mail domain, bio text). **A shared handle never joins records**, alone or as one of those two facts; when it sits next to a merge that other evidence justifies, the reason says it was not counted. Every merge is listed with its kind, strength and the two records it joins, and the operator can undo it ("Undo this merge" in the person's page, `POST /api/scans/{id}/identities/split`): the case is re-resolved from its own findings, nothing is fetched, and the undone pair stays apart. A candidate matched only by the handle you typed scores about 15–25 %, because every candidate shares it; links, pictures and shared identifiers are what raise a score.

## Pictures

Every profile picture found (about 22 sources plus Gravatar by e-mail) is downloaded by argus itself, never by your browser, through an SSRF-guarded fetcher. Each gets a SHA-256 and a perceptual hash; **pictures that match across different sites are reported as a finding** ("Same profile picture on N sources"), which is strong evidence that accounts belong together. In a live audit, the GitHub avatar of `torvalds` and the Gravatar of `torvalds@linux-foundation.org` matched, tying the account to the e-mail address.

Default avatars, logos and generated placeholders are filtered. Always open the pictures: stock images and memes also repeat. Reverse image search links (Google Lens, Yandex, TinEye, Bing) are provided for each picture; argus does not do face recognition.

## What can make a result missing

- **Rate limits and blocks.** Recorded per check and shown as *coverage gaps*. A failed check is never reported as "not found".
- **Transient failures** (timeouts, DNS, dropped connections, HTTP 429 and 5xx) on username probes are retried once after a pause, at low concurrency; a `Retry-After` header is obeyed (up to 6 s) and no more than six requests to one host run at once. A bot check, a login wall or a 403 is the site's answer and is never retried or worked around.
- **Not readable by design is not a failure.** A bot check, a sign-in wall or a 403 is the site refusing automated readers. They are counted apart (`Report.Coverage`: `by_design`, `dead`, `real`), the "real failures" figure and the re-run advice use only the real ones, and they are never retried or worked around; open them by hand.
- **Dead definitions.** A DNS failure is called a dead definition only when the resolver says "no such host" twice, a moment apart, while a control lookup works. A definition found gone in two runs at least an hour apart is switched off (`dead-sites.json` next to the disabled list; `-all-sites` ignores it).
- **Certificate errors** are shown with their reason (expired, another name, chain not trusted, old TLS). Go does not fetch missing intermediate certificates the way browsers do, so many are server misconfigurations. Certificate checking is never turned off to get past them.
- **Every gap has a cause** (`timeout`, `dns`, `tls`, `connection`, `rate_limited`, `forbidden`, `server_error`, `bot_check`, `sign_in`, `other`). The Coverage view shows the counts per cause, marks the passing ones, hints that sites whose name does not resolve may be dead definitions, and offers **Retry failed checks only**: a new search that asks just those sites again for the same username (it is a separate case; the first one is not changed).
- **Stale site signatures.** Run `argus -selftest-sites` periodically.
- **Services that were offline** during the run (the Internet Archive and crt.sh are intermittently down).
- **Search engines.** Google and DuckDuckGo usually block scrapers; Brave works best. Engines that block are skipped for the run.

## Username hits: how a hit is verified

A site answers a profile address with 200 whether or not the account exists more often than one would think (forum templates, sign-up pages, soft 404s). Three rules keep those out:

- **Status-only signatures are always checked with a random username.** About 4,000 of the 10,700 site definitions have no positive content marker, only a status code (about 2,000 of them are forum-tagged, largely Discourse-hosted communities). A hit on one of them is kept only if a random name on the same site is *absent*; if the site also "finds" the random name the hit is rejected, and if the control request fails the hit is kept as *unverified* at 40 %. Sites with a content marker are controlled only with `-verify`.
- **Generic pages are rejected.** A sign-up, log-in, landing, parked or "no such account" page (judged by its title, description and headline) is never an account, a name or a picture, whatever the signature says (`internal/pagecheck`).
- **One site, one hit.** Several definitions of one site (Peoople has Star, Unicorn, Influencer and Creator) report the same profile once; the others stay visible in the table of checks as "the same profile as …".

Hits that are still doubtful (a site search matched, the page matched neither signature, the control check failed) carry `unverified: yes`. The interface keeps them out of the lists by default and offers "Show unverified hits"; the report keeps them all.

## Time zone from activity hours

A time zone is estimated from when an account is active, assuming a normal sleep pattern, and only from a sample long enough to show a daily rhythm: 80 events on 10 days over 21 days. A dense week (a hundred events in seven days) is *not enough*: the report says "not enough data" with the sample it had, and no time zone or "office hours" claim is made. The estimate is shown as a **range**: the quietest seven hours are assumed to be centred on 03:30 local for the central value, but the hours alone cannot tell a 23:00 sleeper from a 05:00 one, so the range covers a sleep centred anywhere from 02:00 to 08:00 local (a night owl in UTC+2 reads as UTC−2 under the usual assumption, and UTC+2 is inside the range). The confidence belongs to the central value only and never exceeds 50 %; the location evidence is compared with the whole range. No Saturday/Sunday weekend is assumed: the two quietest adjacent local days are read from the data. The estimate is good to about an hour or two; shift work, automation and travel weaken it, and a sample under two months has its confidence reduced.

## How confident to be

Each finding carries a confidence. Rules of thumb: ≥ 80 % is official/cross-checked data; 40–60 % is a handle or name match that might be someone else; unverified profile matches are explicitly labelled and never followed automatically. Treat the output as leads to verify, not as conclusions about a person.

## Source status

*Source status* asks each public service once (no retry, 8 seconds each, 16 at a time) and lists the answers as they arrive (`GET /api/health?stream=1`, one JSON line per service), so a slow service no longer holds back the page. The badge with the number of coverage gaps in the run strip opens *Collection coverage*. A saved or stopped case counts a collector as finished when its report lists it as run.

## Certificate errors by host

Every certificate failure stays a failure: ARGUS never turns verification off to read a page. After a run, the ten hosts with the most
certificate failures are diagnosed once each (`internal/tlsdiag`): a handshake that sends no request, followed by verification against the
system roots. The result is shown under Evidence > Collection coverage as "Certificate errors by host" with one of: *server misconfigured*
(the server does not send its intermediate certificate; the chain verifies once the issuer is fetched from the certificate's own AIA
address, which is a fault of the server and what browsers silently repair), *self-signed*, *untrusted chain*, *expired*, *certificate for
another name*, *chain verifies now* (the failure was transient) or *could not be probed*. Fixture-tested with a local CA, intermediate and
leaf; not yet checked against the real hosts of a run.

## Weak username hits

A username-site hit whose page matched neither the "found" nor the "missing" signature starts at 30 % and is hidden behind "Show unverified
hits". The collector now asks the site about a random username too: the same status and a page of the same shape (title, size within 15 %)
means the site says nothing about the name and the hit is dropped; a clearly different page lifts it to 50 % (still unverified).
Fixture-tested; on real sites the effect is not measured yet.

## Sources added in this round

| Source | Needs | Cost | Notes |
|---|---|---|---|
| `idproofs`: WebFinger and Nostr NIP-05 | an e-mail (or `name@server`) on its own domain | 2 requests per address, 15 s each, 256 KB cap | Free mail providers are skipped. A WebFinger answer about another subject is ignored. Fixture-tested only. |
| `domain` mail policy: BIMI, MTA-STS (+ policy file), TLS-RPT, SRV service records, CAA | a domain | about 20 DNS lookups (6 s each), 1 policy page (10 s), 1 DoH request to `dns.google` for CAA | The domain name is sent to that resolver. Report addresses in TLS-RPT become e-mail leads. Fixture-tested only. |
| `profiles`: NuGet owner, Packagist vendor, Bitbucket workspace | a username | 1 request each (15 s) | Existence only: a package registry having a name says nothing about who owns the name elsewhere (confidence 0.5). NuGet's fuzzy search is filtered to packages that list the name as owner. Fixture-tested only. |
| `profiles`: PyPI package, Roblox, Sourcehut, GitLab projects, Stack Exchange network, Fediverse (Pixelfed, PeerTube, Lemmy) | a username (fediverse: `name@server`) | PyPI 1, Roblox 2 (POST id lookup, then profile), Sourcehut 1, GitLab 2, Stack Exchange 1 more per matched account, fediverse up to 3 to the typed server; all 15 s | No key. A PyPI package is tied to the person only when it links to the typed GitHub (0.75), otherwise existence only (0.3, no e-mail published). Roblox display name is a label, not a name. Response shapes are from public documentation; mock-tested, not recorded live. |
| `people`: DBLP, Semantic Scholar, Zenodo | a full name | 1 request each (25 s); Semantic Scholar's shared limit may answer 429 | No key. Name searches: only an exact name is kept, at 0.4, because two researchers can share a name; an ORCID or website shared with another record is what joins them. Mock-tested; shapes from public documentation. |
| `webhistory`: removed and changed pages, Common Crawl | a domain | 1 CDX listing (60 s, ≤4000 rows) + 2 Common Crawl requests (45 s) beside the existing history | No key. A page is "removed" when it answered 200 earlier and its latest capture is an error or redirect; "changed often" means 5 or more different content digests. Mock-tested, CDX/Common Crawl column order from their documentation. |
| `asn`: PeeringDB | an ASN | 1 request (20 s) | No key. Only role contacts PeeringDB itself marks Public are kept. Mock-tested. |
| `domain`: favicon hash | a domain | 1 request for the icon (10 s, ≤256 KB), public hosts only | Hashes are computed locally (murmur3 as internet-scan indexes store it, and SHA-256); nothing is sent to a scanner, the pivot is a search string to run by hand. A default CMS icon matches unrelated sites. Hash function checked against published test values. |
| `idproofs`: Libravatar | an e-mail (any provider) | 1 request (12 s) | The SHA-256 of the address is sent, not the address. Registered avatar = address is registered with the service, not who owns it. |
| `keyed` (**needs key**, off until saved and switched on in Settings): Shodan host, Censys host, GreyNoise context, VirusTotal, SecurityTrails subdomains, Hunter domain search, Have I Been Pwned, Companies House, OpenCorporates | an IP, domain, e-mail, company or name, as each service takes | 1 request per service and input (20 s, no retry) | The typed value goes to that service only. Keys are sent in a header where the service allows one (Shodan and OpenCorporates accept only a query parameter) and are removed from every error text; findings never contain a key. Companies House registered-office addresses are not kept. Response shapes are from each service's public documentation: mock-tested, never run against the real services. |

- **Blackbird, social-analyzer (syswrap, username)**: external tools, only if installed; their JSON is read into one typed finding per account (confidence 0.4, the tool's own verdict; the page is not read by ARGUS). Output shapes follow each README and are **not verified against a real run**; override with `ARGUS_TOOL_BLACKBIRD_ARGS` / `ARGUS_TOOL_SOCIAL_ANALYZER_ARGS`. Cost: the tool's own requests, up to 10 minutes each. No key.
- **Provenance for every wrapped tool**: each parsed finding carries `tool` and the (redacted) `command`; the raw output stays in the matching tool-run finding. SpiderFoot events of unambiguous kinds (e-mail, domain, IP, phone, name, username, social URL) become typed entities.

## Dossier, source status, regression check (Parts 3 and 4)

- **Person dossier** (People & accounts > Identity > Person dossier; `internal/dossier`, `Report.Dossiers`): a view over the report, one list per resolved person. Every line has the platform/collector, the address, the date it was read (the evidence time of the account page, otherwise the run date), evidence ids, and two confidences: *Exists* (the page/field was read) and *Belongs* (how sure ARGUS is it is this person's; capped at 0.2 when the person was matched only by a shared handle). Accounts join a dossier only through the addresses of the resolved person's records, never by handle. Writing-style similarity between two of the person's accounts appears as a `style` line capped at 0.25 and labelled a weak lead. Avatar clusters use perceptual-hash distance ≤ 6 among the person's own pictures; brand pictures are skipped. Cost: none (no requests).
- **Source status** (Evidence > Source coverage): per collector `ok`, `blocked` (half or more of its failures are bot check / sign-in / 403 / rate limit), `needs key`, `not selected`, `failed` (every check failed) with the cause and counts.
- **Regression check**: `python3 -I scripts/regress-sudosoc.py URL TOKEN [username] [--tier quick|…] [--out report.json]` runs a username investigation through the web API of a running ARGUS and prints findings, candidates, best-match name and its source, pictures shown versus hidden as brand/default, and gaps by cause. Run it on a real machine; in the development sandbox it only exercises the plumbing.

## Fifth round: names, organisations, time zone, retry phase

- **Name sources**: a self-reported profile name beats a payment/profile page title (for example "Pay X using PayPal.Me"), which beats a commit author name; a handle is never shown as a name. A nameless person may borrow a self-reported name from an account with the same handle; the page says so and the accounts are not merged.
- **Organisation pages** (for example a society page on a social site) stay as accounts with a "looks like an organisation" tag and are not turned into people or compared; a person whose bio mentions a university is still a person.
- **Time zone**: activity hours alone give a range. A range wider than 3 hours is shown as a range with what would narrow it, never as one offset. Commit dates are compared with the range; disagreeing offsets are listed with counts and possible reasons, not a verdict.
- **Slow sites**: the username scan shows its phase (scan, then retrying N slow sites with a countdown). The retry phase stops after 90 s (`ARGUS_RETRY_BUDGET_S`) and the unfinished sites appear as "retry budget exhausted" gaps. Other collectors are served in turn while it runs.

## Sixth round: wrapped tools, commit authors, names

- **Outside tool hits** (sherlock, maigret, and the other username wrappers): each hit is checked by ARGUS itself (a random name must not be served at the same address, or the page must name the handle and not the random one). Unchecked hits are shown as "tool claim, not verified by ARGUS", capped at 45%, and nothing is followed from them; hits on adult, dating, medical or political sites are left out of the account lists unless verified. Evidence > Collection coverage counts them.
- **Commit authors**: the newest-pushed own, non-fork repositories (default 40, 30 commits each; `ARGUS_COMMIT_REPOS`, `ARGUS_COMMIT_COMMITS`) are read, so two runs give the same names and e-mails; each author shows its repositories and commit count, whether the e-mail is linked to the account, and how many repositories were not read. A commit GitHub attributes to another account is left out.
- **Names**: two independent platforms stating the same first and family name (one longer than the other) corroborate it; the longer form is shown with "stated by N platforms".
- **Search results**: a result's address and title come from the same result node; the search engine's own pages are dropped.
