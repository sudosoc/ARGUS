# Copying public posts

ARGUS can copy what an account has published **in public**, from 22 places that show it to anyone without an account:
**Mastodon** (and other fediverse servers), **Bluesky**, **GitHub**, **Reddit**, **Telegram** (public channels), **Instagram** (through Instaloader) and the writing, code and media places listed below. It is the same as opening the profile in a browser where you are not signed in,
done for you and kept with the case. It never signs in, never uses a cookie, a token or a key, and never gets around a limit.

## It is opt-in

These collectors (`postsmastodon`, `postsbluesky`, `postsgithub`, `postsreddit`, `postsinstagram`, `poststelegram`, and the writing-place collectors below) never run by default, in any question, including
*Everything available*. In the web UI, **What will be collected** lists them under *Optional: copy public posts*; tick the ones you want.
On the command line name them: `argus -u someone -modules postsgithub,postsbluesky`.

## Following the accounts the case found (on by default)

The ticked collectors read the username you typed. After the people are built, ARGUS also copies the public posts of the **accounts the case found for the best match**, so the Posts page shows what the person published on every place it could read without signing in:

* Only accounts of people that are not weak and are the primary match or score at least 0.6. A namesake, a weak match or an account found only for someone else is never followed.
* The account address is read from what the case already holds (the person's accounts and records): GitHub, GitLab, Codeberg, Instagram, Reddit, Telegram channels, Bluesky, Hacker News, Stack Overflow, YouTube channels (`UC…` ids), Medium, DEV, Tumblr, Substack, WordPress, Blogger, Pinterest, Vimeo, Letterboxd, Wikipedia users, and Lemmy or fediverse accounts named `name@server`.
* At most 16 accounts, at most 4 at a time, one request a second per place, with the same rules as the ticked collectors (stops at the first refusal, respects `noindex` and opt-outs). An account a ticked collector already read is not read twice.
* Places that show posts only to people who sign in (X, TikTok, Facebook, LinkedIn, Threads, Snapchat, VK, Discord, OnlyFans, Patreon, Twitch, Spotify) are listed under **Posts → Accounts & sources** as *not collected*, never signed into.
* Each followed account says where it came from (the address and the person) in its card and in each post's panel. The same text or link on two of these accounts is checked for cross-posting like any other pair.

Turn it off with *Copy the posts of found accounts* in the form, `-no-follow-posts` on the command line, or `"no_follow_posts": true` in the API (`internal/modules/posts/follow.go`, a late enricher).

## What it copies, and from whom

* **The ticked collectors read only the username and nickname you typed.** Never a guessed or derived name; accounts found along the way are read only by the following step above.
  `name@server` (for example `ann@infosec.exchange`) names a Mastodon server; without it the largest servers are tried.
* **Mastodon:** up to about 150 public and unlisted posts: text, time, tags, mentions, links, picture addresses, counts.
* **Other fediverse servers (through the Mastodon collector):** when a typed `name@server` does not answer the Mastodon API (Pixelfed, PeerTube, Misskey and its forks, Akkoma, or a Mastodon server that keeps its API for signed-in users), the account is looked up with WebFinger (or at `/@name` and `/users/name`, asking for ActivityPub JSON) and the first four pages of its public ActivityPub **outbox** are read, up to about 150 items: notes, articles, videos, pictures and pages it created and addressed to the public, replies marked as replies, and reshares the server includes whole marked as shares. An item the outbox names only by address is fetched from the same server, at most 20 per account. The server's NodeInfo names the platform (Pixelfed, PeerTube, Misskey…; "Fediverse" when it does not say). Only plain, unsigned requests are made: a server that answers only requests signed by another server (HTTP 401 or 403, "authorized fetch") is skipped and **Posts → Sources** says so.
* **Bluesky:** up to 200 posts and replies from the public feed, shares marked as shares.
* **GitHub:** public activity (commit messages, issues, pull requests, comments, stars) and the public repositories with their topics.
* **Instagram (through Instaloader):** the public profile (name, bio, picture, link, followers, verified, business category) and up to 24 recent posts
  (`ARGUS_INSTAGRAM_POSTS`, at most 200) with caption, tags, tagged people, all the pictures of a multi-picture post, likes, comments and the **location the person tagged**, which also feeds the
  Movement view. It never signs in: the helper runs in a clean environment with no session or cookie and never reads stories, highlights or followers.
  Instagram often refuses visitors; the first refusal stops it and is recorded. A private account gives only its public card.
* **Telegram (public channels):** the latest posts of a channel from its public web preview (`t.me/s/name`), which anyone can open without an account: text, time, views,
  pictures, forwards (shown as shared), hashtags, mentions and links. Only channels that publish the preview have one; a user account, a private channel or a channel that turned
  the preview off gives nothing, and that is respected. Up to four pages (about 80 posts).
* **Reddit:** public posts and comments, when Reddit shows them to a visitor without an account. Reddit often refuses, and then the
  Sources view says so; ARGUS does not try another way. Adult-marked items are not copied.
* Text is capped at 1,200 characters per item. Pictures are kept as addresses; the picture stage fetches only a few per account
  (for fingerprints and metadata), and the Posts view loads the rest on demand, two at a time.

## What it respects

* An account that **asked not to be shown to people without an account** (Bluesky's logged-out opt-out) is skipped.
* A Mastodon account that **asked not to be indexed** (`noindex`) is skipped.
* A fediverse actor that says `noindex` is skipped the same way; items not addressed to the public are never copied.
* Private, followers-only and direct posts are never requested; the first refusal or rate limit **stops that place** and is
  recorded as a coverage gap, not retried around.
* Each place is asked a handful of times, at most one request a second.

Each place's result, including why it is partial or empty, is in **Posts → Sources**.

## What it shows

Posts has its own page in the top bar (key 3).

* **Posts → Posts:** every copied item in one list: platform, account, person, time, text, pictures and place. Filters by place (chips and a list), account, person, kind, dates, *has pictures* and *has location*, with search; ordered newest, oldest or by reaction; shown as a timeline by month, grouped by account or grouped by place. Each item opens a panel with where it comes from (place, account, person, how the account was chosen), the newer and older items, more from the same account, and the same words or link on another account. The account opens its own card (latest items, notes, cross-posts, the person) and the person chip opens the person.
* **Posts → Accounts & sources:** a tile per account, the places that need a sign-in, and a table of what came from each account and why anything is missing.
* The person's panel and the account's panel each have a *Posts* section, and the Summary shows the latest four items.
* **Posts → Activity:** items per month, hour and day of the week, what kinds of items they are, and how much reaction they get (average likes and replies, the most liked).
* **Posts → Topics & people:** most used tags and subjects, who they reply to, share and mention, sites they link to, languages written
  and measurable writing habits (length, links, questions, emoji, capitals).
* The Insights brief mentions how much was copied and what was written about most; languages written feed the persona.

The Markdown report lists the sources and the 40 most recent items; the JSON report has everything (`posts`, `post_sources`).

## The same post on two accounts (cross-posting)

When two of the accounts whose posts were copied, on different platforms, published the same text (compared without case, extra spaces, links, hashtags and mentions; texts shorter than 40 characters are not compared) or the same outbound link (tracking tags removed; links to a bare site or to the platform itself do not count) within 48 hours of each other, the case gets one *cross-posting* finding for that pair of accounts. It names both accounts and up to three matching pairs of posts with their addresses and times. Only the account's own items count (shares, stars and commits do not).

It is **a supporting signal, never proof on its own**: a quote, a headline, a link that is going round or a post someone copied match too. The correlation stage adds it to the other signals of that pair as `cross-post` (see [ACCOUNTS.md](ACCOUNTS.md#possible-links-correlations)); alone it never makes a pair "likely" or "the same". It runs after the posts collectors (an enricher of the posts collectors, `internal/modules/posts/crosspost.go`) and only when at least one of them ran.

## What it never analyses

The copied text is evidence and is shown as it was published. But the analysis never lists, and never concludes anything about,
religion or belief, health, sexual orientation or gender identity, or political and trade-union affiliation: tags, subjects, accounts
and sites that touch these are left out (see [INSIGHTS.md](INSIGHTS.md#protected-characteristics)).

## Limits to keep in mind

* Public does not mean harmless. Posts of a private person are personal data; use this only for a lawful, proportionate purpose.
* Instagram changes what it shows visitors often; expect partial results or a sign-in demand.
* A feed is a sample (the latest items), not the whole history.
* GitHub allows few requests per hour without a key and other collectors share that allowance; a refusal is reported.
* A copy is a snapshot. Posts the person deleted before the copy are not there; posts deleted after still are.

## More public places where people write (opt-in)

Same rules as above (never in a goal, only when ticked, no sign-in, about 1 request per second, items capped at 150, every read has an evidence record):

| Module | Name to type | Reads |
|---|---|---|
| `postshackernews` | Hacker News name | stories and comments from the public search index (hn.algolia.com) |
| `poststackoverflow` | **numeric user id** (names are not unique) | answers and questions, Stack Exchange public API |
| `postslemmy` | `name@server` | posts and comments from that Lemmy server |
| `postswikipedia` | name, or `name@de.wikipedia.org` | recent public edits and edit summaries |
| `postsyoutube` | channel id `UC…` (24 chars) | latest videos from the channel's public RSS feed |
| `postsmedium`, `postssubstack`, `postswordpress`, `poststumblr`, `postsdevto`, `postsblogger` | blog / newsletter / writer name | articles from the public RSS/Atom feed |
| `postsgitlab`, `postscodeberg` | user name | public activity from the user's Atom/RSS feed |
| `postspinterest` | user name | latest pins from the public board feed |
| `postsvimeo` | user name (not a numeric id) | latest videos from the public RSS feed |
| `postsletterboxd` | user name | latest diary entries and reviews from the public RSS feed |

Parsers are tested on local mock servers only; they have not been run against the live sites from the build sandbox.

## Secret scan (opt-in `secretscan`, exposure check)

Not a posts collector but opt-in in the same way: given a typed GitHub username it lists that user's **own, non-fork** public repositories (at most 5, each under 100 MB), clones them shallowly (last 100 commits, no checkout, anonymous HTTPS) into a temporary folder, runs the local `gitleaks detect --redact` over the history, and deletes the clones. Gitleaks redacts the secret itself, so ARGUS only keeps the rule name, file, line and short commit id, and never uses or tests anything it finds. Matches are pattern hits (some are examples): if one is real it should be rotated by its owner. Needs `git` and `gitleaks` (installed by `install.sh`, pinned v8.18.4). Tested against a real local repository with the real gitleaks.
