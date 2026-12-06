#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

VERSION=${VERSION:-$(sed -n 's/.*var version = "\(.*\)"/\1/p' cmd/portdx/main.go)}
if [[ -z "${VERSION}" ]]; then
  echo "could not determine version" >&2
  exit 1
fi

DIST="$ROOT/dist"
OUT="$DIST/portdx-${VERSION}-source.tar.gz"
STAGE=$(mktemp -d "${TMPDIR:-/tmp}/portdx-source.XXXXXX")
trap 'rm -rf "$STAGE"' EXIT

mkdir -p "$STAGE/portdx-${VERSION}" "$DIST"
rsync -a \
  --exclude='.git/' \
  --exclude='dist/' \
  --exclude='/portdx' \
  --exclude='.DS_Store' \
  "$ROOT/" "$STAGE/portdx-${VERSION}/"

if command -v gtar >/dev/null 2>&1; then
  gtar --sort=name --mtime="UTC $(date -u +%Y-%m-%d)" \
    --owner=0 --group=0 --numeric-owner \
    -C "$STAGE" -cf - "portdx-${VERSION}" | gzip -9n > "$OUT"
else
  tar -C "$STAGE" -cf - "portdx-${VERSION}" | gzip -9n > "$OUT"
fi

echo "$OUT"
if command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "$OUT"
else
  sha256sum "$OUT"
fi
