#!/usr/bin/env bash
# Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only
#
# Records one public JSON response as a test fixture, with personal data replaced by placeholders so the file is safe to commit.
#   scripts/record-fixture.sh URL testdata/recorded/name.json [--keep NAME ...]
# Run it on a machine that can reach the site. It sends one GET with no cookies and no sign-in. E-mail addresses, phone-like numbers,
# long hex/base64 tokens and string values under keys such as "email", "token" or "key" are replaced. Personal-name fields (name, bio…) are replaced too. Values listed after --keep (a
# public brand or sample account such as octocat) are left as they are. Read the result before committing it.
set -eu
[ $# -ge 2 ] || { echo "usage: $0 URL out.json [--keep NAME ...]" >&2; exit 2; }
URL="$1"; OUT="$2"; shift 2
KEEP=""; if [ "${1:-}" = "--keep" ]; then shift; KEEP="$*"; fi
HERE="$(cd "$(dirname "$0")" && pwd)"
curl -fsS --max-time 20 -A "argus-fixture-recorder" -H "Accept: application/json" "$URL" | KEEP="$KEEP" python3 -I "$HERE/sanitize-fixture.py" "$OUT"
echo "wrote $OUT: read it before committing"
