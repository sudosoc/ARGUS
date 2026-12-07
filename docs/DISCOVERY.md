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
(`followed`, `held`, `stopped`) with the lead, its trust (`confirmed` or `lead`), the reason, and how many results and new entities that step produced.

## Handles that are not followed

A username lead must be a handle the person chose (written in a bio, a verified linked account, an exact match). A handle a platform made up, such as a Gravatar profile slug like `successfulsupernaturally6b1c3cdcc2` (words followed by a hex-like tail), a hash or a UUID, is logged as `skipped` with the reason "generated handle" and is never searched: a scan of thousands of sites for a random string only finds strangers. The name, location and avatar of that same profile are still used as facts.

## What it does not do

- It does not decide that two accounts are one person: the identity resolver and the correlation engine keep their rules (a shared handle never merges).
- It does not look at what a picture shows (landmarks, buildings, scenery). Photos get EXIF (GPS, capture time, camera, software) and perceptual hashes only; reading scenery would need an image model or a third-party upload, and a place seen in a photo would still be a hint, never proof. Not built.
- It does not sign in, solve CAPTCHAs or get around limits, and it does not copy posts unless the operator ticked the opt-in post collectors.
- Nothing here was run against live sites: the behaviour is tested with fake collectors (chains of e-mail, domain, address; a lead awaiting approval; a time budget).
