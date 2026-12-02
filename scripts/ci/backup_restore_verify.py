#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""CI-only verifier for TASK CARD 08: backup -> isolated restore acceptance.

Subcommands:
  seed         create a node-bearing source, a subscription token and a real FetchJob
  snapshot     record the source project's containers + all compose volumes
  compare      fail unless two snapshots describe the same containers/volumes
  assert-queue prove the pre-seeded apalis job is readable in the restored jobs DB
  assert-sub   prove /sub with the pre-seeded token returns the seeded node
  redact       stdin -> stdout filter for failure logs

Standard library only. Every external action is a fixed argv list (no shell quoting).
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from typing import Any, Callable

REPO_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
COMPOSE_FILE = "deploy/compose.yaml"
NODE_SERVER = "ci-backup.example"
CURL_IMAGE = "curlimages/curl:8.11.1"
UUID_RE = re.compile(r"^[0-9a-fA-F-]{36}$")

DSN_RE = re.compile(r"postgres(?:ql)?://[^\s/@]+:[^\s/@]+@")
JWT_RE = re.compile(r"\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b")
BEARER_RE = re.compile(r"(?i)(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}")
KV_RE = re.compile(
    r"(?i)\b(PASSWORD|PASSWD|SECRET|TOKEN|APIKEY|API_KEY|PAYLOAD_KEY|PEPPER)\b"
    r"\s*[:=]\s*([^\s,;}\]]+)"
)


class VerifyError(Exception):
    """A failed acceptance assertion."""


def safe(text: Any, secrets: set[str]) -> str:
    out = DSN_RE.sub("postgres://[REDACTED]@", str(text))
    out = JWT_RE.sub("[REDACTED-JWT]", out)
    out = BEARER_RE.sub(r"\1[REDACTED]", out)
    out = KV_RE.sub(r"\1=[REDACTED]", out)
    for secret in sorted(secrets, key=len, reverse=True):
        if secret:
            out = out.replace(secret, "[REDACTED]")
    return out


def load_secrets(path: str) -> set[str]:
    if not path or not os.path.isfile(path):
        return set()
    with open(path, encoding="utf-8") as handle:
        return {line.strip() for line in handle if len(line.strip()) >= 6}


def add_secret(path: str, value: str) -> None:
    if not path or len(value) < 6:
        return
    with open(path, "a", encoding="utf-8") as handle:
        handle.write(value + "\n")
        handle.flush()


def write_json(path: str, payload: dict[str, Any]) -> None:
    tmp = path + ".tmp"
    with open(tmp, "w", encoding="utf-8") as handle:
        json.dump(payload, handle, sort_keys=True)
        handle.write("\n")
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)


def read_json(path: str) -> dict[str, Any]:
    with open(path, encoding="utf-8") as handle:
        return json.loads(handle.read())


def run(argv: list[str], timeout: int = 120) -> subprocess.CompletedProcess[str]:
    try:
        return subprocess.run(
            argv, cwd=REPO_ROOT, capture_output=True, text=True, timeout=timeout, check=False
        )
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise VerifyError(f"cannot execute {argv[0]}: {exc}") from exc


def compose_argv(project: str, *args: str) -> list[str]:
    return ["docker", "compose", "-f", COMPOSE_FILE, "-p", project, *args]


def compose_psql(project: str, db: str, sql: str) -> str:
    result = run(
        compose_argv(project, "exec", "-T", "postgres", "psql", "-U", "phlogo", "-d", db, "-tAc", sql)
    )
    if result.returncode != 0:
        raise VerifyError(f"psql on {db} failed: {safe(result.stderr, set())}")
    return result.stdout.strip()


def http_request(
    method: str, url: str, token: str | None = None, body: dict[str, Any] | None = None
) -> tuple[int, str]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"accept": "application/json"}
    if data is not None:
        headers["content-type"] = "application/json"
    if token:
        headers["authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            return resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read().decode("utf-8", "replace")


def json_body(text: str, label: str) -> Any:
    try:
        return json.loads(text)
    except ValueError as exc:
        raise VerifyError(f"{label}: non-JSON body: {text[:200]}") from exc


class Staged:
    """Bounded stage tracker; writes the current stage for failure diagnostics."""

    def __init__(self, stage_file: str, secrets: set[str], poll_seconds: int) -> None:
        self.stage_file = stage_file
        self.secrets = secrets
        self.poll_seconds = poll_seconds

    def set(self, name: str) -> None:
        if self.stage_file:
            with open(self.stage_file, "w", encoding="utf-8") as handle:
                handle.write(name + "\n")
        print(f"STAGE: {name}", flush=True)

    def expect(self, got: int, want: int, what: str, body: str) -> None:
        if got != want:
            raise VerifyError(f"{what}: HTTP {got} (want {want}): {safe(body, self.secrets)[:400]}")

    def poll(self, stage: str, what: str, check: Callable[[], tuple[Any, str]]) -> Any:
        self.set(stage)
        deadline = time.monotonic() + self.poll_seconds
        last = ""
        while time.monotonic() < deadline:
            found, last = check()
            if found is not None:
                return found
            time.sleep(1)
        raise VerifyError(
            f"{what} not observed within {self.poll_seconds}s; last={safe(last, self.secrets)[:400]}"
        )


def cmd_seed(args: argparse.Namespace) -> int:
    secrets = load_secrets(args.secrets_file)
    s = Staged(args.stage_file, secrets, args.poll_seconds)
    suffix = uuid.uuid4().hex[:12]

    s.set("login")
    status, body = http_request(
        "POST", args.base_url + "/api/v1/auth/login", None,
        {"username": "ci-backup", "password": args.admin_password},
    )
    s.expect(status, 200, "login", body)
    token = str(json_body(body, "login").get("token") or "")
    if not token:
        raise VerifyError("login returned no token")
    add_secret(args.secrets_file, args.admin_password)
    add_secret(args.secrets_file, token)
    secrets.add(token)

    s.set("create-inline-source")
    content = f"trojan://pw@{NODE_SERVER}:443#CI-BACKUP\n# backup-card08 {suffix}\n"
    status, body = http_request(
        "POST", args.base_url + "/api/v1/sources", token,
        {
            "type": "content",
            "identifier": "backup-card08",
            "info": "backup-card08",
            "content": content,
        },
    )
    s.expect(status, 201, "create inline source", body)
    source_id = str(json_body(body, "create source").get("id") or "")
    if not UUID_RE.fullmatch(source_id):
        raise VerifyError(f"create source returned bad id: {safe(source_id, secrets)}")

    s.set("trigger-fetch")
    status, body = http_request("POST", args.base_url + "/api/v1/fetch/trigger", token)
    s.expect(status, 200, "trigger fetch", body)
    if int(json_body(body, "fetch trigger").get("enqueued") or 0) < 1:
        raise VerifyError(f"fetch trigger enqueued nothing: {safe(body, secrets)[:300]}")

    def fetch_done() -> tuple[Any, str]:
        url = args.base_url + f"/api/v1/logs/fetch?source_id={source_id}&limit=20"
        status_now, body_now = http_request("GET", url, token)
        if status_now != 200:
            return None, f"HTTP {status_now}: {body_now}"
        rows = json_body(body_now, "logs/fetch")
        for row in rows:
            if row.get("status") == "failed":
                raise VerifyError(f"fetch run failed: {safe(json.dumps(row), secrets)[:300]}")
            if row.get("status") == "finished" and int(row.get("node_count") or 0) >= 1:
                return row, json.dumps(row)
        return None, f"rows={json.dumps(rows)[:300]}"

    fetch_row = s.poll("wait-fetch", "finished fetch run", fetch_done)
    print(f"FETCH: {safe(json.dumps(fetch_row), secrets)[:300]}", flush=True)

    def nodes_ready() -> tuple[Any, str]:
        status_now, body_now = http_request("GET", args.base_url + "/api/v1/nodes", token)
        if status_now != 200:
            return None, f"HTTP {status_now}: {body_now}"
        rows = json_body(body_now, "nodes")
        for row in rows:
            if str(row.get("server")) == NODE_SERVER:
                return row, json.dumps(row)
        return None, f"rows={json.dumps(rows)[:300]}"

    node = s.poll("wait-nodes", "seeded node", nodes_ready)
    print(f"NODE: {safe(json.dumps(node), secrets)[:300]}", flush=True)

    s.set("create-subscription")
    status, body = http_request(
        "POST", args.base_url + "/api/v1/subscriptions", token,
        {
            "name": f"backup-card08-{suffix}",
            "health": "",
            "filter_ast": {"operator": "and", "conditions": []},
            "enabled": True,
        },
    )
    s.expect(status, 201, "create subscription", body)
    profile_id = str(json_body(body, "profile").get("id") or "")
    if not UUID_RE.fullmatch(profile_id):
        raise VerifyError(f"create subscription returned bad id: {safe(profile_id, secrets)}")

    s.set("issue-token")
    url = args.base_url + f"/api/v1/subscriptions/{profile_id}/tokens"
    status, body = http_request("POST", url, token)
    s.expect(status, 201, "issue subscription token", body)
    sub_token = str(json_body(body, "token").get("token") or "")
    if not sub_token:
        raise VerifyError("issue token returned no token")
    add_secret(args.secrets_file, sub_token)
    secrets.add(sub_token)

    s.set("source-queue-artifact")
    sql = (
        "SELECT id || '|' || job_type || '|' || status "
        f"FROM apalis.jobs WHERE job::text LIKE '%{source_id}%' LIMIT 1"
    )
    queue_row = compose_psql(args.source_project, "phlogo_jobs", sql)
    if not queue_row:
        raise VerifyError("no apalis job for the seeded source in the source queue DB")
    print(f"QUEUE-SOURCE: {safe(queue_row, secrets)[:200]}", flush=True)

    write_json(
        args.state_file,
        {"source_id": source_id, "server": NODE_SERVER, "token": sub_token, "suffix": suffix},
    )
    s.set("done")
    print("SEED: PASS (queue artifact + node + pre-seeded token)", flush=True)
    return 0


def cmd_snapshot(args: argparse.Namespace) -> int:
    result = run(compose_argv(args.project, "ps", "--format", "json"))
    if result.returncode != 0:
        raise VerifyError(f"docker compose ps failed: {safe(result.stderr, set())}")
    raw = result.stdout.strip()
    rows: list[dict[str, Any]] = []
    if raw.startswith("["):
        rows = json.loads(raw)
    elif raw:
        rows = [json.loads(line) for line in raw.splitlines() if line.strip()]
    containers = [
        {
            "ID": str(row.get("ID", "")),
            "Name": str(row.get("Name", "")),
            "Service": str(row.get("Service", "")),
            "State": str(row.get("State", "")),
        }
        for row in rows
    ]
    containers.sort(key=lambda row: (row["Service"], row["Name"], row["ID"]))
    volume_result = run(["docker", "volume", "ls", "--format", "{{.Name}}"])
    volumes = sorted(
        line.strip() for line in volume_result.stdout.splitlines() if line.strip()
    )
    write_json(args.output, {"containers": containers, "volumes": volumes})
    print(
        f"SNAPSHOT: {len(containers)} containers, {len(volumes)} volumes -> {args.output}",
        flush=True,
    )
    return 0


def cmd_compare(args: argparse.Namespace) -> int:
    before = read_json(args.before)
    after = read_json(args.after)
    if before == after:
        print("SNAPSHOT: source containers and volumes unchanged", flush=True)
        return 0
    for key in sorted(set(before) | set(after)):
        if before.get(key) != after.get(key):
            print(f"SNAPSHOT DIFF: {key} changed", flush=True)
    raise VerifyError("source containers or volumes changed during negative restore attempts")


def cmd_assert_queue(args: argparse.Namespace) -> int:
    source_id = str(read_json(args.state_file)["source_id"])
    if not UUID_RE.fullmatch(source_id):
        raise VerifyError(f"bad source_id in state: {source_id}")
    sql = (
        "SELECT id || '|' || job_type || '|' || status || '|' || (job->>'source_id') "
        f"FROM apalis.jobs WHERE job::text LIKE '%{source_id}%' LIMIT 5"
    )
    text = compose_psql(args.project, "phlogo_jobs", sql)
    rows = [line.strip() for line in text.splitlines() if line.strip()]
    if not any(source_id in row for row in rows):
        raise VerifyError("restored apalis.jobs has no job for the pre-seeded source id")
    print(f"QUEUE-PROOF: {rows[0][:160]}", flush=True)
    return 0


def cmd_assert_sub(args: argparse.Namespace) -> int:
    state = read_json(args.state_file)
    token = str(state["token"])
    node = str(state["server"])
    secrets = load_secrets(args.secrets_file) | {token}
    # curse requires a PROXY v1 header (EXPECT_PROXY=1) and publishes no host port.
    # --haproxy-protocol makes curl send that header on the isolated compose network.
    argv = [
        "docker", "run", "--rm", "--network", f"{args.project}_default", CURL_IMAGE,
        "--haproxy-protocol", "--max-time", "20", "-fsS",
        f"http://curse:8080/sub/{token}.yaml",
    ]
    result = run(argv, timeout=120)
    if result.returncode != 0:
        raise VerifyError(f"in-network /sub download failed: {safe(result.stderr, secrets)[:400]}")
    body = result.stdout
    if node not in body:
        raise VerifyError(f"/sub body ({len(body)} bytes) lacks the seeded node {node}")
    print(f"SUB-PROOF: HTTP 200, {len(body)} bytes, node {node} present", flush=True)
    return 0


def cmd_redact(args: argparse.Namespace) -> int:
    secrets = load_secrets(args.secrets_file)
    for line in sys.stdin:
        sys.stdout.write(safe(line.rstrip("\n"), secrets) + "\n")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    subs = parser.add_subparsers(dest="command", required=True)

    seed = subs.add_parser("seed", help="seed source stack through the real API")
    seed.add_argument("--base-url", required=True)
    seed.add_argument("--admin-password", required=True)
    seed.add_argument("--source-project", required=True)
    seed.add_argument("--state-file", required=True)
    seed.add_argument("--secrets-file", required=True)
    seed.add_argument("--stage-file", required=True)
    seed.add_argument("--poll-seconds", type=int, default=180)
    seed.set_defaults(func=cmd_seed)

    snap = subs.add_parser("snapshot", help="snapshot containers and volumes")
    snap.add_argument("--project", required=True)
    snap.add_argument("--output", required=True)
    snap.set_defaults(func=cmd_snapshot)

    cmp = subs.add_parser("compare", help="compare two snapshots")
    cmp.add_argument("--before", required=True)
    cmp.add_argument("--after", required=True)
    cmp.set_defaults(func=cmd_compare)

    queue = subs.add_parser("assert-queue", help="prove the restored queue job is readable")
    queue.add_argument("--project", required=True)
    queue.add_argument("--state-file", required=True)
    queue.set_defaults(func=cmd_assert_queue)

    sub = subs.add_parser("assert-sub", help="prove the restored /sub contains the node")
    sub.add_argument("--project", required=True)
    sub.add_argument("--state-file", required=True)
    sub.add_argument("--secrets-file", required=True)
    sub.set_defaults(func=cmd_assert_sub)

    red = subs.add_parser("redact", help="scrub secrets from stdin")
    red.add_argument("--secrets-file", default=None)
    red.set_defaults(func=cmd_redact)
    return parser


def main() -> int:
    args = build_parser().parse_args()
    try:
        return args.func(args)
    except VerifyError as exc:
        secrets = load_secrets(getattr(args, "secrets_file", ""))
        print("FAILURE: " + safe(str(exc), secrets), flush=True)
        return 1


if __name__ == "__main__":
    sys.exit(main())
