#!/usr/bin/env bash
# p7-01 backup: TWO custom-format archives, one per database.
#   phlogo       -> business tables (sources/nodes/check_runs/...)
#   phlogo_jobs  -> Apalis queue tables
# Podman-first (scripts/runtime.sh), docker as fallback.
# See deploy/README.md for how these two independent dumps are made usable together.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=runtime.sh
source "$(dirname "$0")/runtime.sh"

OUT="${1:-./backups/phlogo-$(date +%Y%m%d-%H%M%S)}"
COMPOSE_FILE="${PHLOGO_COMPOSE_FILE:-deploy/compose.yaml}"
COMPOSE_PROJECT="${PHLOGO_COMPOSE_PROJECT:-phlogo}"
COMPOSE_ENV_FILE="${PHLOGO_COMPOSE_ENV_FILE:-}"
PAUSE_WRITERS="${PHLOGO_BACKUP_PAUSE:-1}"
PAUSE_SERVICES="${PHLOGO_BACKUP_STOP_SERVICES:-curse worker}"

MAIN_DUMP="phlogo.dump"
JOBS_DUMP="phlogo_jobs.dump"
MANIFEST="manifest.txt"

die() { echo "error: $*" >&2; exit 1; }
log() { echo "$*"; }

compose() {
  local -a args=(-f "$COMPOSE_FILE" -p "$COMPOSE_PROJECT")
  if [[ -n "$COMPOSE_ENV_FILE" ]]; then
    args+=(--env-file "$COMPOSE_ENV_FILE")
  fi
  runtime_compose "${args[@]}" "$@"
}

sha256_file() {
  # No pipeline inside a command substitution: a child would inherit the caller's stdin.
  local out
  if command -v sha256sum >/dev/null 2>&1; then
    out=$(sha256sum "$1") || return 1
    printf '%s' "${out%% *}"
    return 0
  elif command -v shasum >/dev/null 2>&1; then
    out=$(shasum -a 256 "$1") || return 1
    printf '%s' "${out%% *}"
    return 0
  elif command -v openssl >/dev/null 2>&1; then
    out=$(openssl dgst -sha256 "$1") || return 1
    printf '%s' "${out##*= }"
    return 0
  fi
  return 1
}

require_pgdump_archive() {
  local f="$1" magic
  [[ -s "$f" ]] || die "empty archive: $f"
  magic=$(head -c 5 "$f" </dev/null || true)
  [[ "$magic" == "PGDMP" ]] || die "not a pg_dump custom-format archive: $f"
}

# Print the services of the source project that are currently running.
# DETECT_OK=0 means the runtime could not answer (unsupported filter, no project, ...).
# NOTE: the result is passed via a global, not via stdout, because a command
# substitution would run this in a subshell and lose the DETECT_OK flag.
#
# `compose ps` filter support differs between docker compose and podman-compose, so the
# filtered form is only an optimisation; the pause itself does not depend on it.
DETECT_OK=0
RUNNING_SERVICES=""
detect_running_services() {
  DETECT_OK=0
  RUNNING_SERVICES=""
  local out
  if out=$(compose ps --services --filter status=running 2>/dev/null); then
    DETECT_OK=1
  else
    return 0
  fi
  RUNNING_SERVICES="$out"
  return 0
}

# True when the service still has a running container. Returns 1 when the runtime
# cannot answer (unknown state) so the caller can distinguish "running" from "unknown".
service_is_running() {
  local svc="$1" out
  detect_running_services
  [[ "$DETECT_OK" -eq 1 ]] || return 1
  out="$RUNNING_SERVICES"
  printf '%s\n' "$out" | grep -qx -- "$svc"
}

in_list() {
  local needle="$1" item
  shift
  for item in "$@"; do
    [[ "$item" == "$needle" ]] && return 0
  done
  return 1
}

[[ ! -e "$OUT" ]] || die "output already exists: $OUT (refusing to overwrite)"
mkdir -p "$(dirname "$OUT")"

STAGE="${OUT}.partial.$$"
WRITERS_TO_RESTART=""
WRITES_PAUSED_DESC="no"
PUBLISHED=0

cleanup() {
  local rc=$?
  if [[ "$PUBLISHED" -ne 1 && -d "$STAGE" ]]; then
    rm -rf "$STAGE"
  fi
  if [[ -n "$WRITERS_TO_RESTART" ]]; then
    for svc in $WRITERS_TO_RESTART; do
      # shellcheck disable=SC2086
      compose start "$svc" >/dev/null 2>&1 || \
        echo "warning: failed to restart writer '$svc'" >&2
    done
  fi
  return "$rc"
}
trap cleanup EXIT

rm -rf "$STAGE"
mkdir -p "$STAGE"

if [[ "$PAUSE_WRITERS" == "1" ]]; then
  detect_running_services
  running_all="$RUNNING_SERVICES"
  if [[ "$DETECT_OK" -ne 1 ]]; then
    # The runtime cannot report service state. Do not abort: still try to stop the
    # writers (stopping an already-stopped service is a no-op) and record that the
    # state was unknown, so the manifest does not claim a clean pause.
    WRITES_PAUSED_DESC="unknown-detected"
    log "warning: cannot query running services; stopping $PAUSE_SERVICES anyway" >&2
    writers="$PAUSE_SERVICES"
  else
    writers=""
    for svc in $running_all; do
      [[ -z "$svc" ]] && continue
      if in_list "$svc" $PAUSE_SERVICES; then
        writers="$writers $svc"
      fi
    done
    if [[ -z "$writers" ]]; then
      WRITES_PAUSED_DESC="none-detected"
    fi
  fi
  if [[ -n "$writers" ]]; then
    for svc in $writers; do
      # Record before stopping, so the EXIT trap restarts it even if the stop fails.
      WRITERS_TO_RESTART="$WRITERS_TO_RESTART $svc"
      # A failing `stop` is not fatal on its own: runtimes differ in how they report
      # "service has no container". The fail-closed check below decides whether the
      # writer is really still running.
      if ! compose stop "$svc" >/dev/null 2>&1; then
        log "warning: 'compose stop $svc' failed; verifying the service is down" >&2
      fi
    done
    # Fail closed when we CAN tell: a writer that is still running invalidates the
    # snapshot pair, so abort instead of publishing inconsistent archives.
    for svc in $writers; do
      if service_is_running "$svc"; then
        die "writer service '$svc' is still running after stop; aborting backup"
      fi
    done
    if [[ "$WRITES_PAUSED_DESC" != "unknown-detected" ]]; then
      WRITES_PAUSED_DESC=$(printf '%s\n' $writers | tr '\n' ',' | sed 's/,$//')
    fi
  fi
else
  WRITES_PAUSED_DESC="no"
fi

log "dumping phlogo + phlogo_jobs from compose project '$COMPOSE_PROJECT' (writes paused: $WRITES_PAUSED_DESC)"

# Both archives must succeed before anything is published at OUT.
compose exec -T postgres pg_dump -U phlogo -d phlogo -Fc > "$STAGE/$MAIN_DUMP.tmp"
mv "$STAGE/$MAIN_DUMP.tmp" "$STAGE/$MAIN_DUMP"
require_pgdump_archive "$STAGE/$MAIN_DUMP"

compose exec -T postgres pg_dump -U phlogo -d phlogo_jobs -Fc > "$STAGE/$JOBS_DUMP.tmp"
mv "$STAGE/$JOBS_DUMP.tmp" "$STAGE/$JOBS_DUMP"
require_pgdump_archive "$STAGE/$JOBS_DUMP"

size_main=$(wc -c < "$STAGE/$MAIN_DUMP" | tr -d '[:space:]')
hash_main=$(sha256_file "$STAGE/$MAIN_DUMP") || die "need sha256sum/shasum/openssl for manifest"
size_jobs=$(wc -c < "$STAGE/$JOBS_DUMP" | tr -d '[:space:]')
hash_jobs=$(sha256_file "$STAGE/$JOBS_DUMP") || die "need sha256sum/shasum/openssl for manifest"

{
  printf '# phlogo-backup v1\n'
  printf 'created_at=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  printf 'source_project=%s\n' "$COMPOSE_PROJECT"
  printf 'writes_paused=%s\n' "$WRITES_PAUSED_DESC"
  printf '%s %s %s\n' "$MAIN_DUMP" "$size_main" "$hash_main"
  printf '%s %s %s\n' "$JOBS_DUMP" "$size_jobs" "$hash_jobs"
} > "$STAGE/$MANIFEST"

# Publish atomically only now: both archives exist and passed validation.
mv "$STAGE" "$OUT"
PUBLISHED=1
log "backup written: $OUT"
log "archives: $MAIN_DUMP + $JOBS_DUMP (restore: bash scripts/restore.sh $OUT)"
