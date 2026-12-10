# deploy/ — production topology (p7-01, podman-first)

- `compose.yaml` — postgres / curse / worker / miaospeed / web / caddy (+ optional apalis-board via `--profile debug`).
  postgres and miaospeed publish **no** host ports (plan §16.10); caddy on 21380 is the only ingress.
- `Dockerfile.curse` / `Dockerfile.worker` — multi-stage Rust builds (rust:1.83-slim builder → debian:bookworm-slim).
  **Buildah/podman compatible**: no BuildKit-only directives (the `# syntax` line is ignored by Buildah).
- `Caddyfile` — static UI + `/api/*`, `/sub/*`, `/health` reverse proxy; `/metrics` answers 403 at the edge (p7-03).
  Each reverse proxy to the `curse` service uses `transport http { proxy_protocol v1 }` (A1): the real client
  address is carried at the TCP layer, so the API's login rate limiter can bucket per client
  IP instead of seeing one shared proxy address — and it cannot be forged like `X-Forwarded-For`.
- `.env.example` — copy to `.env` before starting the stack.

## Runtime: podman first, docker as fallback

`../scripts/runtime.sh` (repo root, **not** `deploy/scripts/`) resolves the compose command in this order:
1. `podman compose` (podman 4.7+/6.x built-in provider forwarding)
2. `podman-compose`
3. `docker compose`

`../scripts/backup.sh` / `../scripts/restore.sh` source it — they work unchanged on either runtime.
Start the stack with podman:

```bash
podman machine start            # Windows/macOS only; Linux runs rootless directly
cp deploy/.env.example deploy/.env   # fill real secrets
podman compose -f deploy/compose.yaml --env-file deploy/.env up -d --wait
curl -s http://127.0.0.1:21380/health
```

Notes:
- rootless podman: published port 21380 is unprivileged, no root needed.
- `podman compose` delegates to an external provider; if none is installed, `podman-compose` is the fallback.
- `docker compose` still works for CI images that ship docker (the compose file is spec-compliant).

## Backup / restore (two databases, isolated restore)

`phlogo` (business tables) and `phlogo_jobs` (Apalis queue) are two **separate** databases in the
same Postgres cluster. `pg_dump -Fc` cannot take one snapshot spanning both, so a backup is a set:

```
<OUT_DIR>/
  manifest.txt        # format line + source project + writes_paused + size/sha256 per archive
  phlogo.dump         # pg_dump -Fc -d phlogo
  phlogo_jobs.dump    # pg_dump -Fc -d phlogo_jobs
```

`bash ../scripts/backup.sh [OUT_DIR]` (default `./backups/phlogo-<timestamp>`) writes into a sibling
`.partial` staging directory and only renames it to `OUT_DIR` after **both** dumps completed and passed
a `PGDMP`-magic/size/sha256 check. A failed dump publishes nothing and never overwrites an existing
`OUT_DIR`.

### Writes are paused, but the pair is still not one atomic snapshot

By default `backup.sh` detects the running writer services (`curse`, `worker`) of the source Compose
project (`PHLOGO_COMPOSE_PROJECT`, default `phlogo`), stops them with `compose stop`, and restarts them
on exit — including on failure. Set `PHLOGO_BACKUP_PAUSE=0` only when you accept an inconsistent pair.
The `manifest.txt` field `writes_paused=` records what actually happened:

| value | meaning |
| --- | --- |
| `curse,worker` | both writers were running, were stopped, and were verified stopped |
| `none-detected` | no writer service was running (nothing to pause) |
| `unknown-detected` | the runtime could not report service state; the writers were stopped anyway, but **not verified** |
| `no` | pausing was disabled (`PHLOGO_BACKUP_PAUSE=0`) — writes were **not** paused |

`unknown-detected` and `no` mean you must not treat the pair as a clean snapshot.

Even with writers stopped, the two `pg_dump` calls run sequentially: these are **two independent
snapshots with a small gap**, not a cross-database transactional snapshot. Do not claim cross-DB
referential consistency from these files. The acceptance proof is a restored pair that can read a
pre-seeded queue job **and** download a node-bearing subscription (below), not matching row counts.

### Restore never touches the running instance

`bash ../scripts/restore.sh <OUT_DIR>`:

1. **Validates first with no Compose call at all**: manifest format, exactly the two expected
   archives, file presence, byte size, SHA-256 and `PGDMP` magic. A missing, truncated or wrong
   archive exits non-zero before any container or volume is touched.
2. Starts a **different Compose project** `PHLOGO_RESTORE_PROJECT` (default
   `phlogo_restore_<timestamp>`, must differ from `PHLOGO_COMPOSE_PROJECT`). Its named volume is
   `<project>_pgdata`, so the live `pgdata` volume is never reused, deleted or switched.
3. Re-checks both archives with `pg_restore -l` inside that isolated project (read-only, before any
   data is written), then restores `phlogo` and `phlogo_jobs` there.
4. On any later failure only the **containers** of the isolated project are removed (`down`, without
   `-v`): its volume is kept so a failed run can never destroy data. The source project is left
   exactly as it was.

`PHLOGO_RESTORE_SERVICES` (default `postgres`) may add `curse`/`caddy` to exercise the API in the
isolated project. The isolated project needs its own `.env` (`PHLOGO_COMPOSE_ENV_FILE=deploy/.env`);
use the **same** `PAYLOAD_KEY` as the source, otherwise the restored payloads cannot be decrypted.
**Port 21380 conflict**: caddy publishes a fixed host port, so do not run caddy in both projects.
Either keep the isolated stack to `postgres curse` and call the API from a container on that compose
network, stop the source caddy first, or supply a Compose override with a different host port.
Restore itself never publishes a port and never starts caddy unless you ask for it.

Row counts printed by the script are only a smoke check. The real acceptance test is: after restoring
into the isolated project, a pre-seeded **queue job** in `phlogo_jobs` is readable, and `GET /sub/...`
with the **original `PAYLOAD_KEY`** plus a pre-seeded token returns a subscription containing nodes.

Teardown is explicit: `podman compose -f compose.yaml -p <restore-project> down -v`.

### `PAYLOAD_KEY` is not part of the backup set

`PAYLOAD_KEY` seals the node payloads at rest (`node_payloads`, XChaCha20-Poly1305, AAD = node id).
The two `pg_dump` archives contain the **ciphertext**, never the key. Consequences:

- **Store it separately and safely** — a secret manager, an offline encrypted copy, or an operator-held
  file with restrictive permissions. Do **not** put it in the same directory as the backup archives,
  and do not commit it (`.env` is git-ignored; keep it that way).
- **How to restore the same key**: copy the *same value* into the restored instance's `.env`
  (`PAYLOAD_KEY=…`) before starting it. A restored instance with a missing or different key cannot
  decrypt the restored payloads: `/sub` answers **503** `no usable node payloads` (or the process fails
  to start on a malformed key). The node data is intact — only the key is missing.
- Losing the key is not recoverable from the backups; the only repair is re-fetching the sources
  (`POST /api/v1/fetch/trigger`) so the worker re-seals payloads under a new key.
- The same applies to the other secrets the instance needs (`POSTGRES_PASSWORD`, `JWT_SECRET`,
  `SERVICE_SECRET`, `ADMIN_PASSWORD`): the restored instance needs its own `.env`, and it must carry
  the original `PAYLOAD_KEY` to read the restored payloads.

### When may the running instance be switched?

`restore.sh` never switches by default. Switching (stopping the current stack and serving from the
restored project/volume) is acceptable **only** when all of these hold:

1. the full proof above passed (queue job readable **and** node-bearing subscription downloaded with
   the original key and a pre-seeded token);
2. `PAYLOAD_KEY` and every other secret in the target match the source;
3. there is an agreed maintenance window, and the current instance/volume is preserved for rollback
   (do not `down -v` the source until the new instance is verified);
4. the switch is an explicit, recorded operator decision — never an automatic script side effect.

`restore.sh` contains no switch path at all. Doing it by hand, only after the proof above passed:

```bash
# 1. keep the current instance for rollback (stop it, do NOT delete its volume)
podman compose -f deploy/compose.yaml -p phlogo stop curse worker caddy

# 2. serve from the restored project (its own volume, same .env => same PAYLOAD_KEY)
podman compose -f deploy/compose.yaml -p <restore-project> --env-file deploy/.env up -d curse caddy

# 3. re-run the proof against the new instance, then only then drop the old volume
podman compose -f deploy/compose.yaml -p phlogo down      # no -v until verified
```

`down -v` on the source project is the last step of an operator-driven switch, never something a
backup/restore script does on its own.

## PROXY protocol (A1)

`curse` publishes **no host port** — it is reachable only from the compose network through caddy.
Caddy prepends a PROXY v1 header with the real client address; the API reads it at the TCP layer
(`apps/curse/src/proxy_protocol.rs`) and rejects connections without it when
`PHLOGO_SERVER_EXPECT_PROXY=1` (the default in `compose.yaml`).

If you run the API **without** caddy (e.g. `cargo run` for local development), leave
`PHLOGO_SERVER_PROXY_PROTOCOL` unset — the API then uses the TCP peer address and a plain
`axum::serve` path.

## 限流与反向代理的边界（部署前必读）

登录限流的桶键来自 `ConnectInfo<SocketAddr>`：PROXY 模式下是 **PROXY 头声明的真实 IP**，
直连模式（默认）是 **TCP peer**。它**从不读取** `X-Forwarded-For`（HTTP 头，边缘可伪造）。

| 你的入口 | 桶键 | 后果 |
| --- | --- | --- |
| 本仓 compose（caddy + `proxy_protocol v1` + `EXPECT_PROXY=1`） | 真实客户端 IP | ✅ 每客户端独立桶 |
| 代理**不支持 PROXY v1**（nginx 默认、Cloudflare、多数托管 LB）且 `PROXY_PROTOCOL` 关闭 | 代理 IP | ⚠️ **所有客户端共用一个桶**：10 次/分钟是**全局**额度，一个人就能把所有人挡在登录外 |
| 同上但 `EXPECT_PROXY=1` | —— | 连接在 TCP 层被拒（fail-closed），表现为 502 / 连接被断 |

**为什么现在不引入"可信代理"机制**：读 `X-Forwarded-For` 需要可信 CIDR 配置，配错等于允许
任何人伪造来源 IP（见 `docs/rebuild/10-review-crosscheck.md` §9 方案②）。PROXY 头同理——只有
在"API 端口不可直连"时才可信，所以 compose 里 `curse` 不发布宿主端口。

**如果你的代理不会说 PROXY v1**，三条不改代码的路：

1. 接受全局一个桶，调大 `PHLOGO_LOGIN_RATE_LIMIT_PER_MIN`（牺牲防爆破强度）；
2. 在代理/边缘做登录限流（如 caddy-ratelimit），API 侧不依赖该桶；
3. 换/加一层支持 `proxy_protocol` 的代理（Caddy：`transport http { proxy_protocol v1 }`）。

> 当前只有 `POST /api/v1/auth/login` 挂了限流；其余 `/api/v1/*` 的通用限流尚未挂载
> （登记于 `docs/rebuild/09-self-completed-gaps.md` §D）。

## 载荷加密（M1）：`PAYLOAD_KEY` 必填

节点载荷（含 password / uuid / psk / 私钥）以 **XChaCha20-Poly1305** 密封在 `node_payloads`，
AAD 是节点 id。`PHLOGO_PAYLOAD_KEY` 是唯一密钥，**32 字节**，`openssl rand -hex 32` 生成即可
（也接受 base64）；`compose.yaml` 把它同时注入 `curse` 与 `worker`。

| 情形 | 结果 |
| --- | --- |
| 两端都配置同一把有效密钥 | ✅ 正常 |
| 任一端**未配置** | 该进程用**临时密钥**：worker 写入的载荷 API 读不出 → `/sub` 返回 **503** `no usable node payloads`；重启后旧载荷同样不可读 |
| 配置了但**格式非法** | 进程**启动失败**（明确报错，不会静默降级） |
| 两端**密钥不同** | 同"未配置"：订阅取不到节点 |

**轮换**：目前没有"旧密钥重封"工具（表里已有 `key_version`，工具待补）。轮换的临时办法是换密钥后
逐个重抓源（`POST /api/v1/fetch/trigger`），让载荷用新密钥重写；在那之前旧载荷只是读不出来，不会被破坏。
