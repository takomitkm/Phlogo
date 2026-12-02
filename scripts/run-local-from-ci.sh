#!/usr/bin/env bash
# Run the Phlogo stack locally from images BUILT ON GITHUB ACTIONS, so a small local
# VM never has to compile Rust. CI exports curse/worker as `docker save` tarballs;
# this script downloads them with `gh`, loads them into podman, and starts the stack.
#
# Why: the local podman VM has only 2 GiB, which cannot compile the Rust release
# binaries. The CI runner has plenty of RAM; its final images are multi-stage
# (debian:bookworm-slim + one binary + migrations, ~100 MB each) and load fine.
#
# Usage (from repo root):
#   bash scripts/run-local-from-ci.sh <RUN_ID> up
#   bash scripts/run-local-from-ci.sh <RUN_ID> images     # download + load only
#   bash scripts/run-local-from-ci.sh <RUN_ID> down       # tear down (keeps volumes)
#   bash scripts/run-local-from-ci.sh <RUN_ID> down -v    # tear down + delete volumes
#
# Env: PHLOGO_COMPOSE_FILE (default deploy/compose.yaml),
#      PHLOGO_COMPOSE_ENV_FILE (default deploy/.env),
#      PHLOGO_COMPOSE_PROJECT (default phlogo-local).
set -euo pipefail
cd "$(dirname "$0")/.."

RUN_ID="${1:?usage: $0 <run-id> <up|images|down> [-v]}"
ACTION="${2:?usage: $0 <run-id> <up|images|down> [-v]}"
EXTRA="${3:-}"

COMPOSE_FILE="${PHLOGO_COMPOSE_FILE:-deploy/compose.yaml}"
COMPOSE_ENV_FILE="${PHLOGO_COMPOSE_ENV_FILE:-deploy/.env}"
PROJECT="${PHLOGO_COMPOSE_PROJECT:-phlogo-local}"
ARTIFACT="${PHLOGO_ARTIFACT_NAME:-phlogo-images}"
WORK_DIR="${PHLOGO_IMAGES_DIR:-.tmp/ci-images}"

die() { echo "error: $*" >&2; exit 1; }
log() { echo "[local-from-ci] $*"; }

command -v gh >/dev/null 2>&1 || die "gh CLI is required (downloads CI artifacts)"
command -v podman >/dev/null 2>&1 || die "podman is required"
# Fail fast before downloading if the VM/socket is down (avoids burning the
# artifact download quota on a run that cannot load anything).
podman info >/dev/null 2>&1 || die "podman is not reachable - try: podman machine start"
gh auth status >/dev/null 2>&1 || die "gh is not authenticated"

compose() {
  # podman-compose reads the same compose.yaml; pass project + env file explicitly.
  podman compose -f "$COMPOSE_FILE" -p "$PROJECT" --env-file "$COMPOSE_ENV_FILE" "$@"
}

download_and_load() {
  mkdir -p "$WORK_DIR"
  for svc in curse worker; do
    tar="$WORK_DIR/${svc}.tar"
    if [ -s "$tar" ]; then
      log "$svc tar already present ($(du -h "$tar" | cut -f1)); skipping download"
      continue
    fi
    missing=1
  done
  if [ "${missing:-0}" = "1" ]; then
    log "downloading artifact '$ARTIFACT' from CI run $RUN_ID"
    # gh re-downloads the whole artifact on every call; keep the tars so a failed
    # load (e.g. podman VM down) does not burn the download quota on a retry.
    gh run download "$RUN_ID" -n "$ARTIFACT" -D "$WORK_DIR"
  fi

  for svc in curse worker; do
    tar="$WORK_DIR/${svc}.tar"
    [ -s "$tar" ] || die "missing or empty $tar (wrong run id or artifact name?)"
    log "loading $svc image ($(du -h "$tar" | cut -f1))"
    podman load -i "$tar"
  done

  # Confirm the exact tags compose.yaml references are now present.
  for tag in localhost/phlogo-gnosis-curse:local localhost/phlogo-gnosis-worker:local; do
    podman image exists "$tag" || die "image $tag was not loaded"
  done
  log "images loaded OK"
}

case "$ACTION" in
  images)
    download_and_load
    ;;
  up)
    download_and_load
    [ -f "$COMPOSE_ENV_FILE" ] || die "missing $COMPOSE_ENV_FILE (copy deploy/.env.example and fill secrets)"
    log "starting stack in project '$PROJECT' (no --build: using CI images)"
    # No --build: the images are already loaded under the exact tags compose expects.
    compose up -d --wait postgres curse caddy
    compose up -d worker
    log "stack up. API on http://localhost:21380 (caddy ingress)"
    ;;
  down)
    log "tearing down project '$PROJECT' (extra: ${EXTRA:-none})"
    # shellcheck disable=SC2086
    compose down $EXTRA
    ;;
  *)
    die "unknown action '$ACTION' (want up|images|down)"
    ;;
esac
