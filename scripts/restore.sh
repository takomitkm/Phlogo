#!/usr/bin/env bash
# p7-01 restore: validate FIRST, then restore into a SEPARATE Compose project with
# SEPARATE volumes. The running instance is never stopped, deleted or switched by default.
# Podman-first (scripts/runtime.sh), docker as fallback.
#
# 1) host-side validation (manifest / both archives / size / sha256 / PGDMP magic)
#    happens before ANY compose call, so a bad backup cannot touch existing volumes.
# 2) the isolated project uses its own named volume (<project>_pgdata).
# 3) pg_restore -l re-checks readability inside the isolated project BEFORE data is written.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=runtime.sh
source "$(dirname "$0")/runtime.sh"

IN="${1:?usage: restore.sh <backup-dir>}"
COMPOSE_FILE="${PHLOGO_COMPOSE_FILE:-deploy/compose.yaml}"
SOURCE_PROJECT="${PHLOGO_COMPOSE_PROJECT:-phlogo}"
TARGET_PROJECT="${PHLOGO_RESTORE_PROJECT:-phlogo_restore_$(date +%Y%m%d-%H%M%S)_$$}"
COMPOSE_ENV_FILE="${PHLOGO_COMPOSE_ENV_FILE:-}"
RESTORE_SERVICES="${PHLOGO_RESTORE_SERVICES:-postgres}"

MAIN_DUMP="phlogo.dump"
JOBS_DUMP="phlogo_jobs.dump"
MANIFEST="manifest.txt"
FORMAT_LINE="# phlogo-backup v1"

die() { echo "error: $*" >&2; exit 1; }
log() { echo "$*"; }

target_compose() {
  local -a args=(-f "$COMPOSE_FILE" -p "$TARGET_PROJECT")
  if [[ -n "$COMPOSE_ENV_FILE" ]]; then
    args+=(--env-file "$COMPOSE_ENV_FILE")
  fi
  runtime_compose "${args[@]}" "$@"
}

sha256_file() {
  # No pipeline inside a command substitution: a child would inherit (and swallow) the
  # caller's stdin, which breaks callers that read from stdin.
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

# Read the manifest into an array first: no child process can steal the loop's stdin.
read_manifest() {
  local manifest="$1"
  MANIFEST_LINES=()
  local line
  while IFS= read -r line || [[ -n "$line" ]]; do
    MANIFEST_LINES+=("$line")
  done < "$manifest"
}

validate_archive() {
  local dir="$1"
  local manifest="$dir/$MANIFEST"
  local line idx=0 f declared_size declared_hash path actual_size actual_hash magic
  local -a expected=("$MAIN_DUMP" "$JOBS_DUMP")

  [[ -d "$dir" ]] || die "not a directory: $dir"
  [[ -f "$manifest" ]] || die "missing $MANIFEST in $dir"
  read_manifest "$manifest"
  [[ "${#MANIFEST_LINES[@]}" -gt 0 ]] || die "empty manifest: $manifest"
  line="${MANIFEST_LINES[0]}"
  [[ "$line" == "$FORMAT_LINE" ]] || die "unrecognized backup format (expected '$FORMAT_LINE'): $manifest"

  for line in "${MANIFEST_LINES[@]}"; do
    f=""; declared_size=""; declared_hash=""
    read -r f declared_size declared_hash <<< "$line"
    [[ -z "$f" || "$f" == \#* || "$f" == *=* ]] && continue
    [[ "$idx" -lt 2 ]] || die "manifest lists more than two archives"
    [[ "$f" == "${expected[$idx]}" ]] || die "manifest entry $idx is '$f', expected '${expected[$idx]}'"
    [[ "$declared_size" =~ ^[0-9]+$ ]] || die "bad size in manifest for $f: '$declared_size'"
    [[ "$declared_hash" =~ ^[0-9a-f]{64}$ ]] || die "bad sha256 in manifest for $f: '$declared_hash'"
    path="$dir/$f"
    [[ -f "$path" ]] || die "missing archive: $path"
    actual_size=$(wc -c < "$path" | tr -d '[:space:]')
    [[ "$actual_size" == "$declared_size" ]] || die "size mismatch for $f (truncated/wrong?): $actual_size != $declared_size"
    actual_hash=$(sha256_file "$path") || die "need sha256sum/shasum/openssl to validate archives"
    [[ "$actual_hash" == "$declared_hash" ]] || die "checksum mismatch for $f (wrong archive?)"
    magic=$(head -c 5 "$path" </dev/null || true)
    [[ "$magic" == "PGDMP" ]] || die "not a pg_dump custom-format archive: $f"
    idx=$((idx + 1))
  done
  [[ "$idx" -eq 2 ]] || die "manifest must list exactly two archives, found $idx"
  log "backup validation OK: $dir ($MAIN_DUMP + $JOBS_DUMP)"
}

# Step 1: pure host-side validation. No compose command has run yet.
validate_archive "$IN"
[[ "$TARGET_PROJECT" != "$SOURCE_PROJECT" ]] || die "restore project must differ from source project ($SOURCE_PROJECT)"

if [[ " $RESTORE_SERVICES " == *" caddy "* ]]; then
  log "warning: caddy publishes host port 21380; stop the source caddy first or supply a port override"
fi

TARGET_UP=0
cleanup() {
  local rc=$?
  if [[ "$rc" -ne 0 && "$TARGET_UP" -eq 1 ]]; then
    # Containers of the ISOLATED project only. Volumes are never removed automatically,
    # so no data can be destroyed by a failed run.
    target_compose down >/dev/null 2>&1 || true
    log "removed containers of failed isolated project '$TARGET_PROJECT' (its volume was kept)" >&2
    log "remove it fully with: podman compose -f deploy/compose.yaml -p '$TARGET_PROJECT' down -v" >&2
  fi
  return "$rc"
}
trap cleanup EXIT

# Step 2: a DIFFERENT compose project => a different named volume, source untouched.
# Refuse to restore into a project that already has containers unless explicitly allowed:
# this blocks an accidental target that is actually the live instance.
existing=$(target_compose ps -q 2>/dev/null | tr -d '[:space:]' || true)
if [[ -n "$existing" && "${PHLOGO_RESTORE_REUSE:-0}" != "1" ]]; then
  die "target project '$TARGET_PROJECT' already has containers; set PHLOGO_RESTORE_REUSE=1 to restore into it"
fi

log "starting isolated compose project '$TARGET_PROJECT' (source '$SOURCE_PROJECT' untouched)"
TARGET_UP=1
# shellcheck disable=SC2086
target_compose up -d $RESTORE_SERVICES

READY=0
for ((attempt = 0; attempt < 60; attempt++)); do
  if target_compose exec -T postgres pg_isready -U phlogo -d phlogo >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 1
done
[[ "$READY" -eq 1 ]] || die "postgres in isolated project '$TARGET_PROJECT' did not become ready"

# Step 3: full archive readability check, still before writing any data.
target_compose exec -T postgres pg_restore -l < "$IN/$MAIN_DUMP" >/dev/null || die "unreadable archive: $MAIN_DUMP"
target_compose exec -T postgres pg_restore -l < "$IN/$JOBS_DUMP" >/dev/null || die "unreadable archive: $JOBS_DUMP"

# Step 4: restore BOTH databases in the isolated project only.
target_compose exec -T postgres pg_restore -U phlogo -d phlogo --clean --if-exists --exit-on-error < "$IN/$MAIN_DUMP"
target_compose exec -T postgres pg_restore -U phlogo -d phlogo_jobs --clean --if-exists --exit-on-error < "$IN/$JOBS_DUMP"

for db in phlogo phlogo_jobs; do
  target_compose exec -T postgres psql -U phlogo -d "$db" -tAc 'SELECT 1' >/dev/null || die "restore verification failed for $db"
done

log "restore complete in isolated project '$TARGET_PROJECT' (volumes: ${TARGET_PROJECT}_pgdata)"
log "source project '$SOURCE_PROJECT' was NOT stopped, deleted or switched"
log "---- sanity counts (NOT the integration proof) ----"
target_compose exec -T postgres psql -U phlogo -d phlogo -tAc \
  "SELECT 'sources',count(*) FROM sources UNION ALL
   SELECT 'nodes',count(*) FROM nodes UNION ALL
   SELECT 'node_sources',count(*) FROM node_sources UNION ALL
   SELECT 'check_runs',count(*) FROM check_runs;" || log "(business count query failed)"
target_compose exec -T postgres psql -U phlogo -d phlogo_jobs -tAc \
  "SELECT 'queue_jobs',count(*) FROM apalis.jobs;" || log "(queue count query failed)"
log "---- required proof (see deploy/README.md / CI): read a pre-seeded QUEUE job AND download a"
log "     node-bearing subscription with the ORIGINAL PAYLOAD_KEY and a pre-seeded token ----"
log "explicit teardown when done: podman compose -f deploy/compose.yaml -p '$TARGET_PROJECT' down -v"
