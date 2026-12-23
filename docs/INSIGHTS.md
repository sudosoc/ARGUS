# Insights: how the conclusions are made

The **Insights** view turns the evidence into conclusions. Everything in it is computed by fixed rules in `internal/insights`
when an investigation finishes; **no model is involved and nothing is fetched**. The same report always gives the same insights.
They are leads to check, not facts about a person. Each section says what it is based on, and Evidence → *Why this confidence*
shows the reasoning behind every fact.

The result is stored in the report (`insights` in the JSON), appears in the Markdown and HTML reports and in the console summary,
and is saved with the case.

## Brief

A short summary of the best-matching person: who, how well the evidence identifies them (*strong*, *moderate*, *weak*, or *no single person*),
what supports it and what to be careful about. *Strong* needs a match score of 75% or more and no unresolved ambiguity; *moderate* 50% or more.

## Next actions

Rules over the report, ordered by priority (1–100), each with why, how and what it improves:

| Rule | Priority |
|---|---|
| Possible watch-list match found: compare by hand before concluding | 96 |
| Several people match and no location given: add a location | 92 |
| Nothing found: add inputs and check coverage | 90 |
| A picture is used under a different name: check for an impersonator | 88 |
| Several people match: add an employer or school; add an e-mail or username | 84 / 80 |
| Identity looks thin or doubtful: verify it is a real person | 78 |
| Sources disagree on an attribute: resolve it | 72 |
| Exposed or takeover-prone asset found: fix it | 70 |
| Two accounts look linked (strength ≥ 0.7): confirm | 66 |
| Many checks failed (over 15%): re-run later or through a proxy | 62 |
| Manual leads (login, CAPTCHA or payment) for what you supplied | about 58–54 |
| The person's own habits expose a lot: reduce it | 52 |
| An input type is missing that would run more collectors | 48 |

## Persona

* **Languages:** from the text the person wrote about themself (bios, headlines, interests). Scripts (Arabic, Cyrillic, Chinese/Japanese, Korean, Hebrew, Devanagari, Thai, Greek) are exact; among Latin-script languages a small stop-word vote decides (English, French, Spanish, German, Portuguese, Italian, Turkish, Dutch). An undecided text is reported as "Latin script", never guessed. At least 25 letters are needed.
* **Skills and interests:** main languages and topics of public code, stated interests, headlines, ranked by weight.
* **Daily rhythm:** from the activity-hours estimate, which needs a long enough sample: at least 80 public events on at least 10 different days spread over at least 21 days (otherwise the report says "not enough data" and shows the sample, and no time zone is claimed). Then: time zone (good to about an hour or two, confidence lowered for samples under two months), the quietest six hours, the peak hour and the share of activity at night (22:00–05:00 local). The share at weekends, and statements such as "almost silent at weekends", need 100 events over 28 days (four weekends); weekdays are counted in the subject's own local days, not in UTC.
* **Habits and exposure:** handle reuse across platforms, an e-mail that matches a handle, the real name published widely, the same picture on several accounts, pictures that still carry GPS or a camera serial, personal e-mail in public commits, breaches, infostealer logs. The exposure list is what someone could use to profile the person, and what to fix when checking your own exposure.
* **First and latest trace:** the oldest account creation and the latest dated activity in the timeline.

## Authenticity

A score from 0 to 100, starting at 50, with every factor listed (points added or removed):

| Signal | Points |
|---|---|
| Oldest dated account 8+ years / 3+ years / under 1 year | +15 / +8 / −12 |
| 4+ / 2–3 independent platforms / a single source | +10 / +5 / −10 |
| Name confirmed by two platforms / no profile states a name | +8 / −6 |
| Third-party records (registers, research databases) | +10 |
| Pages written by the person | +5 |
| A published OpenPGP key | +5 |
| The same bio under different names | −15 |
| A picture also used under a different name / a picture of their own | −15 / +3 |
| Contradictions between sources | −4 each, at most −12 |
| Dated activity in 3 or more different years | +6 |

Labels: **Established** 75+, **Plausible** 55–74, **Thin** 35–54, **Doubtful** below 35. It also flags individual accounts (no name, empty profile, a picture reused under another name, created in the last 90 days).
It is a set of observable signals. A new real person scores low; a careful fake can score well.

## Key associates

Ranked by strength: Bluesky mutual follows (0.8) and accounts followed by many of the subject's follows (0.3–0.8); employers and schools stated by profiles (more sources and confirmation raise it); public GitHub organisations. Independent evidence combines. A public connection is a lead about interaction, not proof of a relationship. Associates need a Bluesky account or profiles that state organisations; otherwise the section says so.

## Hidden links

Pairs of accounts that nothing stated as linked but that share: a **handle pattern** (the same letters with different decoration: `lhassan`, `l.hassan`, `lhassan89`; 0.55), **similar text** (at least 45% of overlapping three-word phrases in their bios), a **shared value** (the same e-mail, phone or personal website on different platforms; 0.85), or a **similar picture** (fingerprints differing in at most 10 of 64 bits but not identical: the same photo cropped or recoloured). Strong ones are worth confirming by hand.

## Life timeline

Every dated fact in order, facts per year and the unusual stretches: a **burst** (three or more accounts from different sources created within 30 days), a **gap** (two years or more without a dated trace, or a latest trace older than two years), **recent** activity (within 60 days) and a single dated fact. A gap can mean the person was offline, or that the evidence for those years was not collected.

## Movement

From pictures that carry GPS and a date, and from the location evidence. Sightings within 50 km form a place; the most supported is the home region (the location analysis's best place wins); moves between places are listed in date order with the distance. Fewer than three dated sightings is thin evidence and the section says so. A place is where evidence points, not where the person is now; GPS in a picture can be copied from elsewhere.

## Why this confidence

For each fact about the best-matching person: **confirmed** (two or more independent platforms), **self-reported** (only the person's own profile), **single source** (one third-party record) or **contested** (sources disagree), with the sources, the source reliability and the earliest dated trace.

## Case health (`Report.Analysis.Health`)

How much does the case know about its best-matching person, and what is the cheapest way to know more? Ten slots with weights that add
up to 100: a name the owner stated (14), a personal picture that is not site artwork (10), a second independent platform (12), an
owner-stated link between two accounts (14), an e-mail or phone tied to the person (10), a stated place (8), a time-zone range of three
hours or less (8), an employer (8), a dated history of a year or more (8), public posts read (8). Each slot is `known`, `weak` (counts
half) or `unknown`. `score` is the weighted share; `trust` is the share of the known weight backed by two or more sources.
`next` lists up to five steps ordered by slot weight divided by cost (plan weight light = 1, medium = 2, heavy = 4): the collector that
could fill the slot and has not run yet, what it reads and where it sends, whether it is opt-in (posts collectors are, and stay so),
and whether the report already holds it among the offers. A slot behind a sign-in wall says so (`blocked`); ARGUS never signs in.
Protected topics are never slots. Golden scores: `analysis_test.go` (the real `sudosoc` run scores 34, trust 0).

## Contradictions (`Report.Analysis.Contradictions`)

Rule checks over the accounts of the best-matching person. A contradiction is a question for the analyst, never a verdict, and each one
carries the likely harmless explanation and what to look at. No score is changed.

| code | severity | rule |
|---|---|---|
| `contra-creation-after-claim` | low | the account was created after the year its own bio says "since" |
| `contra-post-before-creation` | medium | a post is dated before the account's creation date |
| `contra-timezone-clash` | medium | two accounts with 100+ events each whose activity ranges (`geo.InferRange`) do not meet at the widest sleep assumption |
| `contra-script-clash` | low | two accounts with 200+ letters each written (90%+) in different scripts; a writing script only, never a statement about origin or belief |
| `contra-copresence` | medium | two geotagged, dated pictures farther apart than 900 km/h allows after removing the local-time difference (longitude / 15 h) and 2 h of slack |
| `contra-name-handle-email` | low | the name, the address and the handle share no word |

Each has `code` + `args` (the interface words it in any language), the English `why`, `innocent` and `check`, and evidence ids.
`insights.BuildAnalysis(rep)` produces the whole `Analysis`; the engine stores it in `Report.Analysis` after `insights.Build`.

## Protected characteristics

ARGUS never derives anything about **religion or belief, health, sexual orientation or gender identity, or political and
trade-union affiliation**, even when such words appear in the evidence. There is no setting to turn this off.

* The Insights are built only from text that passes the check: interests, skills and topics, headlines, organisations and schools
  (as associates), timeline events. A person's own name is never filtered.
* After the insights are built, every remaining piece of text is checked once more; anything that still touches these areas is replaced
  by `[withheld]` so a new analysis cannot leak by accident.
* The Limits line says how many items were left out, never what they were.
* The evidence itself (the profiles and findings as collected) is not edited: it is what was found. Only what ARGUS *concludes* is restricted.

The check is a plain word list (English and Arabic, with common stems and folding of Arabic letter forms), in `internal/sensitive`.
It leans towards leaving things out, so a harmless text that uses one of the words (for example a church as an employer) is left out
too. It cannot recognise every way of saying these things, so it lowers the risk and is not a guarantee.

## Limits

* Insights describe the **best-matching person**. If none could be resolved, only the sections that do not need one are filled.
* They are only as good as the evidence: a sparse run gives sparse insights, and the *Limits* line says which section lacked what.
* The sentences are English in every language setting (the labels and headings follow the interface language).
* Reports and exports always include them; they never leave your machine.

## Hypothesis board

Insights → *Hypothesis board* is the analyst's own space. Add a claim you are testing (for example "these two accounts are one person"), set it open / supported / refuted, and attach what supports it and what speaks against it, each with an optional page or account address. ARGUS computes nothing from it: it keeps the reasoning next to the evidence. The board is saved with the case (`POST /api/scans/{id}/hypotheses`, validated and size-limited) and appears in the Markdown export. Similarity is never proof: write down what would settle the question.

## Changes of the December 2026 audit

- **Protected topics** are withheld from every insight: glued hashtags, Arabic plurals and dossier topics are caught, and a person's own name is not a protected word. Shared evidence is never rewritten by the scrub.
- WHOIS dates are not account-creation dates, and records about other people are not credited to the best match.
- A hosting or cloud data centre is never named as the most likely location.
