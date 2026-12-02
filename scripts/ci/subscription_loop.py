#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""CI-only helper for the real subscription-loop scenario (TASK CARD 05).

Subcommands:
  mock-checker  Stand-in for the ONLY external peer we may not pull in CI:
                a local WebSocket liveness checker speaking the MiaoSpeed wire
                shape used by crates/checker-miaospeed (Result.Results with
                ProxyInfo.Name / InvokeDuration -1 means dead).
  run           Drive the real API / worker / PostgreSQL / Apalis stack through
                create-inline-source -> fetch -> check -> subscription issue ->
                download -> revoke, with BOUNDED polling of business state.
  kill-recovery  TASK CARD 09 (P1): real-compose scenario that waits for a
                 durable fetch dispatch row, kills the worker, restarts it, and
                 proves the source was STILL fetched exactly once. OFF by default;
                 also enabled from `run` via PHLOGO_CI_FETCH_KILL_RECOVERY=1.
  push-ack-recovery  TASK CARD 09 residual: the SECOND crash window of durable
                 dispatch -- job PUSHED successfully but the process exits before
                 the enqueued ACK. An expired 'pushing' row must be re-pushed with
                 the SAME run_id and applied at most once. OFF by default; also
                 enabled from `run` via PHLOGO_CI_PUSH_ACK_RECOVERY=1.
  redact        stdin -> stdout filter that scrubs DSNs, JWTs, bearer tokens,
                passwords and every secret the run subcommand issued.

Standard library only: no pip install, no private image, no internet node.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import re
import socketserver
import struct
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from typing import Any, Callable

WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

DSN_RE = re.compile(r"postgres(?:ql)?://[^\s/@]+:[^\s/@]+@")
JWT_RE = re.compile(r"\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b")
BEARER_RE = re.compile(r"(?i)(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}")
KV_RE = re.compile(
    r"(?i)\b(PASSWORD|PASSWD|SECRET|TOKEN|APIKEY|API_KEY|PAYLOAD_KEY|PEPPER)\b"
    r"\s*[:=]\s*([^\s,;}\]]+)"
)


class ScenarioError(Exception):
    """Any failed assertion in the scenario; carries the current stage out of band."""


def load_secrets(path: str | None) -> set[str]:
    if not path or not os.path.isfile(path):
        return set()
    with open(path, encoding="utf-8") as handle:
        return {line.strip() for line in handle if len(line.strip()) >= 6}


def add_secret(path: str | None, value: str) -> None:
    if not path or len(value) < 6:
        return
    with open(path, "a", encoding="utf-8") as handle:
        handle.write(value + "\n")
        handle.flush()


def redact(text: str, secrets: set[str] | None = None) -> str:
    out = DSN_RE.sub("postgres://[REDACTED]@", text)
    out = JWT_RE.sub("[REDACTED-JWT]", out)
    out = BEARER_RE.sub(r"\1[REDACTED]", out)
    out = KV_RE.sub(r"\1=[REDACTED]", out)
    # Literal secrets last: /sub/{token} paths are not key=value pairs, and doing
    # this after the regexes avoids re-matching our own [REDACTED] marker.
    for secret in sorted(secrets or (), key=len, reverse=True):
        out = out.replace(secret, "[REDACTED]")
    return out


def read_text_if_exists(path: str | None) -> str:
    if not path or not os.path.isfile(path):
        return ""
    with open(path, encoding="utf-8", errors="replace") as handle:
        return handle.read()


def append_line(path: str | None, line: str) -> None:
    if not path:
        return
    with open(path, "a", encoding="utf-8") as handle:
        handle.write(line + "\n")
        handle.flush()


def load_rules(path: str) -> dict[str, int]:
    """Read the per-node latency map freshly on every submit (hot-swappable)."""
    try:
        with open(path, encoding="utf-8") as handle:
            raw = json.load(handle)
        return {str(k): int(v) for k, v in raw.items()}
    except (OSError, ValueError, TypeError):
        return {}


# --- minimal RFC 6455 server -------------------------------------------------

def recv_exact(conn: Any, count: int) -> bytes | None:
    buf = bytearray()
    while len(buf) < count:
        try:
            chunk = conn.recv(count - len(buf))
        except OSError:
            return None
        if not chunk:
            return None
        buf.extend(chunk)
    return bytes(buf)


def read_headers(conn: Any) -> dict[str, str]:
    raw = bytearray()
    while b"\r\n\r\n" not in raw and len(raw) < 16384:
        chunk = conn.recv(4096)
        if not chunk:
            return {}
        raw.extend(chunk)
    head = bytes(raw).split(b"\r\n\r\n", 1)[0].decode("latin-1")
    headers: dict[str, str] = {}
    for line in head.split("\r\n")[1:]:
        if ":" in line:
            key, value = line.split(":", 1)
            headers[key.strip().lower()] = value.strip()
    return headers


def send_ws(conn: Any, opcode: int, payload: bytes) -> None:
    first = 0x80 | opcode
    size = len(payload)
    if size < 126:
        head = bytes((first, size))
    elif size < 65536:
        head = bytes((first, 126)) + struct.pack("!H", size)
    else:
        head = bytes((first, 127)) + struct.pack("!Q", size)
    conn.sendall(head + payload)


def read_ws(conn: Any) -> tuple[int, bytes] | None:
    head = recv_exact(conn, 2)
    if head is None:
        return None
    opcode = head[0] & 0x0F
    masked = bool(head[1] & 0x80)
    size = head[1] & 0x7F
    if size == 126:
        ext = recv_exact(conn, 2)
        if ext is None:
            return None
        size = struct.unpack("!H", ext)[0]
    elif size == 127:
        ext = recv_exact(conn, 8)
        if ext is None:
            return None
        size = struct.unpack("!Q", ext)[0]
    if size > 4 * 1024 * 1024:
        return None
    mask = recv_exact(conn, 4) if masked else None
    body = recv_exact(conn, size)
    if body is None:
        return None
    if mask is not None:
        plain = bytearray(size)
        for idx in range(size):
            plain[idx] = body[idx] ^ mask[idx % 4]
        body = bytes(plain)
    return opcode, body


class CheckerHandler(socketserver.BaseRequestHandler):
    """Answer one submit with ONE terminal frame, then close (like check_wiring.rs)."""

    def handle(self) -> None:
        conn = self.request
        conn.settimeout(20)
        headers = read_headers(conn)
        key = headers.get("sec-websocket-key")
        if not key:
            return
        accept = base64.b64encode(
            hashlib.sha1((key + WS_GUID).encode("ascii")).digest()
        ).decode("ascii")
        conn.sendall(
            (
                "HTTP/1.1 101 Switching Protocols\r\n"
                "Upgrade: websocket\r\n"
                "Connection: Upgrade\r\n"
                f"Sec-WebSocket-Accept: {accept}\r\n\r\n"
            ).encode("ascii")
        )
        while True:
            frame = read_ws(conn)
            if frame is None:
                return
            opcode, payload = frame
            if opcode == 8:
                return
            if opcode == 9:
                send_ws(conn, 10, payload)
                continue
            if opcode == 1:
                if not self.answer(conn, payload):
                    return
                return

    def answer(self, conn: Any, payload: bytes) -> bool:
        try:
            req = json.loads(payload.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            return False
        rules = load_rules(self.server.rules)  # type: ignore[attr-defined]
        results = []
        names = []
        latencies = []
        for node in req.get("Nodes") or []:
            name = str(node.get("Name", ""))
            latency = rules.get(name, 37)
            results.append({"ProxyInfo": {"Name": name}, "InvokeDuration": latency})
            names.append(name)
            latencies.append(latency)
        frame = {"Result": {"Results": results}}
        # Never log the Payload: it carries credentials (same rule as debug_frame).
        # Log BEFORE answering so a client that reads the terminal frame immediately
        # can never observe a log file that is still empty.
        line = json.dumps(
            {"event": "submit", "count": len(results), "names": names, "latencies": latencies},
            separators=(",", ":"),
        )
        append_line(self.server.log_path, line)  # type: ignore[attr-defined]
        print("MOCK: " + line, flush=True)
        send_ws(
            conn, 1, json.dumps(frame, separators=(",", ":")).encode("utf-8")
        )
        return True


class CheckerServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, address: tuple[str, int], rules: str, log_path: str | None) -> None:
        self.rules = rules
        self.log_path = log_path
        super().__init__(address, CheckerHandler)


def cmd_mock(args: argparse.Namespace) -> int:
    server = CheckerServer(("0.0.0.0", args.port), args.rules, args.log)
    print(f"MOCK: listening on 0.0.0.0:{args.port}", flush=True)
    try:
        server.serve_forever(poll_interval=0.2)
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()
    return 0


# --- admin-API scenario ------------------------------------------------------

def http_request(
    method: str,
    url: str,
    token: str | None = None,
    body: dict[str, Any] | None = None,
    timeout: int = 10,
) -> tuple[int, str]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"accept": "application/json"}
    if data is not None:
        headers["content-type"] = "application/json"
    if token:
        headers["authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read().decode("utf-8", "replace")


def json_body(text: str, label: str) -> Any:
    try:
        return json.loads(text)
    except ValueError as exc:
        raise ScenarioError(f"{label}: non-JSON body: {text[:300]}") from exc


# --- optional real-compose kill/recovery (TASK CARD 09) ----------------------
# Activation is explicit: a `kill-recovery` subcommand, a `--kill-recovery`
# flag on `run`, or PHLOGO_CI_FETCH_KILL_RECOVERY=1. The default run path below
# never touches docker and is unchanged.

KILL_RECOVERY_ENV = "PHLOGO_CI_FETCH_KILL_RECOVERY"
PUSH_ACK_RECOVERY_ENV = "PHLOGO_CI_PUSH_ACK_RECOVERY"
DEFAULT_COMPOSE_FILE = "deploy/compose.yaml"
DEFAULT_COMPOSE_OVERRIDE = "scripts/ci/ci-loop.override.yaml"
DEFAULT_COMPOSE_ENV_FILE = "deploy/.env"
WORKER_STATE_TIMEOUT = 30  # bounded poll; no fixed sleep


def single_scalar(text: str) -> str:
    """Pure: first non-empty line of `psql -tAc` / `docker inspect` output."""
    for line in str(text).splitlines():
        if line.strip():
            return line.strip()
    return ""


def scalar_int(text: str, label: str) -> int:
    """Pure parse of a one-value scalar into an int, with a clear failure."""
    raw = single_scalar(text)
    try:
        return int(raw)
    except ValueError as exc:
        raise ScenarioError(f"{label}: expected an integer, got {raw!r}") from exc


def container_id(text: str, label: str) -> str:
    """Pure: `docker compose ps -q <svc>` must yield exactly one container id."""
    lines = [line.strip() for line in str(text).splitlines() if line.strip()]
    if len(lines) != 1 or not re.fullmatch(r"[0-9a-f]{12,64}", lines[0]):
        raise ScenarioError(f"{label}: expected one container id, got {lines[:3]!r}")
    return lines[0]


def sql_literal(value: str) -> str:
    """Pure: quote a value for a psql literal (ids and server names come from args)."""
    return "'" + str(value).replace("'", "''") + "'"


def finished_fetch_row(rows: Any, want_nodes: int = 2) -> dict[str, Any] | None:
    """Pure assertion on one source's `/api/v1/logs/fetch` payload.

    Returns the finished row with at least `want_nodes` nodes, or None while the
    fetch is still running. A failed row raises immediately instead of waiting
    for the poll deadline.
    """
    if not isinstance(rows, list):
        raise ScenarioError(f"fetch log payload is not a list: {str(rows)[:200]}")
    for row in rows:
        if not isinstance(row, dict):
            continue
        if row.get("status") == "failed":
            raise ScenarioError(f"fetch run failed: {json.dumps(row)[:400]}")
        if row.get("status") == "finished" and int(row.get("node_count") or 0) >= want_nodes:
            return row
    return None


def node_ids_by_server(rows: Any, servers: tuple[str, ...]) -> dict[str, list[str]]:
    """Pure: map each expected server to the ids of its `/api/v1/nodes` rows."""
    found: dict[str, list[str]] = {server: [] for server in servers}
    if not isinstance(rows, list):
        raise ScenarioError(f"nodes payload is not a list: {str(rows)[:200]}")
    for row in rows:
        if not isinstance(row, dict):
            continue
        server = str(row.get("server") or "")
        if server in found:
            found[server].append(str(row.get("id") or ""))
    return found


def assert_no_duplicate_reconciliation(
    fetch_row: dict[str, Any],
    node_ids: dict[str, list[str]],
    run_count: int,
    link_count: int,
    alive: str,
    dead: str,
) -> None:
    """Pure: one finished run, two linked nodes, one node per fetched server."""
    got = int(fetch_row.get("node_count") or 0)
    if got != 2:
        raise ScenarioError(f"fetch node_count={got}, want 2 (duplicate reconciliation?)")
    if run_count != 1:
        raise ScenarioError(f"expected exactly 1 finished fetch run, got {run_count}")
    if link_count != 2:
        raise ScenarioError(f"expected exactly 2 node_sources rows, got {link_count}")
    for server in (alive, dead):
        ids = node_ids.get(server, [])
        if len(ids) != 1:
            raise ScenarioError(f"expected exactly 1 node for {server}, got {len(ids)}: {ids}")
    if node_ids[alive][0] == node_ids[dead][0]:
        raise ScenarioError("alive and dead servers reconciled to the same node id")


def pushing_dispatch_insert_sql(run_id: str, source_id: str, claimed_by: str) -> str:
    """Pure: build the 'push succeeded, ACK lost' fault row for migration 0018.

    The row is left exactly as `claim_push_batch()` + `storage.push()` would leave
    it at the crash: push_state='pushing', attempts=1, a claimed_by owner, and
    enqueued_at still NULL because `mark_enqueued()` never ran. visible_at is made
    EXPIRED so the next scheduling pass reclaims it immediately (the real fence is
    DISPATCH_VISIBILITY_SECS, which we must not wait out in CI).
    """
    return (
        "INSERT INTO source_fetch_dispatches "
        "(run_id,source_id,dispatch_kind,push_state,attempts,claimed_by,visible_at,enqueued_at) "
        f"VALUES ({sql_literal(run_id)},{sql_literal(source_id)},'periodic','pushing',1,"
        f"{sql_literal(claimed_by)},now() - interval '5 seconds',NULL) RETURNING run_id"
    )


def assert_push_ack_recovery(
    dispatch_count: int,
    finished_run_count: int,
    run_id: str,
    dispatch_run_id: str,
    push_state: str,
    attempts: int,
) -> None:
    """Pure: prove the expired 'pushing' row was re-pushed with the SAME run_id.

    attempt 1 was the crashed pusher; attempt 2 is the recovery push whose ACK
    succeeded. One dispatch row and one finished run keyed by run_id prove the
    business effect stayed at-most-once despite the at-least-once re-push.
    """
    if dispatch_count != 1:
        raise ScenarioError(f"expected exactly 1 dispatch row, got {dispatch_count}")
    if dispatch_run_id != run_id:
        raise ScenarioError(f"dispatch run_id changed: {dispatch_run_id!r} != {run_id!r}")
    if push_state != "enqueued":
        raise ScenarioError(f"dispatch push_state={push_state!r}, want 'enqueued' (ACK)")
    if attempts != 2:
        raise ScenarioError(f"dispatch attempts={attempts}, want 2 (one recovery re-push)")
    if finished_run_count != 1:
        raise ScenarioError(
            f"expected exactly 1 finished run for the injected run_id, got {finished_run_count}"
        )


def compose_prefix(args: argparse.Namespace) -> list[str]:
    """The CI compose invocation shape: base + overlay + env file."""
    return [
        "docker", "compose",
        "-f", getattr(args, "compose_file", DEFAULT_COMPOSE_FILE),
        "-f", getattr(args, "compose_override", DEFAULT_COMPOSE_OVERRIDE),
        "--env-file", getattr(args, "compose_env_file", DEFAULT_COMPOSE_ENV_FILE),
    ]


def docker_call(argv: list[str], label: str, timeout: int = 60) -> str:
    """One bounded docker invocation; stderr/stdout are redacted on failure."""
    try:
        proc = subprocess.run(argv, capture_output=True, text=True, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ScenarioError(f"{label}: docker command failed: {exc}") from exc
    if proc.returncode != 0:
        detail = redact((proc.stdout or "") + (proc.stderr or ""))
        raise ScenarioError(f"{label}: exit {proc.returncode}: {detail[:500]}")
    return proc.stdout or ""


class Scenario:
    def __init__(self, args: argparse.Namespace) -> None:
        self.args = args
        self.stage = "init"
        self.secrets = load_secrets(args.secrets_file)
        self.token = ""

    def stage_set(self, name: str) -> None:
        self.stage = name
        with open(self.args.stage_file, "w", encoding="utf-8") as handle:
            handle.write(name + "\n")
        print(f"STAGE: {name}", flush=True)

    def safe(self, text: Any) -> str:
        return redact(str(text), self.secrets)

    def expect(self, got: int, want: int, what: str, body: str) -> None:
        if got != want:
            raise ScenarioError(f"{what}: HTTP {got} (want {want}): {self.safe(body)[:500]}")

    def poll(
        self,
        stage: str,
        seconds: int,
        what: str,
        check: Callable[[], tuple[Any, str]],
        interval: float = 1,
    ) -> Any:
        self.stage_set(stage)
        deadline = time.monotonic() + seconds
        last = ""
        while time.monotonic() < deadline:
            found, last = check()
            if found is not None:
                return found
            time.sleep(interval)
        raise ScenarioError(
            f"{what} not observed within {seconds}s; last={self.safe(last)[:500]}"
        )

    def admin(self, method: str, path: str, body: dict[str, Any] | None = None) -> tuple[int, str]:
        return http_request(method, self.args.base_url + path, self.token, body)

    def run(self) -> None:
        base = self.args.base_url
        suffix = uuid.uuid4().hex[:12]
        alive = self.args.alive_server
        dead = self.args.dead_server

        self.stage_set("login")
        status, body = http_request(
            "POST",
            base + "/api/v1/auth/login",
            body={"username": "ci-loop", "password": self.args.admin_password},
        )
        self.expect(status, 200, "login", body)
        self.token = str(json_body(body, "login").get("token") or "")
        if not self.token:
            raise ScenarioError("login returned no token")
        add_secret(self.args.secrets_file, self.args.admin_password)
        add_secret(self.args.secrets_file, self.token)
        self.secrets.add(self.token)

        self.stage_set("create-inline-source")
        content = (
            f"trojan://pw@{alive}:443#CI-ALIVE\n"
            f"trojan://pw@{dead}:443#CI-DEAD\n"
            f"# ci-loop {suffix}\n"
        )
        status, body = self.admin(
            "POST",
            "/api/v1/sources",
            {"type": "content", "identifier": "ci-loop", "info": "ci-loop", "content": content},
        )
        self.expect(status, 201, "create inline source", body)
        source_id = str(json_body(body, "create source").get("id") or "")
        if not source_id:
            raise ScenarioError("create source returned no id")

        self.stage_set("trigger-fetch")
        status, body = self.admin("POST", "/api/v1/fetch/trigger")
        self.expect(status, 200, "trigger fetch", body)
        if int(json_body(body, "fetch trigger").get("enqueued") or 0) < 1:
            raise ScenarioError(f"fetch trigger enqueued nothing: {self.safe(body)[:300]}")

        def fetch_done() -> tuple[Any, str]:
            status_now, body_now = self.admin(
                "GET", f"/api/v1/logs/fetch?source_id={source_id}&limit=20"
            )
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "logs/fetch")
            for row in rows:
                if row.get("status") == "failed":
                    raise ScenarioError(f"fetch run failed: {self.safe(json.dumps(row))[:400]}")
                if row.get("status") == "finished" and int(row.get("node_count") or 0) >= 2:
                    return row, json.dumps(row)
            return None, f"rows={json.dumps(rows)[:400]}"

        fetch_row = self.poll("wait-fetch", self.args.poll_seconds, "finished fetch run", fetch_done)
        print(f"FETCH: {self.safe(json.dumps(fetch_row))}", flush=True)

        def nodes_ready() -> tuple[Any, str]:
            status_now, body_now = self.admin("GET", "/api/v1/nodes")
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "nodes")
            found = {
                str(row.get("server")): str(row.get("id"))
                for row in rows
                if row.get("server") in (alive, dead)
            }
            if alive in found and dead in found:
                return found, json.dumps(found)
            return None, f"rows={json.dumps(rows)[:400]}"

        ids = self.poll("wait-nodes", self.args.poll_seconds, "both fetched nodes", nodes_ready)
        alive_id, dead_id = ids[alive], ids[dead]
        print(f"NODES: alive={alive_id} dead={dead_id}", flush=True)

        # Arm the substituted peer only AFTER the fetch gives us the real node UUIDs:
        # the worker submits vendor_id == node UUID, as in check_job.rs.
        self.stage_set("arm-checker")
        rules_tmp = self.args.rules + ".tmp"
        with open(rules_tmp, "w", encoding="utf-8") as handle:
            json.dump({alive_id: 37, dead_id: -1}, handle)
        os.replace(rules_tmp, self.args.rules)

        self.stage_set("trigger-check")
        status, body = self.admin(
            "POST",
            "/api/v1/check/trigger",
            {
                "node_ids": [alive_id, dead_id],
                "batch_size": 10,
                "idempotency_key": f"ci-loop-{suffix}",
            },
        )
        self.expect(status, 202, "trigger check", body)
        pushed = json_body(body, "check trigger")
        if int(pushed.get("nodes") or 0) < 2 or int(pushed.get("enqueued_batches") or 0) < 1:
            raise ScenarioError(f"check trigger enqueued nothing: {self.safe(body)[:300]}")

        def check_result(node_id: str, latency: int, label: str) -> Callable[[], tuple[Any, str]]:
            def look() -> tuple[Any, str]:
                status_now, body_now = self.admin(
                    "GET", f"/api/v1/logs/check?node_id={node_id}&limit=20"
                )
                if status_now != 200:
                    return None, f"HTTP {status_now}: {body_now}"
                rows = json_body(body_now, "logs/check")
                for row in rows:
                    try:
                        got_latency = int(row.get("latency_ms"))
                    except (TypeError, ValueError):
                        continue
                    if got_latency == latency:
                        return row, json.dumps(row)
                return None, f"{label} rows={json.dumps(rows)[:400]}"

            return look

        alive_result = self.poll(
            "wait-check-alive",
            self.args.poll_seconds,
            "alive liveness result (latency 37)",
            check_result(alive_id, 37, "alive"),
        )
        dead_result = self.poll(
            "wait-check-dead",
            self.args.poll_seconds,
            "dead liveness result (latency -1)",
            check_result(dead_id, -1, "dead"),
        )
        print(
            "CHECK: "
            + self.safe(f"alive={json.dumps(alive_result)} dead={json.dumps(dead_result)}"),
            flush=True,
        )

        # Profile A: the health bar must select ONLY the node the checker called alive.
        self.stage_set("create-profile-alive")
        status, body = self.admin(
            "POST",
            "/api/v1/subscriptions",
            {
                "name": f"ci-loop-alive-{suffix}",
                "health": "alive",
                "filter_ast": {"operator": "and", "conditions": []},
                "enabled": True,
            },
        )
        self.expect(status, 201, "create alive profile", body)
        profile_alive = str(json_body(body, "alive profile").get("id") or "")

        self.stage_set("issue-token-alive")
        status, body = self.admin("POST", f"/api/v1/subscriptions/{profile_alive}/tokens")
        self.expect(status, 201, "issue alive token", body)
        issued = json_body(body, "alive token")
        token_alive, token_alive_id = str(issued.get("token") or ""), str(issued.get("id") or "")
        if not token_alive or not token_alive_id:
            raise ScenarioError("issue token returned no token/id")
        add_secret(self.args.secrets_file, token_alive)
        self.secrets.add(token_alive)

        self.stage_set("download-alive")
        status, body = http_request("GET", base + f"/sub/{token_alive}.yaml", timeout=15)
        self.expect(status, 200, "download alive subscription", body)
        if alive not in body or dead in body:
            raise ScenarioError(
                f"health=alive profile did not select exactly the alive node: {self.safe(body)[:500]}"
            )
        print(f"DOWNLOAD-ALIVE: {len(body)} bytes, expected node only", flush=True)

        # Profile B: AST sees the REAL health from the checker, not the profile wish.
        self.stage_set("create-profile-dead")
        status, body = self.admin(
            "POST",
            "/api/v1/subscriptions",
            {
                "name": f"ci-loop-dead-{suffix}",
                "health": "",
                "filter_ast": {
                    "operator": "and",
                    "conditions": [{"field": "health", "operator": "eq", "value": "dead"}],
                },
                "enabled": True,
            },
        )
        self.expect(status, 201, "create dead profile", body)
        profile_dead = str(json_body(body, "dead profile").get("id") or "")

        self.stage_set("issue-token-dead")
        status, body = self.admin("POST", f"/api/v1/subscriptions/{profile_dead}/tokens")
        self.expect(status, 201, "issue dead token", body)
        issued = json_body(body, "dead token")
        token_dead = str(issued.get("token") or "")
        if not token_dead:
            raise ScenarioError("issue dead token returned no token")
        add_secret(self.args.secrets_file, token_dead)
        self.secrets.add(token_dead)

        self.stage_set("download-dead")
        status, body = http_request("GET", base + f"/sub/{token_dead}.yaml", timeout=15)
        self.expect(status, 200, "download dead subscription", body)
        if dead not in body or alive in body:
            raise ScenarioError(
                f"health=dead AST did not select exactly the dead node: {self.safe(body)[:500]}"
            )
        print(f"DOWNLOAD-DEAD: {len(body)} bytes, expected node only", flush=True)

        self.stage_set("revoke")
        status, body = self.admin("DELETE", f"/api/v1/subscriptions/tokens/{token_alive_id}")
        self.expect(status, 204, "revoke token", body)
        status, body = http_request("GET", base + f"/sub/{token_alive}.yaml", timeout=15)
        self.expect(status, 401, "revoked token on the same URL", body)

        self.stage_set("done")
        print("CI-LOOP: PASS (fetch -> check -> two profiles -> revoke)", flush=True)

    # --- optional real-compose kill/recovery scenario (TASK CARD 09) ----------

    def compose(self, tail: list[str], label: str) -> str:
        return docker_call(compose_prefix(self.args) + tail, label)

    def psql_scalar(self, sql: str, label: str) -> str:
        out = self.compose(
            [
                "exec", "-T", self.args.postgres_service,
                "psql", "-U", self.args.db_user, "-d", self.args.db_name, "-tAc", sql,
            ],
            label,
        )
        return single_scalar(out)

    def worker_cid(self) -> str:
        out = self.compose(["ps", "-q", self.args.worker_service], "worker container id")
        return container_id(out, "worker container id")

    def worker_state(self, cid: str) -> str:
        out = docker_call(
            ["docker", "inspect", "-f", "{{.State.Running}}", cid], "worker inspect"
        )
        return single_scalar(out)

    def run_kill_recovery(self) -> None:
        """Prove a durable fetch dispatch survives a mid-flight worker death."""
        base = self.args.base_url
        suffix = uuid.uuid4().hex[:12]
        alive = self.args.alive_server
        dead = self.args.dead_server

        self.stage_set("kr-login")
        status, body = http_request(
            "POST",
            base + "/api/v1/auth/login",
            body={"username": "ci-loop", "password": self.args.admin_password},
        )
        self.expect(status, 200, "kr login", body)
        self.token = str(json_body(body, "kr login").get("token") or "")
        if not self.token:
            raise ScenarioError("kr login returned no token")
        add_secret(self.args.secrets_file, self.args.admin_password)
        add_secret(self.args.secrets_file, self.token)
        self.secrets.add(self.token)

        self.stage_set("kr-resolve-worker")
        cid = self.worker_cid()

        # Stop the worker FIRST so nothing can consume or complete the fetch while we
        # set up the exact persisted state a crash leaves behind. Freeze the restart
        # policy or `restart: unless-stopped` undoes the stop.
        self.stage_set("kr-stop-worker")
        docker_call(["docker", "update", "--restart=no", cid], "kr freeze worker restart")
        docker_call(["docker", "stop", "-t", "10", cid], "kr stop worker")

        def worker_down() -> tuple[Any, str]:
            state = self.worker_state(cid)
            return (state if state == "false" else None), f"running={state}"

        self.poll(
            "kr-wait-worker-down",
            WORKER_STATE_TIMEOUT,
            "worker container stopped",
            worker_down,
        )

        # With the worker down, create a fresh source. The API (curse) is unaffected.
        self.stage_set("kr-create-inline-source")
        content = (
            f"trojan://pw@{alive}:443#KR-ALIVE\n"
            f"trojan://pw@{dead}:443#KR-DEAD\n"
            f"# ci-kr {suffix}\n"
        )
        status, body = self.admin(
            "POST",
            "/api/v1/sources",
            {"type": "content", "identifier": "ci-loop", "info": "ci-loop", "content": content},
        )
        self.expect(status, 201, "kr create inline source", body)
        source_id = str(json_body(body, "kr create source").get("id") or "")
        if not source_id:
            raise ScenarioError("kr create source returned no id")
        sid = sql_literal(source_id)

        # Mark the source not-due so the periodic claim_due_sources will NOT create a
        # SECOND dispatch after restart. The only dispatch that exists is the one we
        # inject below, so the run we observe is unambiguously ours.
        self.stage_set("kr-mark-not-due")
        self.psql_scalar(
            f"UPDATE sources SET last_fetched_at=now() WHERE id={sid} RETURNING id",
            "kr mark not-due",
        )

        # Inject a dispatch row that is COMMITTED but was NEVER pushed -- exactly the
        # crash window card 04 makes recoverable. run_id is ours so we can prove the
        # effect is applied at most once.
        self.stage_set("kr-inject-unpushed-dispatch")
        run_id = str(uuid.uuid4())
        rid = sql_literal(run_id)
        self.psql_scalar(
            "INSERT INTO source_fetch_dispatches (run_id,source_id,dispatch_kind) "
            f"VALUES ({rid},{sid},'periodic') RETURNING run_id",
            "kr inject dispatch",
        )
        pre = scalar_int(
            self.psql_scalar(
                f"SELECT count(*) FROM source_fetch_runs WHERE id={rid}", "kr pre run count"
            ),
            "kr pre run count",
        )
        if pre != 0:
            raise ScenarioError(f"injected run_id already had a run row ({pre})")

        # Bring the worker back. Its periodic fetch pass calls dispatch_pending, which
        # must claim this 'pending' row, push the job and apply the fetch exactly once.
        self.stage_set("kr-restart-worker")
        docker_call(
            ["docker", "update", "--restart=unless-stopped", cid], "kr restore worker restart"
        )
        docker_call(["docker", "start", cid], "kr start worker")

        def worker_up() -> tuple[Any, str]:
            state = self.worker_state(cid)
            return (state if state == "true" else None), f"running={state}"

        self.poll(
            "kr-wait-worker-up",
            WORKER_STATE_TIMEOUT,
            "worker container running again",
            worker_up,
        )

        # The scheduler tick is 60s, so allow well over that for the recovery pass.
        recovery_secs = max(self.args.poll_seconds, 180)

        def recovery_applied() -> tuple[Any, str]:
            n = scalar_int(
                self.psql_scalar(
                    f"SELECT count(*) FROM source_fetch_runs WHERE id={rid} "
                    "AND status='finished'",
                    "kr recovery run",
                ),
                "kr recovery run",
            )
            return (n if n == 1 else None), f"finished_runs_for_injected_run_id={n}"

        self.poll(
            "kr-wait-injected-dispatch-recovered",
            recovery_secs,
            "injected unpushed dispatch recovered to exactly one finished run",
            recovery_applied,
        )

        # After restart the source must STILL be fetched, exactly once.
        def fetch_done() -> tuple[Any, str]:
            status_now, body_now = self.admin(
                "GET", f"/api/v1/logs/fetch?source_id={source_id}&limit=20"
            )
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "kr logs/fetch")
            return finished_fetch_row(rows, 2), f"rows={json.dumps(rows)[:400]}"

        fetch_row = self.poll(
            "kr-wait-fetch-after-restart",
            self.args.poll_seconds,
            "finished fetch run after worker restart",
            fetch_done,
        )
        print(f"KR-FETCH: {self.safe(json.dumps(fetch_row))}", flush=True)

        def nodes_ready() -> tuple[Any, str]:
            status_now, body_now = self.admin("GET", "/api/v1/nodes")
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "kr nodes")
            found = node_ids_by_server(rows, (alive, dead))
            if len(found[alive]) == 1 and len(found[dead]) == 1:
                return found, json.dumps(found)
            return None, f"rows={json.dumps(rows)[:300]}"

        ids = self.poll(
            "kr-wait-nodes-after-restart",
            self.args.poll_seconds,
            "both fetched nodes after worker restart",
            nodes_ready,
        )

        # DB-side check: one finished run, two node links -> no duplicate apply.
        self.stage_set("kr-assert-single-reconciliation")
        runs_sql = (
            "SELECT count(*) FROM source_fetch_runs "
            f"WHERE source_id={sid} AND status='finished'"
        )
        links_sql = f"SELECT count(*) FROM node_sources WHERE source_id={sid}"
        run_count = scalar_int(self.psql_scalar(runs_sql, "kr run count"), "kr run count")
        link_count = scalar_int(self.psql_scalar(links_sql, "kr link count"), "kr link count")
        assert_no_duplicate_reconciliation(fetch_row, ids, run_count, link_count, alive, dead)
        print(f"KR-NODES: alive={ids[alive][0]} dead={ids[dead][0]}", flush=True)

        self.stage_set("kr-done")
        print(
            "CI-LOOP: PASS (kill/recovery: durable dispatch survived the kill; "
            "source fetched exactly once after restart)",
            flush=True,
        )

    # --- optional real-compose push/ACK recovery (TASK CARD 09 residual) -------

    def run_push_ack_recovery(self) -> None:
        """Prove an expired 'pushing' row (push ok, ACK lost) recovers exactly once."""
        base = self.args.base_url
        suffix = uuid.uuid4().hex[:12]
        alive = self.args.alive_server
        dead = self.args.dead_server

        self.stage_set("pa-login")
        status, body = http_request(
            "POST",
            base + "/api/v1/auth/login",
            body={"username": "ci-loop", "password": self.args.admin_password},
        )
        self.expect(status, 200, "pa login", body)
        self.token = str(json_body(body, "pa login").get("token") or "")
        if not self.token:
            raise ScenarioError("pa login returned no token")
        add_secret(self.args.secrets_file, self.args.admin_password)
        add_secret(self.args.secrets_file, self.token)
        self.secrets.add(self.token)

        self.stage_set("pa-resolve-worker")
        cid = self.worker_cid()

        # Same freeze-then-stop shape as kill-recovery: no worker may consume the
        # fault row while we set up the exact post-crash persisted state.
        self.stage_set("pa-stop-worker")
        docker_call(["docker", "update", "--restart=no", cid], "pa freeze worker restart")
        docker_call(["docker", "stop", "-t", "10", cid], "pa stop worker")

        def worker_down() -> tuple[Any, str]:
            state = self.worker_state(cid)
            return (state if state == "false" else None), f"running={state}"

        self.poll(
            "pa-wait-worker-down",
            WORKER_STATE_TIMEOUT,
            "worker container stopped",
            worker_down,
        )

        # With the worker down, create a fresh two-node source. The API is unaffected.
        self.stage_set("pa-create-inline-source")
        content = (
            f"trojan://pw@{alive}:443#PA-ALIVE\n"
            f"trojan://pw@{dead}:443#PA-DEAD\n"
            f"# ci-pa {suffix}\n"
        )
        status, body = self.admin(
            "POST",
            "/api/v1/sources",
            {"type": "content", "identifier": "ci-loop", "info": "ci-loop", "content": content},
        )
        self.expect(status, 201, "pa create inline source", body)
        source_id = str(json_body(body, "pa create source").get("id") or "")
        if not source_id:
            raise ScenarioError("pa create source returned no id")
        sid = sql_literal(source_id)

        # Not-due: claim_due_sources must NOT mint a second dispatch after restart.
        self.stage_set("pa-mark-not-due")
        self.psql_scalar(
            f"UPDATE sources SET last_fetched_at=now() WHERE id={sid} RETURNING id",
            "pa mark not-due",
        )

        # Fault injection: push reached the queue but the process died before the
        # ACK. push_state='pushing', attempts=1, a claimed_by owner, enqueued_at NULL
        # and an EXPIRED visible_at make claim_push_batch() pick its
        # "pushing AND visible_at < now()" branch without waiting out the real fence.
        self.stage_set("pa-inject-pushed-unacked-dispatch")
        run_id = str(uuid.uuid4())
        rid = sql_literal(run_id)
        self.psql_scalar(
            pushing_dispatch_insert_sql(run_id, source_id, str(uuid.uuid4())),
            "pa inject pushed-unacked dispatch",
        )
        pre = scalar_int(
            self.psql_scalar(
                f"SELECT count(*) FROM source_fetch_runs WHERE id={rid}", "pa pre run count"
            ),
            "pa pre run count",
        )
        if pre != 0:
            raise ScenarioError(f"injected run_id already had a run row ({pre})")

        # Bring the worker back: its periodic pass must reclaim the expired row and
        # re-push the SAME run_id, then apply the fetch exactly once.
        self.stage_set("pa-restart-worker")
        docker_call(
            ["docker", "update", "--restart=unless-stopped", cid], "pa restore worker restart"
        )
        docker_call(["docker", "start", cid], "pa start worker")

        def worker_up() -> tuple[Any, str]:
            state = self.worker_state(cid)
            return (state if state == "true" else None), f"running={state}"

        self.poll(
            "pa-wait-worker-up",
            WORKER_STATE_TIMEOUT,
            "worker container running again",
            worker_up,
        )

        # The scheduler tick is 60s; allow well over that for the recovery pass.
        recovery_secs = max(self.args.poll_seconds, 180)

        # Step 1: the recovery claim re-pushes the job and writes the ACK
        # (attempt 1 was the crashed pusher, attempt 2 is the recovery push).
        def repushed_and_acked() -> tuple[Any, str]:
            state = self.psql_scalar(
                f"SELECT push_state FROM source_fetch_dispatches WHERE run_id={rid}",
                "pa dispatch state",
            )
            attempts = scalar_int(
                self.psql_scalar(
                    f"SELECT attempts FROM source_fetch_dispatches WHERE run_id={rid}",
                    "pa dispatch attempts",
                ),
                "pa dispatch attempts",
            )
            detail = f"state={state} attempts={attempts}"
            if state == "enqueued" and attempts == 2:
                return {"state": state, "attempts": attempts}, detail
            return None, detail

        recovered = self.poll(
            "pa-wait-repush-ack",
            recovery_secs,
            "expired pushing dispatch re-pushed and acknowledged",
            repushed_and_acked,
        )

        # Step 2: the re-pushed job must apply exactly once, keyed by the ORIGINAL
        # run_id -- at-least-once re-push must NOT duplicate the business effect.
        def recovery_applied() -> tuple[Any, str]:
            n = scalar_int(
                self.psql_scalar(
                    f"SELECT count(*) FROM source_fetch_runs WHERE id={rid} AND status='finished'",
                    "pa recovery run",
                ),
                "pa recovery run",
            )
            return ({"finished": n} if n == 1 else None), f"finished_runs_for_injected_run_id={n}"

        recovered_run = self.poll(
            "pa-wait-injected-dispatch-recovered",
            recovery_secs,
            "pushed-unacked dispatch recovered to exactly one finished run",
            recovery_applied,
        )

        self.stage_set("pa-assert-repush-state")
        dispatch_count = scalar_int(
            self.psql_scalar(
                f"SELECT count(*) FROM source_fetch_dispatches WHERE source_id={sid}",
                "pa dispatch count",
            ),
            "pa dispatch count",
        )
        dispatch_run_id = self.psql_scalar(
            f"SELECT run_id FROM source_fetch_dispatches WHERE run_id={rid}",
            "pa dispatch run id",
        )
        assert_push_ack_recovery(
            dispatch_count=dispatch_count,
            finished_run_count=int(recovered_run["finished"]),
            run_id=run_id,
            dispatch_run_id=dispatch_run_id,
            push_state=str(recovered["state"]),
            attempts=int(recovered["attempts"]),
        )

        def fetch_done() -> tuple[Any, str]:
            status_now, body_now = self.admin(
                "GET", f"/api/v1/logs/fetch?source_id={source_id}&limit=20"
            )
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "pa logs/fetch")
            return finished_fetch_row(rows, 2), f"rows={json.dumps(rows)[:400]}"

        fetch_row = self.poll(
            "pa-wait-fetch-after-restart",
            self.args.poll_seconds,
            "finished fetch run after push/ACK recovery",
            fetch_done,
        )
        print(f"PA-FETCH: {self.safe(json.dumps(fetch_row))}", flush=True)

        def nodes_ready() -> tuple[Any, str]:
            status_now, body_now = self.admin("GET", "/api/v1/nodes")
            if status_now != 200:
                return None, f"HTTP {status_now}: {body_now}"
            rows = json_body(body_now, "pa nodes")
            found = node_ids_by_server(rows, (alive, dead))
            if len(found[alive]) == 1 and len(found[dead]) == 1:
                return found, json.dumps(found)
            return None, f"rows={json.dumps(rows)[:300]}"

        ids = self.poll(
            "pa-wait-nodes-after-restart",
            self.args.poll_seconds,
            "both fetched nodes after push/ACK recovery",
            nodes_ready,
        )

        # DB-side: one finished run, two node links -> at-most-once business effect.
        self.stage_set("pa-assert-single-reconciliation")
        runs_sql = (
            "SELECT count(*) FROM source_fetch_runs "
            f"WHERE source_id={sid} AND status='finished'"
        )
        links_sql = f"SELECT count(*) FROM node_sources WHERE source_id={sid}"
        run_count = scalar_int(self.psql_scalar(runs_sql, "pa run count"), "pa run count")
        link_count = scalar_int(self.psql_scalar(links_sql, "pa link count"), "pa link count")
        assert_no_duplicate_reconciliation(fetch_row, ids, run_count, link_count, alive, dead)
        print(f"PA-NODES: alive={ids[alive][0]} dead={ids[dead][0]}", flush=True)

        self.stage_set("pa-done")
        print(
            "CI-LOOP: PASS (push/ack recovery: expired pushing dispatch re-pushed with "
            "the same run_id; source fetched exactly once after restart)",
            flush=True,
        )


def cmd_run(args: argparse.Namespace) -> int:
    scenario = Scenario(args)
    try:
        scenario.run()
        # Optional TASK CARD 09 extension: the existing CI job sets neither the
        # flag nor the env var, so this branch is a no-op for the default run.
        if getattr(args, "kill_recovery", False) or os.environ.get(KILL_RECOVERY_ENV) == "1":
            scenario.run_kill_recovery()
        # Second crash window; also off unless explicitly activated.
        if getattr(args, "push_ack_recovery", False) or os.environ.get(PUSH_ACK_RECOVERY_ENV) == "1":
            scenario.run_push_ack_recovery()
    except Exception as exc:  # CI must report a stage and a body, never a bare traceback
        print(f"FAILURE: {type(exc).__name__}: {scenario.safe(exc)}", flush=True)
        print("REDACTED CHECKER LOG:", flush=True)
        print(redact(read_text_if_exists(args.checker_log), scenario.secrets), flush=True)
        return 1
    return 0


def cmd_kill_recovery(args: argparse.Namespace) -> int:
    scenario = Scenario(args)
    try:
        scenario.run_kill_recovery()
    except Exception as exc:
        print(f"FAILURE: {type(exc).__name__}: {scenario.safe(exc)}", flush=True)
        print("REDACTED CHECKER LOG:", flush=True)
        print(redact(read_text_if_exists(args.checker_log), scenario.secrets), flush=True)
        return 1
    return 0


def cmd_push_ack_recovery(args: argparse.Namespace) -> int:
    scenario = Scenario(args)
    try:
        scenario.run_push_ack_recovery()
    except Exception as exc:
        print(f"FAILURE: {type(exc).__name__}: {scenario.safe(exc)}", flush=True)
        print("REDACTED CHECKER LOG:", flush=True)
        print(redact(read_text_if_exists(args.checker_log), scenario.secrets), flush=True)
        return 1
    return 0


def cmd_redact(args: argparse.Namespace) -> int:
    secrets = load_secrets(args.secrets_file)
    for line in sys.stdin:
        sys.stdout.write(redact(line, secrets))
    return 0


def add_compose_args(parser: argparse.ArgumentParser) -> None:
    """Disposable-stack knobs for the optional kill/recovery scenario."""
    parser.add_argument("--compose-file", default=DEFAULT_COMPOSE_FILE)
    parser.add_argument("--compose-override", default=DEFAULT_COMPOSE_OVERRIDE)
    parser.add_argument("--compose-env-file", default=DEFAULT_COMPOSE_ENV_FILE)
    parser.add_argument("--worker-service", default="worker")
    parser.add_argument("--postgres-service", default="postgres")
    parser.add_argument("--db-user", default="phlogo")
    parser.add_argument("--db-name", default="phlogo")


def add_scenario_args(parser: argparse.ArgumentParser) -> None:
    """Arguments shared by `run` and the optional `kill-recovery` scenario."""
    parser.add_argument("--base-url", required=True)
    parser.add_argument("--admin-password", required=True)
    parser.add_argument("--alive-server", default="ci-alive.example")
    parser.add_argument("--dead-server", default="ci-dead.example")
    parser.add_argument("--stage-file", required=True)
    parser.add_argument("--secrets-file", required=True)
    parser.add_argument("--checker-log", required=True)
    parser.add_argument("--poll-seconds", type=int, default=120)
    add_compose_args(parser)


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    subs = parser.add_subparsers(dest="command", required=True)

    mock = subs.add_parser("mock-checker", help="local WebSocket liveness peer")
    mock.add_argument("--port", type=int, required=True)
    mock.add_argument("--rules", required=True)
    mock.add_argument("--log", default=None)
    mock.set_defaults(func=cmd_mock)

    run = subs.add_parser("run", help="drive the real subscription loop")
    run.add_argument("--base-url", required=True)
    run.add_argument("--admin-password", required=True)
    run.add_argument("--alive-server", default="ci-alive.example")
    run.add_argument("--dead-server", default="ci-dead.example")
    run.add_argument("--rules", required=True)
    run.add_argument("--stage-file", required=True)
    run.add_argument("--secrets-file", required=True)
    run.add_argument("--checker-log", required=True)
    run.add_argument("--poll-seconds", type=int, default=120)
    run.add_argument(
        "--kill-recovery", action="store_true",
        help="opt-in TASK CARD 09 scenario after the base run (off by default)",
    )
    run.add_argument(
        "--push-ack-recovery", action="store_true",
        help="opt-in push/ACK crash-window scenario after the base run (off by default)",
    )
    add_compose_args(run)
    run.set_defaults(func=cmd_run)

    kr = subs.add_parser(
        "kill-recovery", help="standalone TASK CARD 09 kill/recovery scenario (opt-in)"
    )
    add_scenario_args(kr)
    kr.set_defaults(func=cmd_kill_recovery)

    pa = subs.add_parser(
        "push-ack-recovery",
        help="standalone pushed-but-unacked dispatch recovery scenario (opt-in)",
    )
    add_scenario_args(pa)
    pa.set_defaults(func=cmd_push_ack_recovery)

    red = subs.add_parser("redact", help="scrub secrets from stdin")
    red.add_argument("--secrets-file", default=None)
    red.set_defaults(func=cmd_redact)
    return parser


def main() -> int:
    args = build_parser().parse_args()
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
