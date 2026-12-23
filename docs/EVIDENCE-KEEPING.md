# Keeping evidence

Two command-line tools for keeping what you found in a form you can show to someone else. Neither is part of a scan: they run only when you ask.

## Snapshot of a public page

```bash
argus -snapshot https://example.org/profile/ann -o evidence/ [-screenshot]
```

Reads the page once, as a visitor (public hosts only, same safety checks as every collector, no cookies, no sign-in) and writes into the `-o` folder (default `./snapshots`):

* `NAME-<UTC time>.warc` — a WARC 1.1 file (ISO 28500) with the response as it was read. `Set-Cookie` headers are left out. Opens with standard tools (checked with `warcio`).
* `NAME-<UTC time>.png` — with `-screenshot`, a picture made by your local Chrome/Edge in an empty profile (https pages that were read successfully only).
* `NAME-<UTC time>.manifest.json` — schema `argus.snapshot/1`: URL, final URL, time, HTTP status, access result, SHA-256 of the body and of every file.

Files are mode 0600. The screenshot is taken by the browser itself, so it is a second reading of the page.

## Sealed case bundle

```bash
ARGUS_BUNDLE_PASSPHRASE='a long passphrase' argus -bundle-seal case.json -bundle-out case.json.age
ARGUS_BUNDLE_PASSPHRASE='a long passphrase' argus -bundle-open case.json.age -bundle-out case.json
```

Encrypts any case or report file with a passphrase (at least 12 characters) in the [age](https://age-encryption.org) format (scrypt), so the standard `age -d` tool opens it too. The passphrase is read from `ARGUS_BUNDLE_PASSPHRASE` or the first line of standard input, never from a flag. An existing output file is never overwritten; opening a bundle with the wrong passphrase fails without writing anything. Opened files are limited to 512 MB.

To use an opened case in the web UI, put the JSON file in the cases folder (`ARGUS_CASES`).

## Third-party steps (both off unless you ask)

* `-timestamp` — sends **only the 32-byte SHA-256 of the WARC file** to the public OpenTimestamps calendars (alice/bob.btc.calendar.opentimestamps.org) and keeps the answer as `NAME.warc.ots`. The proof is *pending* until the calendar has anchored it in Bitcoin (hours); run the standard OpenTimestamps client's `ots upgrade` then `ots verify` later. ARGUS builds the proof file from the calendar's answer; it has been tested against a mock calendar, not the live ones.
* `-archive-save` — asks the Internet Archive ("Save Page Now") to keep its own copy; this sends the page address to archive.org. The result is recorded as `archive_url` in the manifest.

```bash
argus -snapshot https://example.org/a -o evidence/ -screenshot -timestamp -archive-save
```

## Signed cases: `-sign` and `-verify-case`

```bash
argus -sign case.json                    # writes case.json.argus-sig
argus -verify-case case.json             # OK: 63 sections… / FAILED: section "identities" changed (expected sha256 ab12…, got cd34…)
argus -verify-case case.json -pubkey signer.pub   # also require that this key signed it
```

The run digest inside a report (`integrity`) is a plain SHA-256 over five sections, so anyone who edits the file can recompute it. A signed case is stronger:

* every top-level section of the report (findings, evidence, identities, accounts, correlations, insights, geo, …) is hashed over its compacted JSON, so re-indenting a file or reordering keys is not a change;
* the list of hashes (the manifest) is signed with an **Ed25519** key made on first use in the settings folder (`case-signing.key`, mode 0600, created exclusively and **never silently replaced**: a damaged key file is an error). The key is never uploaded;
* verification works offline and names the section that changed, was added or was removed. Notes, the hypothesis board and undone merges (`notes`, `hypotheses`, `identity_splits`) are meant to be edited after a run; a change there is reported ("edited since signing, by design") but does not fail the check;
* the signature file carries the public key, so a third party can check the file is unchanged. **A signature proves "unchanged since the holder of this key signed it". It does not prove the content is true, and the key is not a person**: give the reader your public key through a channel they trust and have them pass `-pubkey`.

If the key is lost, old cases still verify with the public key saved inside each `.argus-sig`. Web: `GET /api/cases/{id}/verify`, `POST /api/cases/{id}/sign`. Opt-in timestamping of the signature file with `-snapshot -timestamp` is not wired in; the hash of `case.json.argus-sig` can be stamped with the standard `ots` client.

## What left this machine: `-privacy-audit`

```bash
argus -privacy-audit case.json           # Markdown; the web UI: GET /api/scans/{id}/privacy (JSON, or ?format=md); export formats privacy, privacymd
```

Joins what the run recorded with what the plan declared. Per host: number of requests, which collectors asked, and **which of the typed details appear in the requested addresses** (username, full name, e-mail, the e-mail's MD5/SHA-256 as Gravatar/Libravatar use it, phone digits, domain, IP, company, wallet). Only labels are stored, never the values or query strings. Three parts are kept apart:

* **Measured** — pages and API addresses recorded as evidence.
* **Declared, not measured** — collectors that ran but left no evidence row: the plan's own "sends to" sentence, marked as a declaration.
* **Tool commands and stages** — hosts named in an external tool's command line, the place look-up, archive history, post copying, proxies.

Limits (printed in the report): a detail can travel in a request body or header, which is not inspected; API reads and wrapped tools may contact hosts that leave no evidence row; it cannot see what other programs, your proxy or the sites do. The audit does not add an `httpx` hook: that would close the API-read gap and is a possible later step.

## Share-safe copies: `-redact`

```bash
argus -u jroe -o out -formats json,html,case -redact [-redact-mask] [-redact-key out/key.json]
```

Web: `GET /api/scans/{id}/share?format=…[&mask=1]`; the answer carries an `X-Argus-Redaction` header with the counts. Everything is done on a copy:

* e-mails, phone numbers, handles, names and IP addresses become consistent pseudonyms (`[email 1]`, `[handle 1]`, `[person 1]`, …), also inside free text, URLs and map keys; with `-redact-mask` a hint is kept (`j***@example.org`, `+** **** 5678`, `J. R.`). An e-mail's local part is treated as a handle;
* pictures, their hashes and addresses, tool output, analyst notes and pasted notes are removed; coordinates are rounded to 0.1° (about 11 km); protected topics are removed (`sensitive.Scrub`);
* the copy has no `integrity` digest of its own; `settings.redacted_from` holds the original's digest. `-redact-key` writes the pseudonym table (0600): keep it private, it undoes the redaction.

Limits: domains and web hosts are kept; a name part shorter than 4 letters and a handle shorter than 4 characters are replaced only where they are a whole field (otherwise ordinary words would change); place names in free text are not generalised. **Redaction hides identifiers. It does not make a person anonymous**: they can still be recognised from context, writing style, or pictures found elsewhere. A test renders every text export format of a sample case and fails if any original value appears.
