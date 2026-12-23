#!/usr/bin/env bash
# Build argus twice, in two different directories, with the release flags, and fail if the bytes differ.
# A difference means something (a date, a path, a VCS stamp) leaks into the binary and a release cannot be re-checked.
set -euo pipefail
src="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
sha="${GITHUB_SHA:-$(git -C "$src" rev-parse HEAD 2>/dev/null || echo 0000000)}"
build() { # $1 = output file, $2 = a different working directory for each build
  mkdir -p "$2" && cp -r "$src/." "$2/" && (cd "$2" && CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid= -X github.com/sudosoc/argus/internal/engine.Commit=${sha:0:7}" -o "$1" ./cmd/argus)
}
build "$tmp/a" "$tmp/work-one"
build "$tmp/b" "$tmp/work-two"
a="$(sha256sum "$tmp/a" | cut -d' ' -f1)"; b="$(sha256sum "$tmp/b" | cut -d' ' -f1)"
echo "build 1: $a"; echo "build 2: $b"
[[ "$a" == "$b" ]] && echo "reproducible" || { echo "NOT reproducible"; exit 1; }
