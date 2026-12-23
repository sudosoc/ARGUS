# Reliability, scripting and supply chain

What was added, where it lives, and what is only tested offline. Nothing here was run against a live site.

## Polite to hosts: `internal/hostgov`
One memory of how each host answers, shared by `fetch` (pages) and `httpx` (everything else), kept on the `httpx.Client` (`Client.Gov`).
A 429 or 503 doubles the spacing for that host (1 s first step), a 403 or a bot-check page grows it ×1.5, up to 30 s; a `Retry-After`
(seconds **or HTTP-date**) is obeyed by the requests that follow. Ten good answers in a row shrink it 20 %. It only ever backs off, and
the total extra waiting per run is capped (10 min) so a hostile site cannot stall a scan. `Report.HostThrottle` lists the hosts that were slowed
(`models.HostThrottle`: signals, peak, now, recovered). Measured on a test server that allows 5 requests a second: 11 of 12 requests got
a 429 with no memory, 2 of 12 with the governor.

## Crash-safe run journal: `internal/engine/journal.go`
Every kept finding of a web scan is appended to `<cases>/.running/<scan id>/journal.jsonl` (0700/0600, flushed every second, synced when a
collector ends). When the run is saved normally the journal is deleted. After a crash, kill, closed terminal or power cut, the next
`list`/`start` in the web server finds journals with no heartbeat for 30 s and turns each into an ordinary case (`engine.Salvage`: people,
accounts, correlations and insights are rebuilt **offline**; pictures, locations, enricher page reads and archive history are not), marked
`interrupted` with a note that says what was cut short. Nothing is sent and nothing is continued by itself; run the search again to complete it.
`ARGUS_NO_JOURNAL=1` turns it off; journals older than 7 days are deleted. This is step one of checkpoint/resume (no resume yet).
The CLI also stops cleanly on SIGHUP now (unless the program was started with nohup).

## `argus -doctor`
Local checks (nothing sent): version vs the source checkout, Go version vs `go.mod`, the cases/settings/cache folders (writable, free
space, file modes read back, Windows drive under WSL, OneDrive/Dropbox, network mounts), proxy variables (credentials never printed), the
`-web` port, and `docs/TOOLS.lock`. `-doctor -net` adds two name lookups and one HEAD request to api.github.com (certificates verified,
never relaxed) and a clock-skew check. `-doctor -json` for scripts. Every problem line carries a suggested fix; nothing is run for you.

## Scripting
`-plan -json` (schema `argus.plan/1`: collectors, what each reads, where it sends; input **names** only, never values), `-quiet`
(paths or one summary line), `-exit-codes` / `ARGUS_EXIT_CODES=1` (0 ok, 1 failed, 2 input, 3 real coverage gaps, 4 several people match, 130
interrupted; off by default so old scripts keep getting 0), `-completion bash|zsh|fish` generated from the real flag set.

## Page cache v2 (`-cache-dir`, still off by default)
File = one JSON header line + the body (gzip when smaller); no base64. An in-memory index replaces the per-write directory listing
(5000 stores: about 1.2 s; the old per-write listing took about 40 s for the same). Pages with an ETag/Last-Modified are kept 24 h past
the one-hour freshness and revalidated with a conditional request (304 = no body; the evidence says "confirmed unchanged by the site").
`Cache-Control: no-store` pages are never written. Bot checks, blocks and sign-in pages are remembered in memory for 5 minutes inside a run
only; a rate limit is never remembered. The CLI prints "N from the cache, M confirmed unchanged, K read in full". Not done: `util.GetJSON`
API reads still bypass the cache.

## Supply chain
`docs/TOOLS.lock` is read by `install.sh`; the four ProjectDiscovery tools are still `latest` because their release lists could not be read
here (pin them by hand; `-doctor` reminds). GitHub Actions are still pinned by tag, not commit SHA, for the same reason. Release builds
no longer embed a build date and use `-trimpath -buildvcs=false -buildid=`; `scripts/repro-check.sh` (CI job `reproducible`) builds twice in two
directories and compares hashes (verified identical locally).

## Offline contract tests: `internal/contract`
`Fixture` JSON + `Replayer` (serves it, points `fetch.Rewrite` at it) + a case table. Fixtures say whether they are `recorded` or `synthetic`.
Today: profilecard only (collectors that read through `util.GetJSON`/`httpx` directly need a transport hook first). `selftest` gained crypto and ens cases
and a `why` hint on every result that is not a pass.
