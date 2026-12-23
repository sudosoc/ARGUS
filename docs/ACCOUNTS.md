# Accounts, correlations and evidence

ARGUS keeps what it gathered about each public account in one place, weighs which accounts may be one person's, and records the page every part
was read from. Everything comes from public pages read without signing in.

## Accounts (`Accounts` view, `rep.accounts`)

One record per account: its card (name, bio, picture, the numbers the page shows, when it was created), the **links it lists** (each classified:
the person's own site, a link-in-bio page, a social network, a shop, a shortener), the **other accounts it claims** (from the bio text, a link on the
profile, or a personal site; *confirmed* when that site links back to the profile, so the owner stated both), its **activity** (from the public posts
copied: first and last post, posts per week, longest silence, busiest hour, average likes and replies, engagement rate where the followers are known),
its most used tags and mentions (never religion, health, sexual orientation or political topics), **what changed since the last reading**, and the
evidence ids behind each part. Click an account anywhere (the Accounts view, a graph node of type *account*, a correlation) to open it.

Shortened addresses (bit.ly, t.co…) are followed (public hosts only, redirects checked by hand) and both the short and the real address are recorded.

## Profile history

On this machine only, ARGUS keeps what each public profile looked like when it was read (`<user config>/argus/profile-history.json`, last 30 readings
per account, mode 0600). The next time the account is read it says what differs: **name, bio, picture** (by fingerprint: a re-encoded copy of the same
picture is not a change), **links added or removed**, **visibility**. Changes appear in the account, in *Profile changes* and on the timeline.
`ARGUS_NO_HISTORY=1` switches it off; `ARGUS_HISTORY=/path` moves it; deleting the file forgets it. Two readings less than five minutes apart count as one.

## Possible links (`Correlations`)

Each pair of accounts gets a score from independent **signals**. Every signal has a **weight** (how convincing it would be alone), a **source** (what each side
was read from, with evidence ids) and a **reason** in words:

| Signal | Weight | Notes |
|---|---|---|
| Cross-reference: each account names the other | 0.95 | the owner's own statement; one way 0.55, 0.8 when the naming page links back |
| Shared identifier: the same e-mail, phone or numeric/Steam id | 0.85–0.9 | |
| Shared personal site | 0.5 | a shop or support page 0.2, the same link-in-bio page 0.6 |
| Same profile picture (fingerprint) | 0.5 | very similar (crop, recolour) 0.3; a picture used by four or more accounts is a default avatar and is ignored |
| Same handle on different platforms | 0.15–0.4 | by length: short handles are common and count for almost nothing |
| Related handles (one inside the other) | 0.15 | |
| Same or similar name | 0.3 / 0.15 | |
| Different full names | against, 0.2 | not applied when the accounts name each other |
| Similar writing (character 3-grams, function words, punctuation, length) | 0.1–0.25 | only with at least 8 items and 300 words each; the weakest signal |
| Cross-posting: the same post text or the same outbound link on both, within 48 hours | 0.35–0.45 (text) / 0.15–0.25 (link) | from the posts collectors' cross-posting check; only between accounts on different platforms; a supporting signal, never "strong": quotes, headlines and links going round match too |

A two-way Keyoxide proof (see [COVERAGE.md](COVERAGE.md#keyoxide-identity-claims)) puts the key's fingerprint on each account it proves as an `openpgp key` identifier, so two accounts proved by the same key share an identifier.

Independent signals combine; contrary evidence lowers the result; the score never reaches 100%. **Similarity alone is not proof of identity**:
without something the owner stated (a cross-reference, a shared identifier, a shared personal site or link page) a pair is never "likely" or "the same"; writing
style alone never lists a pair; **a pair that shares a username and no picture, link, mention, identifier or cross-post is not listed at all** (a name or writing habit does not make up for it); a lone likeness stays "possible" or "weak". When people are compared, a pair of their accounts that is only alike (not "likely" or "the same") adds its weight as "Their accounts look alike", which is not a strong signal. Every correlation carries this caveat.

## Dependence-aware scoring (December 2026)

Signals are not all independent evidence. A name, a picture, a handle, a bio and a link to a public page are things anyone can copy in a
minute, and an impersonator copies them together. So every signal has a **class** (`CorrSignal.class`, `models.SignalClass`):

| class | kinds | meaning |
|---|---|---|
| `owner` | `cross-reference`, `identifier` | something only the owner can set up: each account naming the other, a shared key or e-mail |
| `copyable` | `username`, `related-username`, `image`, `link`, `name` | anyone can duplicate it |
| `behaviour` | `writing`, `cross-post` | a habit visible in the posts; a reposting account reproduces them together |

`correlate.combine` multiplies inside each class as before (noisy-OR, **the weights are unchanged**), then holds the `copyable` group at
**0.55** and the `behaviour` group at **0.5**, combines the three groups and applies the signals against. When a ceiling applied, the
correlation lists it in `Correlation.caps` (`code` `copy-cap` / `behaviour-cap`, `args` = kinds, uncapped %, capped %, plus an English
sentence). Consequence: a copied profile (same name, picture, handle, bio and site) is at most **0.55 and "possible"**, whatever the
number of likenesses; an owner's own statement is not capped, so a pair that also names each other still reads "same".

Name weight: two matching full names are worth 0.3 as before, but 0.2 when three or more accounts of the same scan carry the same name
or the name is very common by shape (`intel.CommonName`), and 0.1 when six or more do (a namesake storm; the `-u Seif` run). The weight is
never raised for a rare name.

### Calibration corpus (`internal/correlate/testdata/calib`)

`calibgen_test.go` generates (seeded, reproducible) 115 labelled scenarios of invented accounts: hand-written stories from real failures
(handle noise, a common first name, owner-stated links, an impersonator, coworkers, default avatars, a namesake storm) and seeded families
(namesakes, impersonators, owner links both ways / one way, shared identifiers, likeness only, repost bots, cross-posting owners, strangers).
`corpus.json` holds them, `calib.golden` holds every pair's score and verdict. `go test ./internal/correlate -run Calibration -v` prints the
reliability curve (score bucket against the share that really is one person), the Brier score, the expected calibration error and the false
"same"/"likely" counts; **a change that makes two different people read "same" or "likely" fails the build**, and a diff of `calib.golden`
shows which pairs moved. After an intended change run it with `-update-calib` and review the diff.

Measured on the corpus: before the dependence ceilings 9 impostor pairs read "same" (Brier 0.1952, ECE 0.2406); after, 0 (Brier 0.1518,
ECE 0.1957). The corpus is synthetic and flatters nothing it cannot see: the remaining error is in the 0.5-0.6 bucket, where an
impersonator and a real person who has only likenesses to show look exactly alike (the evidence cannot tell them apart, and the verdict
says so: "possible").

## Not linked: the near-miss ledger (`Report.Analysis.NearMisses`)

`correlate.NearMisses` lists up to 60 pairs that share something but were **not** listed (handle only, or under the 0.3 listing score),
closest to a verdict first. Each carries the signals found, the reason (`dropped`: `handle-only` | `below-listing`) and up to three `needs`:
the pieces of evidence that would raise it (a matching picture 0.5, one profile naming the other 0.55, a shared personal site 0.5, a shared
identifier 0.85). `gain`, `score` and `reaches` come from running `combine` and `verdictFor` again with that signal added, so they cannot
drift from the real rules. Order: evidence that changes the verdict first, then the easiest to find (picture, cross-reference, link,
identifier). A pair with a signal against it is not listed (nothing is missing), and three-letter handles are noise.

## Connections (`Relations`)

Who mentions, replies to, forwards (Telegram, Mastodon, Bluesky), tags or names whom, with how many times and the last date. The other end need not have been
read. Findings of category *relationship* put them in the graph; *correlation* findings join the two accounts.

## Evidence

Every page read for the profile cards, the bio sites, the shortener checks and the Telegram previews is recorded: address, final address, **time**, HTTP status,
**access result**, **SHA-256 of the body** and the collector. Access results: `ok`, `not_found`, `sign_in`, `challenge`, `rate_limited`, `blocked`, `timeout`,
`network`, `unsafe` (not a public host), `error`. A result other than `ok` means the page could not be read; it never shows that an account does not exist.
A repeat read within a few minutes is served from a short cache and marked *from cache* (the real fetch time is kept). Instaloader reads are recorded as
`tool` evidence (no body hash, because the tool does not give one).

## Reading pages safely

All of this goes through one fetch layer: addresses must be public hosts (and so must every redirect); requests to one host are spaced out (600 ms, at most two at
once; `ARGUS_HOST_INTERVAL_MS`); the cache keeps at most 256 pages or 48 MB for 10 minutes (`ARGUS_CACHE_TTL`, in seconds, 0 turns it off). Nothing signs in.

## Exports

* **Timeline (CSV)** (`timeline`): the dated facts as `message, datetime, timestamp_desc, source, url` (Timesketch layout; day-precision dates are stamped 00:00:00Z and say so; year/month-only entries are skipped).
* **One-page brief** (`brief`, PDF): the brief, the five top next actions and the highest-confidence evidence links on a single A4 page (printed with the local browser, like `pdf`).
* **Evidence package** (`evidence`, JSON, schema `argus.evidence/1`): evidence with hashes, accounts, correlations with weighted signals, relations, posts, and the
  report's own integrity digest.
* **Accounts** (`accounts`, CSV): one row per account.
* The ordinary exports (JSON, Markdown, HTML, GraphML, STIX…) carry the accounts' findings, entities and timeline events.

## What has and has not been tested

The readers (Instagram cards, TikTok, Telegram previews, Steam, link pages, Instaloader's output) are tested against saved and mock pages, and together in an
end-to-end test on mock public pages. **They have not been run against the live sites** from the development environment, which cannot reach them. When a
site changes its layout a reader can return less until it is updated; the access result and the evidence say what was and was not read.

## Changes of the December 2026 audit

- Names are compared through one layer that accepts the usual spellings (Elsayed/Alsayed, Abd El Rahman, Arabic and Latin forms); a name alone never merges two accounts, and a shared handle never counts as support.
- Colleague commit e-mails are not treated as the account's own; refusals (401/403/5xx) are reported as gaps, not as "no account".
