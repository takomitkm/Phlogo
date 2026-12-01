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
    ) -> Any:
        self.stage_set(stage)
        deadline = time.monotonic() + seconds
        last = ""
        while time.monotonic() < deadline:
            found, last = check()
            if found is not None:
                return found
            time.sleep(1)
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


def cmd_run(args: argparse.Namespace) -> int:
    scenario = Scenario(args)
    try:
        scenario.run()
    except Exception as exc:  # CI must report a stage and a body, never a bare traceback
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
    run.set_defaults(func=cmd_run)

    red = subs.add_parser("redact", help="scrub secrets from stdin")
    red.add_argument("--secrets-file", default=None)
    red.set_defaults(func=cmd_redact)
    return parser


def main() -> int:
    args = build_parser().parse_args()
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
