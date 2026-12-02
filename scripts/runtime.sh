#!/usr/bin/env bash
# Container-runtime detection shared by backup/restore/ops scripts (p7-01, podman-first).
# Resolution order: PHLOGO_CONTAINER_RUNTIME override (podman|docker) -> podman compose ->
# podman-compose -> docker compose. The override exists because CI runners may have a
# `podman` CLI installed without a running podman daemon; `podman compose version` can
# still succeed there while every real command fails on a missing podman.sock.
# Usage: source this file, then call `runtime_cmd` (prints the command words) and
# `runtime_compose <args...>` to run a compose subcommand.

runtime_cmd() {
  case "${PHLOGO_CONTAINER_RUNTIME:-}" in
    podman)
      COMPOSE=(podman compose)
      printf '%s\n' "${COMPOSE[@]}"
      return 0
      ;;
    docker)
      COMPOSE=(docker compose)
      printf '%s\n' "${COMPOSE[@]}"
      return 0
      ;;
    '') ;;
    *) echo "error: PHLOGO_CONTAINER_RUNTIME must be 'podman' or 'docker', got '${PHLOGO_CONTAINER_RUNTIME}'" >&2; return 1 ;;
  esac
  if command -v podman >/dev/null 2>&1; then
    if podman compose version >/dev/null 2>&1; then
      COMPOSE=(podman compose)
    elif command -v podman-compose >/dev/null 2>&1; then
      COMPOSE=(podman-compose)
    elif command -v docker >/dev/null 2>&1; then
      COMPOSE=(docker compose)
    else
      echo "error: podman present but neither 'podman compose' nor podman-compose is available" >&2
      return 1
    fi
  elif command -v docker >/dev/null 2>&1; then
    COMPOSE=(docker compose)
  else
    echo "error: no container runtime found (want podman, fallback docker)" >&2
    return 1
  fi
  printf '%s\n' "${COMPOSE[@]}"
}

runtime_compose() {
  local -a COMPOSE
  COMPOSE=($(runtime_cmd)) || return 1
  "${COMPOSE[@]}" "$@"
}
