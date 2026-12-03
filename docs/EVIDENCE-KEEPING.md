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
