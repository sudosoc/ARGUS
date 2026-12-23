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
