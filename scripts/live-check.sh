#!/usr/bin/env bash
# Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only
#
# Live check: runs the readers against real public accounts on THIS machine and prints a short report, so you can see which
# sites ARGUS can read from your network and which readers need work. It signs in nowhere and reads only public pages of
# well-known brand accounts. Paste the report back to whoever is improving ARGUS.
#
#   scripts/live-check.sh            full check (builds argus if needed, about 2 to 4 minutes)
#   scripts/live-check.sh --quick    only the network reachability table
#
# Needs: bash, curl, python3. Go is used to build argus if it is not installed.
set -u
cd "$(dirname "$0")/.." || exit 1
QUICK=0; [[ "${1:-}" == "--quick" ]] && QUICK=1
UA="Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124 Safari/537.36"
WORK="$(mktemp -d)"; trap 'rm -rf "$WORK"' EXIT

# The installer puts Go in ~/.local/go (or /usr/local/go), which is often not on PATH: find it there too.
if ! command -v go >/dev/null 2>&1; then
  for d in "$HOME/.local/go/bin" /usr/local/go/bin; do
    [[ -x "$d/go" ]] && { PATH="$PATH:$d"; break; }
  done
fi

echo "== environment"
echo "date:     $(date -u +%FT%TZ)"
echo "system:   $(uname -srm)$(grep -qi microsoft /proc/version 2>/dev/null && echo '  (WSL)')"
echo "go:       $(go version 2>/dev/null || echo 'not installed')"
echo "python3:  $(python3 --version 2>&1)"
echo "git:      $(git rev-parse --short HEAD 2>/dev/null) $(git log -1 --format=%s 2>/dev/null | cut -c1-70)"
for t in exiftool tesseract instaloader maigret sherlock; do printf "%-10s %s\n" "$t:" "$(command -v $t || echo 'not installed')"; done

echo; echo "== can this network reach the sites? (HTTP status; 000 = no connection)"
reach() { printf "  %-34s %s\n" "$1" "$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 -A "$UA" -L "$2" 2>/dev/null)"; }
reach "Instagram (profile page)"   "https://www.instagram.com/instagram/"
reach "Facebook (profile page)"    "https://www.facebook.com/facebook"
reach "TikTok (profile page)"      "https://www.tiktok.com/@tiktok"
reach "Telegram (t.me profile)"    "https://t.me/telegram"
reach "Telegram (channel preview)" "https://t.me/s/telegram"
reach "Steam community (xml)"      "https://steamcommunity.com/id/gabelogannewell/?xml=1"
reach "YouTube (channel)"          "https://www.youtube.com/@YouTube"
reach "Threads"                    "https://www.threads.net/@zuck"
reach "Linktree"                   "https://linktr.ee/linktree"
reach "GitHub API"                 "https://api.github.com/users/octocat"
reach "Mastodon"                   "https://mastodon.social/api/v1/instance"
reach "Bluesky API"                "https://public.api.bsky.app/xrpc/app.bsky.actor.getProfile?actor=bsky.app"
reach "Reddit JSON"                "https://www.reddit.com/user/spez/about.json"
[[ $QUICK == 1 ]] && exit 0

echo; echo "== build / update"
if [[ -x ./argus-live-check ]]; then rm -f ./argus-live-check; fi
if command -v go >/dev/null 2>&1; then
  go build -o "$WORK/argus" ./cmd/argus 2>&1 | tail -5 && echo "built from this checkout"
  ARGUS="$WORK/argus"
elif command -v argus >/dev/null 2>&1; then
  ARGUS="$(command -v argus)"
  [[ -x /usr/local/bin/argus ]] && ARGUS=/usr/local/bin/argus
  echo "using installed argus at $ARGUS (go not found): $("$ARGUS" -version 2>&1 | head -1)"
  echo "all argus binaries on PATH:"; type -a argus 2>/dev/null | sed 's/^/    /'
  HEAD_SHORT="$(git rev-parse --short HEAD 2>/dev/null)"
  if [[ -n "$HEAD_SHORT" ]] && ! "$ARGUS" -version 2>&1 | grep -q "$HEAD_SHORT"; then
    echo "WARNING: this binary is not built from the checked-out commit ($HEAD_SHORT); results below may be from an OLD version."
  fi
else echo "neither go nor argus found: run ./install.sh first"; exit 1; fi
[[ -x "$ARGUS" ]] || { echo "no argus binary"; exit 1; }
export ARGUS_NO_HISTORY=1
"$ARGUS" -version 2>&1 | head -1

echo; echo "== doctor (optional tools)"
"$ARGUS" -doctor 2>&1 | head -40

summ() { python3 - "$1" <<'PY'
import glob, json, sys
d = sys.argv[1]
fs = sorted(glob.glob(d + "/*.json"))
if not fs:
    print("  (no report was written)"); sys.exit()
r = json.load(open(fs[-1]))
ev = r.get("evidence") or []
print("  pages read: %d  (ok %d, not ok %d)" % (len(ev), sum(e["access"] == "ok" for e in ev), sum(e["access"] != "ok" for e in ev)))
byh = {}
for e in ev:
    h = e["url"].split("/")[2] if "//" in e["url"] else e["url"]
    byh.setdefault(h, []).append(e["access"] + ("/%s" % e.get("status") if e.get("status") else ""))
for h, v in sorted(byh.items()):
    print("    %-34s %s" % (h, ", ".join(sorted(set(v)))))
a = r.get("accounts") or []
print("  accounts: %d" % len(a))
for x in a:
    n = x.get("numbers") or {}
    act = x.get("activity") or {}
    print("    %-28s name=%-22s followers=%-8s posts_read=%-4s claims=%-2d links=%-2d photo=%s" % (x["key"], (x.get("name") or "-")[:22], n.get("followers") or n.get("subscribers") or n.get("audience") or "-", act.get("posts", "-"), len(x.get("claimed") or []), len(x.get("links") or []), "yes" if x.get("photo") else "no"))
c = r.get("correlations") or []
print("  correlations: %d" % len(c))
for x in c[:5]:
    print("    %s ~ %s  %s %.0f%%  %s" % (x["a"], x["b"], x["verdict"], x["score"] * 100, ", ".join(s["kind"] for s in x["signals"])))
bad = [m for m in (r.get("modules") or []) if m.get("error")]
for m in bad:
    print("  MODULE ERROR %s: %s" % (m["name"], m["error"][:160]))
fails = {}
for f in r.get("failures") or []:
    fails.setdefault(f.get("module", "?"), []).append(f.get("error", "")[:110])
for m, v in sorted(fails.items()):
    print("  gaps %s: %d  e.g. %s" % (m, len(v), v[0] if v else ""))
PY
}

run() { # run LABEL ARGS...
  local label="$1"; shift
  echo; echo "== $label"
  local dir="$WORK/out-$RANDOM"; mkdir -p "$dir"
  timeout 240 "$ARGUS" "$@" -no-pivot -o "$dir" -formats json -no-color >"$dir/console.txt" 2>&1
  local rc=$?
  echo "  exit code $rc   ($(wc -l <"$dir/console.txt") console lines)"
  [[ $rc != 0 ]] && tail -n 8 "$dir/console.txt" | sed 's/^/  | /'
  summ "$dir"
}

run "Telegram: profile card + channel posts (@telegram)"    -u telegram -modules profilecard,poststelegram
run "Instagram: profile card + Instaloader (@instagram)"    -u instagram -modules profilecard,postsinstagram
run "TikTok / YouTube / Steam / Linktree cards"             -u linktree -modules profilecard
run "GitHub + Mastodon + Bluesky posts (octocat / gargron / bsky.app)" -u octocat -a gargron -modules postsgithub,postsmastodon,postsbluesky
echo; echo "== done. Paste everything above into the chat."
