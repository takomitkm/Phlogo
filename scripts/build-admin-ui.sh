#!/usr/bin/env bash
# Build the admin UI and publish it to deploy/web-dist (what Caddy serves).
# Self-contained project (no Vben monorepo): Vue3 + Element Plus, pinned in
# pnpm-lock.yaml. CI calls the same commands via the web-build job.
#
# Usage: bash scripts/build-admin-ui.sh [--dist-only]
#   --dist-only: reuse web/vben-admin/dist, skip install/build (CI reuses artifact)
set -euo pipefail
cd "$(dirname "$0")/.."

UI_DIR="web/vben-admin"
DIST="deploy/web-dist"

if [ "${1:-}" != "--dist-only" ]; then
  command -v pnpm >/dev/null 2>&1 || { echo "pnpm is required"; exit 1; }
  echo "[admin-ui] pnpm install --frozen-lockfile"
  pnpm --dir "$UI_DIR" install --frozen-lockfile
  echo "[admin-ui] typecheck"
  pnpm --dir "$UI_DIR" typecheck
  echo "[admin-ui] build"
  pnpm --dir "$UI_DIR" build
fi

mkdir -p "$DIST"
rm -rf "$DIST/assets"
cp -r "$UI_DIR/dist/." "$DIST/"
echo "[admin-ui] published to $DIST"
ls "$DIST"