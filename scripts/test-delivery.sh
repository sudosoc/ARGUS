#!/usr/bin/env bash
# Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only
# Offline checks of the delivery scripts. Never runs the real installers and never uses sudo:
# update.sh runs in a throwaway git checkout with a fake install.sh, HOME points to a temp dir.
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
fail=0
check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; fail=1; fi; }

for f in install.sh update.sh uninstall.sh scripts/*.sh; do check "bash -n $f" "bash -n '$ROOT/$f'"; done
if command -v shellcheck >/dev/null; then check "shellcheck (errors only)" "shellcheck -S error '$ROOT'/install.sh '$ROOT'/update.sh '$ROOT'/uninstall.sh"; else echo "skip shellcheck: not installed (explicit, not a pass)"; fi

# 1. Makefile runs the bash scripts with bash (dash has no pipefail)
check "make update/install use bash" "! grep -nE '^[[:space:]]+sh \./(update|install)\.sh' '$ROOT/Makefile'"

# 2. a failed rebuild with nothing to pull must not discard uncommitted edits
mkdir -p "$T/remote.git" "$T/src" "$T/home"
git init -q --bare "$T/remote.git"
cp "$ROOT/update.sh" "$T/src/update.sh"
printf '#!/usr/bin/env bash\nexit 1\n' > "$T/src/install.sh"
echo base > "$T/src/notes.txt"
(cd "$T/src" && git init -q -b main . && git add -A && git -c user.name=t -c user.email=t@t commit -qm init \
  && git remote add origin "$T/remote.git" && git push -q origin main)
check "test setup: remote has main" "git ls-remote '$T/remote.git' main | grep -q ."
echo "MY UNCOMMITTED EDIT" >> "$T/src/notes.txt"
HOME="$T/home" bash "$T/src/update.sh" --force --no-tools >/dev/null 2>&1
check "failed rebuild keeps uncommitted edits" "grep -q 'MY UNCOMMITTED EDIT' '$T/src/notes.txt'"

# 3. upgrade_tools never upgrades the pinned xtf from a package index
check "update.sh skips xtf in upgrade_tools" "grep -qE 'xtf\) continue' '$ROOT/update.sh'"

# 4. the phoneinfoga checksum check fails closed
check "phoneinfoga installs only with a matching checksum" "grep -q 'checksum missing or wrong: not installed' '$ROOT/install.sh' && grep -q 'checksums unavailable: not installed' '$ROOT/install.sh'"

# 5. an unreachable go.dev reaches the explicit die message instead of exiting silently
check "install_go tolerates a failed curl" "grep -q 'head -n1 || true)' '$ROOT/install.sh'"
out="$(bash -c 'set -Eeuo pipefail; v="$(false | head -n1 || true)"; echo reached')"
check "pattern used for go.dev reaches the next line" "[[ \"\$out\" == reached ]]"

# 6. cron removal when the argus line was the only entry still counts as success
out="$(bash -c 'set -Eeuo pipefail; { { printf "x # argus-auto-update\n" | grep -v "# argus-auto-update" || true; } | cat >/dev/null; } && echo done')"
check "cron removal pipeline succeeds on an emptied crontab" "[[ \"\$out\" == done ]]"
check "uninstall.sh uses that pipeline" "grep -q '|| true; } | crontab -' '$ROOT/uninstall.sh'"

# 7. uninstall removes extras only when install.sh recorded them
check "uninstall.sh reads installed-extras" "grep -q 'installed-extras' '$ROOT/uninstall.sh' && grep -q 'note_extra' '$ROOT/install.sh'"

# 8. the root timer warns about a checkout owned by another account
check "enable_auto warns about a non-root checkout" "grep -q 'owned by another account and the timer would run' '$ROOT/update.sh'"

# 9. Docker /data belongs to the non-root user
check "Dockerfile creates /data for uid 65532" "grep -q -- '--chown=65532:65532 /out/data /data' '$ROOT/Dockerfile'"
exit $fail
