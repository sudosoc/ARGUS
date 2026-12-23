# Automatic discovery

ARGUS already follows strong identifiers it finds (an e-mail's domain, a domain's addresses, a confirmed handle) for a fixed number of rounds. **Automatic discovery** (`-discover`, or the "Automatic discovery" box in the form) adds the controls a long run needs. It changes nothing for a run that does not switch it on, apart from the log described below.

| Control | What it does |
|---|---|
| Adaptive depth | Rounds continue past `-pivot-depth` while a round still found something new, up to `-max-depth` (default 5). A round that finds nothing new ends the following and the log says so. |
| Approval for unconfirmed leads | A lead that is only plausible (a domain named after the typed handle, an unconfirmed e-mail) is **not** followed. It becomes an offer ("Leads found but not followed") with its reason; one click shows what would be collected and starts a separate search. Confirmed identifiers continue by themselves. |
| Time budget | `-discover-budget 10m` (the form has minutes) limits the following rounds. The first pass is never cut short by it. |
| Limits already present | `-max-pivots` caps followed leads for the whole run; `-modules` and the question's plan limit what a followed lead may run; the per-host rate limit, retries, and the retry cap of the username scan still apply. |

## The log

Every run records `Report.Discovery` (JSON key `discovery`), shown as **Discovery log** in Evidence > Collection coverage:
mode (`fixed` or `adaptive`), rounds run, leads followed, leads waiting for approval, entities first found by the following, why it stopped, and one step per decision
(`followed`, `held`, `skipped`, `stopped`, `retracted`, `enriched`) with the lead, its trust (`confirmed` or `lead`), the reason, and how many results and new entities that step produced.

## How a step is trusted

Every followed step records its **Source** (the finding and collector that produced the lead, and the lead it came through, for example "Gravatar profile (footprint) via email:…") and the specific reason it was trusted. `Strong` alone is not trust. A lead is **confirmed** only when the person chose it (a verified linked account, a bio site that links back, an address their own commits or profile publish), when it is stated on their own page or registration, or when two independent collectors report it. A lead one collector reports alone is **single source**: followed as before, labelled as such, and held for approval when automatic discovery is on. A made-up handle is **generated** (skipped).

Hosts and links that are only hinted at (a search result such as rank 1 at 40%, a profile's website field, a bio link) are never dropped: they are listed under "Leads found but not followed" with their source and trust **weak**, and are followed only when you approve (at most 25 per run). Platforms and search engines are not leads.

## Round numbers

`Rounds` counts the rounds that followed something. A look at the leads that follows nothing is not a round: its held, skipped and stopped steps are filed under the last round that did (0 = right after the first pass), so the summary and the step numbers always agree.

## Following leads while the first pass runs

The first pass can take minutes: a username is checked on thousands of sites, then the failed checks are retried. Leads used to wait for all of it. Now, each time a collector of the first pass finishes while others still run, the engine looks at what was kept so far and starts the leads that need no judgement about who they belong to, so their results are ready when the first pass ends. It is on whenever following is on; `-no-early-pivot` turns it off (`app.Options.NoEarlyPivot`, `engine.Config.EarlyPivots`, `internal/engine/early.go`).

It is narrow on purpose, because it decides on part of the data:

| Rule | Why |
|---|---|
| Only e-mail addresses, domains and IP addresses | A username lead runs the username scan, the slow collector itself; it waits for the rounds. |
| Only leads the person chose or stated on their own pages or registrations (an `Entity.Basis`, or a collector such as `profiles`, `profilecard`, `domain`, `company`, `keys`) | A lead one collector reports alone, one confirmed only by two collectors agreeing, a lead named after the handle, a weak lead, a name or a derived handle can change with the rest of the first pass; they wait. |
| The identity filter is applied to what was kept so far | A lead that already belongs to another candidate, or comes while several people plausibly match, waits. |
| Only through collectors that have finished their first-pass work (or are not part of it), one early run at a time | No collector works on two targets at once. |
| Not when the only input is a short or common username; never with `-no-pivot` | Same as the rounds. |
| Early runs count against `-max-pivots` | One limit for the whole run. They are not limited by `-discover-budget`, which limits the rounds after the first pass. |

**Checked again.** When the first pass ends, every early lead is checked against all of it with the same identity filter the rounds use. If the full results tie it to another candidate (several people plausibly match), what the early run found is kept apart: each finding says so under "found by", loses its strong identifiers (nothing it mentions is followed or merged into the person), and the lead is offered under "Leads found but not followed", as it would have been without early following. The early request itself was already sent; this is the one cost of deciding early.

**In the log.** Early decisions are steps of round 0 with `early: true`: `followed` ("Followed during the first pass") or `retracted` ("Followed early, then kept apart"). `Discovery.Early` counts the early leads, `Discovery.Retracted` those kept apart; both are in the Discovery log stats. What an early run finds feeds the rounds as usual.

## Reading accounts while the first pass runs

`profilecard` reads the public page of every account the username scan finds (name, bio, picture, links). That reading used to start only when the whole first pass had ended, so an account found in the first seconds waited for the slowest collector. Now the engine watches the first pass: each time a finding is kept, it asks the enricher which accounts the case so far calls for and starts reading the new ones at once, a few at a time, while the other collectors still run. It is on by default; `-no-early-enrich` turns it off (`app.Options.NoEarlyEnrich`, `engine.Config.EarlyEnrich`, `internal/engine/earlyenrich.go`).

The case does not change, only when the pages are read:

| Rule | Why |
|---|---|
| After the first pass, the pivot rounds and the de-duplication, the list of accounts to read is taken from the finished case, exactly as without early reading | An account another collector read in depth after all, or one pushed past the limit of 60, is not read: a page read early for it is thrown away, never added. No extra or duplicate findings, and every check on the page (sign-in pages, challenges, "no such user") runs the same way. |
| Only enrichers made of independent reads (`Enricher.Jobs` and `Enricher.Read`) | `profilecard`'s is one. The Keyoxide enricher of `keys` and the cross-posting enricher of the posts collectors look at the whole case (links found anywhere, every post of every account), so they keep running after the first pass. |
| Only when the enricher's collector is part of the first pass, at most 90 reads started early, none once the first pass is over or the run is stopped | Early reading must never read more than the late path would, by much. |

**In the log.** The enricher's module run counts the reads that were started early (`ModuleRun.Early`). When following is on, the Discovery log has a round-0 step with `early: true` and action `enriched`, which says how many accounts were read while the first pass ran.

## Handles that are not followed

A username lead must be a handle the person chose (written in a bio, a verified linked account, an exact match). A handle a platform made up, such as a Gravatar profile slug like `successfulsupernaturally6b1c3cdcc2` (words followed by a hex-like tail), a hash or a UUID, is logged as `skipped` with the reason "generated handle" and is never searched: a scan of thousands of sites for a random string only finds strangers. The name, location and avatar of that same profile are still used as facts.

## Following a person's name

The run does not depend on what you typed. After the first pass, and after every round, the identity resolver is read again. If the best-matching person has a **name** that is either written by the owner on their own profile (a profile or payment-page name field, not a commit line) or stated by two independent platforms, that name becomes a lead. It is followed by the light name collectors only: `people`, `records`, `mentions`, `dorks`, and `sanctions` only when you chose it by name. Collectors you did not choose, and opt-in collectors (posts, secretscan, syswrapopt), never follow it.

**Context.** The search carries what is already known so people of the same name can be told apart: location and employer (the typed ones first, then ones the profiles state themselves or two platforms agree on) in `Target.Location` and `Target.Company`, and a `Target.Context` list (`handle:…`, `email-domain:…`, `employer:…`, `location:…`). The step in the log shows the same list.

**Guards.** A name is only offered (under "Leads found but not followed", type `name`), never followed, when: several people plausibly match what you typed; the profile that states it is not tied to anything you typed; it has one weak source (a commit line, or a page that is not the owner's); or it is common or too short (`intel.CommonName`: one word, initials, very short, or both first and family name in a short list of very frequent names). At most 2 names are followed per run, and at most a third of the pivot budget. The name you typed is never searched twice.

**Never merged by name.** What a name search finds is quarantined: every finding says "found by a search for the name …", and nothing it mentions is a strong lead, so it is not followed further. It enters identity resolution under the usual rules (name plus two supporting facts; a shared handle never merges), never by the name alone.

## Derived handles

From a followed name (and the local part of an address the profile publishes) the engine builds at most 4 candidate handles per run, 3 per round, such as `firstlast`, `first.last`, `flast`. Handles under 6 characters, common or generated ones, and ones already known are skipped. They run through the username collectors, which keep their canary and page checks, so a handle that belongs to nobody the page names is rejected. Results are marked `confidence class: derived`, capped at 45%, and are followed no further than this one round. A derived handle needs no approval, because it is checked and labelled; the operator can still limit it with `-modules`.

## Conclusions

After the correlation stage the engine writes `Report.Inferences`. Each has a kind, a statement, a confidence (never above 95%), the evidence ids it rests on, its basis in words, and the caveat that similarity is never proof of identity:
- `same-owner`: two accounts that state each other (cross-reference or shared identifier correlation of "same" or "likely");
- `name-on-platforms`: a name stated by two or more platforms in the one resolved person (lower confidence for a common name);
- `employer-domain`: the domain of a non-public e-mail contains the employer the same profile states.
Protected topics are scrubbed from the text.

## What it does not do

- It does not decide that two accounts are one person: the identity resolver and the correlation engine keep their rules (a shared handle never merges).
- It does not look at what a picture shows (landmarks, buildings, scenery). Photos get EXIF (GPS, capture time, camera, software) and perceptual hashes only; reading scenery would need an image model or a third-party upload, and a place seen in a photo would still be a hint, never proof. Not built.
- It does not sign in, solve CAPTCHAs or get around limits, and it does not copy posts unless the operator ticked the opt-in post collectors.
- Name and handle pivots, and the conclusions, are tested with fake collectors only; the collectors themselves do not yet read `Target.Context`, so today it is carried, logged and available to them, not used to filter results.
- Nothing here was run against live sites: the behaviour is tested with fake collectors (chains of e-mail, domain, address; a lead awaiting approval; a time budget; a stated e-mail followed while a slow collector still runs, and kept apart when the rest of the first pass makes the person ambiguous).

## Changes of the December 2026 audit

- Early following starts only collectors the operator chose; a collector that was not chosen is never started by a lead.
- A lead retracted after the full first pass is marked "kept apart" (`Details["kept apart"]`) and never reaches the resolver.
- Platform hosts (a social network's own domain) are never followed as the person's own domain (`siteid.Platform`); `www.` is normalised.
- Names used as leads are matched in any accepted spelling (see COVERAGE.md); a lead that cannot be followed becomes an offer instead of vanishing.
