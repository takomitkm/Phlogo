# 第二轮工程审计与修复（审计记录）

仓库：`takomitkm/Phlogo`。目标：推进到可可靠生产部署。
基线 commit：`a49ceea`（审计开始时 HEAD，工作树干净、本地=远端 0/0）。

分类口径：**确定缺陷**（代码/配置可证）、**条件风险**（特定条件下触发）、**未实现**（功能缺失）。

> 说明：本文件随进度分节补充。每节给出 Issue / Root cause / Fix / Regression test / Evidence / Residual risk / Commit。
> 未执行的测试一律标注「未执行」，不写「通过」。

---

## P0 部署

### P0-1 Caddy → curse 服务发现（确定缺陷，严重）
- **Issue**：Caddy 反代上游写成 `http://api:8080`，但 compose 的服务名是 `curse`（无 `api` 服务）⇒ 所有 `/api/*`、`/sub/*`、`/health` 反代 502，整套 API 不可达。
- **Root cause**：`deploy/Caddyfile` 三处 `reverse_proxy ... http://api:8080`（服务名拼错，历史遗留 `api` 别名）。`deploy/README.md` 文字描述也是「反代到 curse 服务」，与文件不符。
- **Fix**：三处 `api:8080` → `curse:8080`（并按 `caddy fmt` 规范化 Caddyfile）。
- **Regression test**：`caddy adapt --adapter caddyfile` 解析 Caddyfile，断言所有 upstream `dial` 均为 `curse:8080` 且无 `api:8080`。
- **Evidence**（真实执行）：
  - `podman run -i --rm caddy:2-alpine caddy adapt --adapter caddyfile --config - < deploy/Caddyfile` → `rc=0`；
    `grep '"dial"'` 输出 4 条全为 `"dial":"curse:8080"`；`grep -i "not formatted"` → 无告警。
- **Residual risk**：无（仅改名）。
- **Commit**：本提交。

### P0-2 OpenAPI 外部不可达（确定缺陷，严重）
- **Issue**：`/api-docs/openapi.json`（curse 顶层路由，`router.rs:144`）不在 Caddy 反代列表；Caddy 仅反代 `/api/*` `/sub/*` `/health`，其余落到 `file_server` ⇒ 外部访问 openapi 404。
- **Root cause**：Caddyfile 缺少 `/api-docs/*` 路由（`/api/*` 的 path matcher 不匹配 `/api-docs/`，第 4 字符是 `-` 不是 `/`）。
- **Fix**：Caddyfile 增加 `reverse_proxy /api-docs/* http://curse:8080`（同样带 `proxy_protocol v1`）。
- **Regression test**：`caddy adapt` 后断言存在 4 条独立 reverse_proxy route（含 `/api-docs/*`），dial 全 `curse:8080`。
- **Evidence**：`caddy adapt rc=0`，4 条 dial 均为 `curse:8080`（/api、/sub、/health、/api-docs）。
- **Residual risk**：无。
- **Commit**：本提交。

### P0-3 Web 静态文件（混合：配置=确定缺陷；前端构建=未实现）
- **Issue**：① Caddyfile `root * /srv/web` + `file_server`，但 caddy 容器**未挂载** `web-dist` 到 `/srv/web`（compose 里 caddy 只挂 Caddyfile）⇒ 静态文件 404；② compose 另有 `web`（nginx 挂 web-dist）服务却无人反代（Caddy 直接 file_server）⇒ 拓扑矛盾、重复；③ `web/vben-admin` 仅有 `src/{api,router,views}` 片段，**缺 `package.json`/`vite.config`/入口**，`deploy/web-dist` 为空 ⇒ 前端构建产物缺失（未实现）。
- **Root cause**：静态服务设计在「Caddy 直接服务」与「独立 web 服务」之间没定稿；前端脚手架未纳入仓库。
- **Fix**：① caddy 服务加挂载 `./web-dist:/srv/web:ro`（Caddyfile root 生效）；② 删除多余的 `web` 服务（Caddy 单入口直接服务静态）；③ 放一个诚实的占位 `deploy/web-dist/index.html`，说明 UI 未构建并指向 `/api/v1`、`/api-docs`、`/sub`。
- **Regression test**：`podman-compose config` 后断言存在 `web-dist:/srv/web` 挂载、且无 `web:`/`api:` 服务。
- **Evidence**：`podman-compose config` rc=0；resolved 输出含 `- ./web-dist:/srv/web:ro`，`grep -cE '^  (api|web):'` = 0。
- **Residual risk（未实现）**：前端项目缺脚手架，**真实管理 UI 尚未能构建**；`/`目前返回占位页。补齐 `web/vben-admin` 的 `package.json`+vite+入口并把构建输出到 `deploy/web-dist` 属后续任务。
- **Commit**：本提交。

### P0-4 compose 启动稳定性 / healthcheck（条件风险）
- **Issue**：`postgres` 无 healthcheck，`curse`/`worker` `depends_on: [postgres]` 不等就绪 ⇒ 冷启动时 API/worker 可能在 postgres 接受连接前就绪并失败；无 `restart` 策略 ⇒ 崩溃不自动拉起。
- **Root cause**：compose.yaml 未声明 healthcheck / restart / 健康依赖。
- **Fix**：postgres 加 `healthcheck`（`pg_isready -U phlogo -d phlogo`）；`curse`/`worker` 改 `depends_on: {postgres: {condition: service_healthy}}`；postgres/curse/worker/caddy 加 `restart: unless-stopped`。
- **Regression test**：`podman-compose config` 断言 `healthcheck:` 存在、`condition: service_healthy` ≥2 处、`restart:` 存在。
- **Evidence**：`podman-compose config` rc=0；resolved 输出含 `healthcheck:`（postgres）、`condition: service_healthy`（curse/worker 各一）、`restart: unless-stopped`（4 服务）。
- **Residual risk**：`miaospeed` 未加 healthcheck（外部镜像行为未知，未擅改）。
- **Commit**：本提交。

### P0-5 docker compose config（已验证）
- **Evidence（真实执行）**：`podman-compose -f deploy/compose.yaml config`（podman-compose 1.6.0，等效 `docker compose config`）→ `rc=0`，解析出 5 个服务（postgres/curse/worker/miaospeed/caddy），无 api/web 残留。
- **Residual risk**：本机无 `docker` 且 `podman compose` 无外部 provider，故用 `podman-compose`（同一 compose spec 解析器）执行；CI 将用 `docker compose config` 复验（见自动化验收）。

### P0-6 干净环境实际启动全套 + 逐一验证（**交由 CI 执行**）
- **状态**：本地无法执行（本机唯一运行时是 podman WSL VM，2 GiB 内存，Rust `--release` 镜像构建会 OOM；校机为 Windows 无容器运行时）。**已改为在 GitHub Actions 托管 runner 上执行**（内存充足，不做本地妥协）。
- **实现**：`.github/workflows/ci.yml` 的 `docker`（build curse+worker 镜像 + `docker compose config`）与 `smoke`（`docker compose up -d --build --wait` → curl `/health`、`/api-docs/openapi.json`、`POST /api/v1/auth/login`）两个 job，使用独立 disposable postgres service，不碰任何生产库。
- **Evidence（真实执行）**：workflow 已通过本机 `scripts/precheck_workflows.py`（RESULT: PASS，14 run blocks）。Runner 上的真实结果需 push 后由 GitHub Actions 产生，**本会话不代 Runner 宣布通过**（见文末"自动化验收"实际状态）。
- **不声称**：本地未跑；以 GitHub Actions 实际 run 结果为准。

---

## 待办（后续轮次）
- P1 指纹一致性 / SSRF / payload key / FetchJob durable dispatch / Backup-Restore
- P2 限流清理、管理 API 限流、端口截断、db healthcheck 之外的重启、token 错误区分、凭据脱敏
- 自动化验收 GitHub Actions

### P0-7 curse 启动不迁移（确定缺陷，严重）
- **Issue**：`apps/curse/src/main.rs` 启动时不执行 migration（worker 在 `main.rs:29` 执行）。全新部署时 curse 对空库服务，登录/订阅等所有 DB 路由报「relation does not exist」；API  correctness 依赖 worker 先起并迁移，这是不可接受的顺序耦合。
- **Fix**：curse main 加载 key 后连接业务库并执行 `database::migrate(&pool)`，再起服务。
- **Evidence**：校机全量门禁 `cargo test --workspace` + clippy 全绿（url 升级后）。
- **Residual risk**：无。

### 自动化验收：fmt / deny / 测试隔离
- **fmt（确定缺陷）**：仓库从未 `cargo fmt`——CI `cargo fmt --all --check` 失败，43 文件未格式化。已全仓格式化并复核（`cargo fmt --all`）。
- **测试隔离（确定缺陷）**：6 个 curse 集成测试用 `Config::default()` 建服务器，其 `database.dsn` 硬编码为默认值，仅在 dev 库（DATABASE_URL 恰等于默认 DSN）上通过。CI 全新库上 `check_trigger_permission_matrix` 返回 422、`subscription_render` 两个测试非 200。已全部显式 `cfg.database.dsn = DATABASE_URL`。校机全新库复现 → 修复后 `cargo test --workspace --test-threads=1` 全部通过（exit 0）。
- **deny（确定缺陷 + 真实 CVE）**：
  - `url 2.5.8` 有安全公告 RUSTSEC（CVE），升级到 `2.5.9`（`cargo update -p url --precise 2.5.9`，同时 form_urlencoded→1.2.3）。
  - 工作区 license `AGPL-3.0` 不是合法 SPDX → 改 `AGPL-3.0-only` 并在 `deny.toml` 加白（项目自身许可）。
  - `webpki-roots` 的 `CDLA-Permissive-2.0`（宽松 CA 数据许可）加白。
  - `chrono` 未维护（RUSTSEC-2026-0543，全版本受影响、无安全升级）→ `deny.toml` 以带理由的 `ignore` 处置，**残留风险**登记：迁移 jiff/time 另案。
  - Evidence：本机预编译 cargo-deny 0.22.2（校机运行，含真实 deny.toml）→ `advisories ok, bans ok, licenses ok, sources ok`，rc=0。
- **CI workflow**：新增 `.github/workflows/ci.yml`（fmt/clippy/test+pg/deny/docker build/compose config/smoke），本机 `scripts/precheck_workflows.py` RESULT PASS（14 run blocks）。

### P0-6 CI smoke 的 miaospeed 限制（残留风险）
- `ghcr.io/miaokobot/miaospeed:latest` 是私有/自建镜像（匿名 token DENIED，manifest 403），CI 无凭据拉取，`docker compose up` 必然失败——这是原 smoke job 的真实失败原因之一（另一为 curse 不迁移）。
- smoke job 改为只启动 `postgres curse caddy`（API 边 / openapi / 登录所需），绕开私有镜像。
- **Residual risk**：worker 与 miaospeed 测活链路未在 CI 验证；运维须在部署时提供可拉取的 miaospeed 镜像或自建并 pin。

### P1-1 指纹一致性：连接参数未进入 identity（确定缺陷）
- **Issue**：`NormalizedNode` 有 `network_options` 字段且 v1 canonical **已包含** `canon_net(network_options)`，但**所有解析器**（`from_clash` / `from_singbox` / `uri.rs` 各 `build_node`）都硬编码 `network_options: None`。于是 `ss` 的 cipher、`vmess` 的 alterId、`vless` 的 flow、`hysteria` 的 obfs、`tuic` 的 congestion 等 connection-affecting 参数被解析进 sealed payload，却**从不进入 identity_hash**。后果：两个仅 cipher 不同（实际不可互通）的 ss 节点，因 server/port/password 相同而算出**相同** identity，命中 `nodes.identity_hash` 唯一约束，后抓取者静默覆盖前者。
- **Root cause**：`crates/vproxy-adapter/src/lib.rs` 与 `crates/vproxy-adapter/src/uri.rs` 构造 `NormalizedNode` 时统一填 `network_options: None`，缺少从原始配置提取连接参数的逻辑。
- **Fix**：
  - 新增 `crates/vproxy-adapter/src/connection.rs::connection_options(protocol, obj)`，按协议提取 connection-affecting 参数，**明确排除** display-only（`name`/`tag`）与 source metadata（`source_id`/`fetch_run_id`/`raw_config_reference`）。
  - `from_clash` / `from_singbox` 构造时填 `network_options`；`parse_uri_list` 出口对 URI 节点从 `raw_config_reference` 回填（覆盖 URI 方言路径）。
  - v1 canonical 公式不变，因此 v2 只是"开始真正填充 network_options"的纪元。
- **三类字段明确**：
  - *connection identity*：protocol、server、port、主凭据、transport、tls、connection options（cipher/alterId/flow/obfs/congestion/peer/version/ports）。
  - *display-only*：`display_name`（改名不改身份）。
  - *source metadata*：`source_context`（source_id/fetch_run_id）、`raw_config_reference`（哪个源产出 / 原始文本，不参与身份）。
- **Regression tests**：
  - `connection::tests::ss_cipher_is_connection_affecting`、`display_and_source_fields_are_excluded`、`dialect_field_names_normalise`、`no_extra_options_returns_none`。
  - `tests::same_endpoint_different_cipher_is_a_different_identity`（参数不同、endpoint 相同的冲突测试）。
  - `tests::different_sources_same_node_same_identity`（不同 source 含同一节点不重复合并）。
  - `tests::plain_node_keeps_v1_identity`（无额外参数节点保持 `network_options=None`，hash 不变）。
- **Evidence**：`cargo test -p vproxy-adapter --lib` → **25 passed; 0 failed**（含上述新测试）。
- **Residual risk**：无。

### P1-1b 指纹 v2 迁移与旧数据重建（确定需求）
- **Issue**：canonical 公式未变，但 v2 开始填充 `network_options`，使**新抓取**节点的 hash 与旧库中 v1 节点（`network_options` 为空时算的 hash）不同 → 同一节点被当成新节点重复入库。需迁移重建旧数据。
- **Root cause**：`CURRENT_FINGERPRINT_VERSION` 未升版；旧节点 `fingerprint_version=1` 的 hash 用空 network_options 计算。
- **Fix**：
  - `domain::fingerprint`：`CURRENT_FINGERPRINT_VERSION=2`，新增 `LEGACY_FINGERPRINT_VERSION=1`，文档说明 v2 仅是填充纪元。
  - 新增 `vproxy_adapter::reparse_raw_node(raw, ctx)`：从存储的 `raw_config_reference` 重建单节点（先 Clash 后 sing-box 方言）。
  - 新增 `apps/worker/src/fingerprint_v2.rs::rebuild_fingerprint_v2(pool)`：扫描 `fingerprint_version<2` 的节点，从**解密的 `node_payloads`** 还原配置（迁移 0012 已清空 `raw_config_reference`，配置在加密 payload 里），重新解析→stamp→写回新 hash+v2。
  - worker 启动时自动跑（`PHLOGO_FINGERPRINT_V2_REBUILD=0` 可跳过）；**幂等**（只扫 `<2`，重跑只处理上次未达的行）且**中断安全**（逐行更新，崩溃后下次重启续跑）。
  - 无 payload / 不可解密 / 无法解析的行**跳过并计数**，不静默丢数据；新 hash 与其他行冲突（v2 正确合并两个 v1 身份）时跳过计数，不覆盖他行。
- **Regression tests**：`apps/worker/tests/fingerprint_v2.rs`
  - `rebuild_recomputes_v2_hash_and_is_idempotent`：v1 节点 → 重建 → 版本变 2、hash 变化、等于新解析 hash；二次运行 `scanned=0`。
  - `rebuild_skips_node_without_payload`：无 payload 行跳过、保持 v1、不崩溃。
- **Evidence**：全量门禁 `cargo test --workspace`（见下方门禁结果）。
- **Residual risk**：迁移 0012 之前落库、且无 payload 的历史行无法在本迁移重建，需各源重新抓取才会补上（已在跳过计数中可见）。
- **Commit**：本提交。

### P1-2 SSRF：DNS 校验与连接不一致（确定缺陷，严重）
- **Issue**：`crates/fetch/src/lib.rs` 的 `fetch()` 用 `ssrf::guard()` 解析 DNS 校验后返回 `()`，随后 `client.get(&next)` 由 reqwest **再次解析 DNS**。校验与连接两次解析之间存在 TOCTOU —— DNS rebinding 可在校验时返回公网 IP、连接时返回私网/元数据 IP，绕过 SSRF。且 `guard()` 丢弃了已校验 IP 集合，无法把连接固定到它。
- **Root cause**：`guard()` 只校验、不返回已校验 IP；reqwest 默认自行解析 host。
- **Fix**：
  - `ssrf.rs` 新增 `resolve_and_guard_with(url, allow, resolver)`：解析一次、**EVERY** 地址都必须通过（混合回答 fail-closed），返回 `(host, port, validated_ips)`；新增 `default_resolver`。
  - `fetch_with_resolver()` 用 reqwest `.resolve(host, SocketAddr::new(ip, port))` 把连接**固定到已校验 IP**，杜绝二次解析；每跳重定向都重新解析+重校验+重固定。
  - 特殊地址覆盖扩充：IPv4 保留段（0/8、100.64/10、192.0.0/24、198.18/15、224/4、240/4）+ IPv6（::1、fe80::/10、fc00::/7、2001:db8::/32、100::/64、64:ff9b:1::/48）；`check_ip` 把 IPv4-mapped IPv6（`::ffff:a.b.c.d`）规范化为 IPv4 判定，不再一刀切拒绝。
  - 可注入 resolver（泛型 `Fn(String,u16)->Fut`）使 rebinding/混合 DNS/解析失败都能单测。
  - `fetch()` 保留原签名，改用 `fetch_with_resolver` + `default_resolver`。
- **Regression tests**（`cargo test -p fetch` **11 passed; 0 failed**）：
  - `connection_is_pinned_to_validated_ip`：URL host 是无法真实解析的别名，resolver 返回 mock IP，pin 后请求成功 —— 证明连接用已校验 IP、无二次解析（rebinding 防护）。
  - `mixed_dns_answer_with_one_private_ip_fails_closed`：混合回答含私网 IP → 整请求拒绝。
  - `dns_failure_surfaces`、`validated_ips_are_returned_for_pinning`。
  - `ipv4_mapped_ipv6_is_judged_as_ipv4`、`blocks_dangerous_and_allows_public`（扩充特殊地址）。
  - 既有 `redirect_to_metadata_blocked` / `metadata_literal_blocked` / `response_too_large` / `timeout_hit` 仍通过。
- **Residual risk**：无（已校验 IP 集合固定连接；重定向逐跳重验）。
- **Commit**：本提交。

### P2-06 明确管理前端交付边界（文档修正）
- **Issue**：`README.md` line 63 把「管理 API + Web 前端（Vben）」、line 104「web/vben-admin 管理前端」列成**既有能力**，但 `web/vben-admin/` 只有 `openapi-ts.config.ts` + `src/{api,router,views}` 片段，**缺 `package.json` / `vite.config` / `index.html` / 锁文件**，无法独立构建；`deploy/web-dist/index.html` 是占位页。部署拓扑验证中也确认 `COMPOSE_PROJECT` 下 caddy 服务的是占位页。
- **Fix**：README 改为诚实表述——**管理 API 开箱即用**（各路由已实现）；管理页源码**未打包**成可构建工程，当前不随部署交付可用 UI；将 UI 纳入交付需另开实现任务补齐 Vben 工程。
- **Residual risk**：UI 尚未交付（未实现功能，如实标注）。
- **Note**：本修订与 01/02/03 卡并行，仅改 README，不与任何 subagent 写作用域重叠。

### P2-07 订阅热路径测量结论（只测量，不改代码）
- **测量工具**：`apps/curse/tests/subscription_hotpath.rs`（确定性合成数据，一次性库，测后清理）。
- **被测路径**：`apps/curse/src/handlers/subscription.rs::load_nodes` —— 一次 `SELECT` 读取**全部** `Linked` 节点 + `np.nonce`/`np.ciphertext`，随后对**每一个**都解密，再执行档案筛选。
- **实测（n=300，单节点合成库）**：

| 场景 | 读行数 | 解密数 | 档案命中 | 延迟 |
| --- | ---: | ---: | ---: | ---: |
| 严格档案（前缀只匹配约 1/30） | 300 | **300** | 111 | 44.5 ms |
| 宽松档案（全部命中） | 300 | **300** | 300 | 42.1 ms |

- **可见的浪费**：解密数与读行数**恒等于全表 Linked 数**，与档案严格程度无关——严格档案多解了 189 个最终被丢弃的载荷。
- **收益判断（诚实）**：在 300 节点规模下，两种档案的总延迟仅差 ~2.4 ms，**未观察到可复现的显著收益**；瓶颈在「全表 LEFT JOIN + 全量解密」的整体成本，而不是可提前剪枝的筛选位置。
- **结论**：**本卡只提交测量结论，不做优化**（符合卡内约定「先测量，不承诺改代码；若没有可复现收益，只提交测量结论」）。若将来节点规模显著增大，可考虑把不依赖载荷的条件（region / health / score）下推到 SQL 前置过滤——但须保持与现有评分/地区/健康语义一致，且不得在配额抽样前截断候选。
- **Residual risk**：无代码改动；测量未覆盖大规模（>1e3）与并发场景。

### P0-01 备份可恢复、失败不伤线上数据（确定缺陷，严重）
- **Issue**：`scripts/backup.sh` 只 `pg_dump phlogo`，但 `deploy/compose.yaml` 的队列在**独立库** `phlogo_jobs`——备份**不含队列**，恢复后已派发/进行中的任务全丢。`scripts/restore.sh` 在校验输入**之前**就执行 `down -v`：一个坏归档即可摧毁线上实例与卷。
- **Root cause**：备份脚本按单库假设编写；恢复脚本把「销毁」放在「校验」之前。
- **Fix**：
  - 备份产物改为目录 `<OUT>/{manifest.txt, phlogo.dump, phlogo_jobs.dump}`（两份 `-Fc`）。先写 `.partial` 暂存，**两份都通过 PGDMP magic + size + sha256** 才 `mv` 发布；任一失败 → 非 0、不发布、不覆盖已有输出。
  - 写入暂停：检测并 `compose stop curse worker`，dump 前**验证确实已停**（仍运行则中止），EXIT trap 无论成败都恢复；manifest 如实记录 `writes_paused=`（verified / none-detected / unknown-detected / no）四态。
  - 恢复：**纯宿主端先行校验**（manifest 格式、恰好两份归档、存在性、大小、sha256、PGDMP magic），失败即非 0 且**零 compose 调用、卷不变**；通过后才在**独立 compose 项目 + 独立命名卷**内先 `pg_restore -l` 只读校验再写入；失败只 `down`（**不带 -v**，卷保留）。**无任何路径会 stop/down -v/切换源实例**。
  - 文档：写明两份 dump 是**两个独立快照、非跨库事务快照**、暂停语义、`PAYLOAD_KEY` 须单独保管与同钥匙恢复方法、切换实例的前置条件。
- **Regression / Evidence**：
  - `bash -n` 两脚本通过。
  - 宿主端自测（stub podman 模拟 compose）**37 断言全过**：缺失/截断/错误/非PGDMP/缺 manifest/单归档 manifest 全部非 0 且**零 compose 调用**；目标项目 ≠ 源；全程无 `down -v`；两库都恢复；`pg_restore -l` 先于写入；已存在 OUT 不覆盖；第二份失败则不发布且写入服务仍被重启。
  - 校机**真机 Postgres 往返**：真实 `pg_dump -Fc` 两份（2412 B / 1836 B）→ `pg_restore -l` TOC 显示 `sources`/`nodes` 与 `apalis.jobs` → 恢复到新库 → 回读 `queue_jobs=1`、`job_id=job-card01-0001`、`job_status=Pending`；一次性库已删、无残留。
  - 真实归档喂改后 `restore.sh`：合法→`backup validation OK`；截断→`size mismatch … 800 != 2412`；换错→size mismatch；缺归档→`missing archive`，均 rc=1 且在 compose 前退出。
- **未验证（不计为通过）**：真机 compose 集成（`stop`/`start`、隔离项目起栈、卷隔离、落库）与**验收级 HTTP `/sub` 下载证明**——本机无 docker、podman VM 仅 2 GiB；留待 CI（卡 05）。
- **Commit**：`9b2f445`。

### P0-02 删除 DSN 日志（确定缺陷，敏感信息泄露）
- **Issue**：`apps/worker/src/main.rs` 启动事件 `tracing::info!(jobs = %jobs_dsn, …)` 打印**完整队列 DSN**（user/host/port/password）；多处启动失败用 `.expect()`，把未脱敏错误直接打到 stderr。`crates/observability/src/redact.rs::RedactionLayer` 只**告警**、不改写事件。
- **Root cause**：调用点直接把 DSN 作为日志字段；错误路径未经统一脱敏；文档把「检测」错说成「全局改写」。
- **Fix**：
  - 启动事件只记**数据库名** `jobs_database`，连接信息不再进输出。
  - `config` / `database.connect` / `database.migrate` / `jobs.connect` / `jobs.migrate` 全部改走 `startup_failure(stage, dsn, err: &dyn Display)`：错误文本先 `redact_dsn_in_text` 再记日志并作为退出错误返回，`stage` 保留失败类别。
  - 新增 `redact_dsn_in_text` / `dsn_database_name`，`SECRET_FIELD_NAMES` 增加 `dsn`；订正 `RedactionLayer` 与模块文档的「全局自动脱敏」错误表述（tracing Event 不可变，只能检测）。
- **Regression / Evidence**（校机，一次性 PG role `card02probe`，唯一凭据 `C02-Unique-Pw-7f3a91d4`，用后即删）：
  - 正常启动真实 stdout：`{"level":"INFO","fields":{"message":"worker started …","jobs_database":"card02_jobs"}}` —— **无 user/host/port/password**。
  - 库不存在失败：`{"level":"ERROR","fields":{"message":"worker startup failed","stage":"database.connect","error":"… database \"card02_absent\" does not exist"}}` + stderr `Error: …`。
  - 无法建连：`stage=database.connect`，`error=pool timed out while waiting for an open connection`。
  - 4 个场景断言 `secret_present=False`；`cargo build/check/clippy(-D warnings)/fmt` 全 0；`-p worker --bin worker` 3 passed、`-p observability` 10 passed。
- **未验证（不计为通过）**：**密码认证失败**类别未真实触发（校机 PG 为 trust 认证，错密码仍连上），仅由单测覆盖；修复前旧输出未做对照抓取。
- **Commit**：`86f5bd3`。

### P1-03 订阅模板贯通写入与下载（确定缺陷）
- **Issue**：`apps/curse/src/handlers/format_config.rs` 保存了 clash/singbox 模板与 base64 separator，但订阅下载路径从不读取——`crates/distribution/src/subscription.rs` 恒用内置模板，base64 分隔符在下载端被忽略。管理端配置**写了不生效**。
- **Root cause**：渲染入口未把「格式 + 对应配置」作为输入；`template_of` 未接入 `sub()`；`template_of` 用 `.ok()` 吞掉 DB 错误。
- **Fix**：
  - `distribution` 新增 `RenderConfig {clash_template, singbox_template, base64_separator}`（`Default` = 内置模板 + `"\n"`）；`render_subscription_with_config(nodes, profile, …, format, config, sponsor)` 把格式与配置作为**显式输入**，渲染仍是**纯函数**（不查库）。旧入口保留为走默认配置的包装，既有调用方不变。
  - `output::base64_subs_with_separator()` 新增；`base64_subs()` 以 `"\n"` 委托。
  - `format_config::{stored_config, stored_template, base64_separator, render_config}` **只查当前格式那一行**；无行 → 默认；`template_of` 返回 `Result`，**DB 错误上抛为 500**，不再伪装成「无覆盖」。
  - `subscription::sub()` 渲染前加载配置并显式传入。**档案筛选、配额、token 语义、`Cache-Control: no-store` 均未改动**（`every_sub_response_is_no_store` 仍通过）。
- **Regression / Evidence**：新增 `saved_format_configs_reach_the_subscription_output`，经管理 API 写入后断言：YAML 自定义组 `CUSTOM-GROUP` 保留且含选中节点；JSON 自定义 `CUSTOM-SELECTOR` 保留、outbounds 非空且含选中节点；Base64 解码后出现自定义分隔符 ` ;; `；非法更新返回 400 且不覆盖原配置；未配置仍输出默认。校机：`cargo check` 干净、`-p distribution` **45 passed**、`subscription_render` **4 passed**（一次性 PG 集群，独立端口/目录，用后停止并删除）。
- **未验证（不计为通过）**：「DB 故障 → 500」的自动化用例未写（需在共享测试库改表结构，会与并行测试互扰）；该语义由 `Result` 逐层上抛实现并经编译/clippy 验证，**未有集成测试证明**。
- **Commit**：`76f7f1b`。

### P1-04 Fetch 派发可恢复、重投不重复对账（确定缺陷）
- **Issue**：`apps/worker/src/fetch_job.rs::enqueue_due_sources` **先**更新业务库 `sources.last_fetched_at`，**再**向独立库 `phlogo_jobs` 推任务。推送报错可以回滚，但**进程退出**不能——留下「已 stamp 但无 job」的源，永久漏派发。且 `handle_fetch` 不返回错误，部分数据库失败只被记录日志或被吞掉。
- **Root cause**：派发意图（intent）不持久；业务库与队列库之间没有可恢复的中间状态；运行侧无运行身份（run_id）用于去重与 fencing。
- **Fix**（三步）：
  1. **新迁移 0018**（未修改任何已发布迁移）新增 `source_fetch_dispatches`：`run_id` 为主键=稳定身份；`push_state`（pending/pushing/enqueued/exhausted）；`attempts` 既是重试计数又是 **fencing token**（迟到的推送者只有在计数仍等于其 claim 值时才能标记）；`visible_at` 为 pushing 的围栏期限；恢复索引。迁移注释明确 `last_fetched_at` 的既有语义**不变**（「调度器上次**派发** fetch 的时刻」，不是推送成功、也不是抓取完成）。
  2. **派发**：`claim_due_sources` 在**一个业务库事务**里同时 stamp `last_fetched_at` 并插入 dispatch 行——崩溃不再产生「已 stamp 无 job」。`dispatch_pending` 是**周期与手动共用**的推送机制，恢复 pending 行、围栏过期的 pushing 行、以及超过宽限期仍无 run 行的 enqueued 行，**始终用行里存的稳定 run_id** 重推。推送有界重试 3 次，失败排它地回 pending 或置 exhausted（对运维可见）。手动触发不 stamp、不等周期。
  3. **运行侧**（`fetch_loop.rs`，正规化为 lib.rs 顶层模块）：`run_fetch_once` 以 `source_fetch_runs.id = job.run_id` 作 fence，**业务写入与同一 run_id 的完成标记在同一事务提交**；`INSERT … ON CONFLICT DO NOTHING` 选出唯一赢家，重投为 no-op，业务效果**至多生效一次**。基础设施错误有界重试 3 次；失败整事务回滚，replace 的映射删除不留半状态、不丢旧节点关联。
  - 明确**不承诺**跨两库 exactly-once：允许重投，业务结果至多一次。
- **Regression / Evidence**（校机 rust 1.99.1，全新一次性双库）：`cargo fmt --all --check` **0 diff**；`cargo clippy --workspace --all-targets -- -D warnings` **0 error**；`cargo test --workspace` → **235 passed / 0 failed / 55 组**。新增 `apps/worker/tests/fetch_dispatch.rs` 6 例：① 推送后崩溃未 ack；② 两个调度器并发处理同一到期源；③ 同一 job 重投；④ 对账写入失败（在完成标记处注入临时触发器，断言**旧映射不丢**、无完成标记、重试只生效一次）；⑤ 手动触发不等周期；⑥ 推送有界重试。`fetch_schedule.rs` 原「push 失败回滚 stamp」按新语义改写为「stamp 保留 + 留下 pending dispatch + 下次用活队列重推**同一 run_id**」。
- **Residual risk**：dispatch 表未做定期清理（已完成的 enqueued 行保留作审计轨迹），作为后续项；「真机 compose 下的进程 kill 恢复」由 CI（卡 05）覆盖。
- **Commit**：`c24e551`。

### P1-05 在 CI 验证真实订阅闭环（缺口：此前无端到端证明）
- **Issue**：`.github/workflows/ci.yml` 的 smoke job 只起 `postgres curse caddy`，**不运行 worker**——因此「抓取 → 测活 → 档案选取 → token 下载」这条真实闭环从未被任何自动化证明。已有 `apps/worker/tests/check_wiring.rs` 只用 MiaoSpeed WebSocket 对端测单点，不覆盖全链路。
- **Root cause**：CI 场景缺 worker 消费者；外部测活对端是私有镜像，CI 无法拉取，导致「完整栈」一直被回避。
- **Fix**（提交 `f7cdbad`）：
  - 新增 `subscription-loop` job（`timeout-minutes: 25`）：构建镜像后一次性起 `postgres curse caddy` + **worker**；用 host 侧 **mock WebSocket 测活对端**（唯一被替换的外部依赖）替代私有镜像；通过 `scripts/ci/ci-loop.override.yaml` 给 worker 加 `host.docker.internal:host-gateway` 以便回连 runner 端口，并设 `PHLOGO_FINGERPRINT_V2_REBUILD=0` 缩短启动。
  - 场景（`scripts/ci/subscription_loop.py run`，纯标准库，608 行）：登录 → 经管理接口建**内联两节点 trojan 源** → `POST /fetch/trigger` → **有界轮询** fetch run 至 finished 且 node_count ≥ 2 → 轮询 `/nodes` 取得两个真实 UUID → 按 UUID 写测活规则（37 / -1）→ `POST /check/trigger` → 轮询取得注入延迟 → 建 `health=alive` 档案签发 token 下载 YAML（含 alive、不含 dead）→ 建 dead-only 档案再下载（含 dead、不含 alive）→ **吊销 token** → 同一 URL **断言 401**。每步记录 `STAGE: <name>`；全部等待均为对业务状态的**有界轮询**，无固定长 sleep。
  - 硬失败（**绝不跳过报绿**）：缺少/非 postgres/两 DSN 相同 → `exit 1`；worker 容器缺失或未运行 → `exit 1`；mock 未就绪 → `exit 1`。
  - 失败时 `if: failure()` 输出当前 STAGE + compose 与 mock 日志，经 `redact` 子命令**脱敏**；`if: always()` 的 teardown 终止 mock 并 `down -v` 清理一次性卷。
- **已做验证（仅静态，本机无 docker 且不能跑 Actions）**：`scripts/precheck_workflows.py` → **PASS**（23 个 `run:` 块，0 warning）；`scripts/py_precheck.py` → PASS；`ruff check` → PASS；overlay YAML 可解析；mock 的 WS 握手/掩码帧/终态帧往返通过；API 不可达时 fail-fast（退出码 1 + stage）。
- **未验证（不计为通过）**：**整条端到端链路**——真实 compose 拉起、worker 消费 Apalis、fetch/check 落库、两个档案的订阅筛选、吊销后 401。该 job 本身即为证据来源，**必须由真实 CI 运行证明**，静态检查不能替代。
- **Residual risk**：① 依赖 runner Docker 支持 `host.docker.internal:host-gateway`（ubuntu-latest 满足；若不可用则 worker 连不上 mock，轮询超时使 CI 失败，符合「不静默变绿」）；② worker 带 `restart: unless-stopped`，崩溃重启瞬间容器检查仍可能为 running，靠后续有界轮询拦住；③ 宿主 65432 端口被占用则 mock 就绪检查失败并明确报错；④ 订阅断言基于 YAML 中 server 主机名（`ci-alive.example`/`ci-dead.example`），依赖 `node_status` 由 check 正常写入；⑤ `.env` 仅在 CI checkout 中覆盖，未改本地 `deploy/.env`。
- **Commit**：`f7cdbad`。

### P0-03 真实 CI 抓出的生产缺陷：GET /nodes 恒 500（COLS 漂移）
- **发现方式**：卡 05 的 `subscription-loop` CI job 首次运行（`f7cdbad` / run `46627040634`）——**登录 ✅、建内联源 ✅、触发抓取 ✅、抓取完成 `node_count=2` ✅**，随后 `wait-nodes` 阶段失败：`HTTP 500: no column found for name: membership`。这是在此之前**所有 235 个测试都全绿**却真实存在的接口缺陷。
- **Root cause**：`crates/database/src/repositories/node.rs` 的 `COLS` 只选了 8 列，但 `NodeRow` 有 10 个字段——`membership` / `orphaned_at` 由**迁移 0003** 加入，`COLS` 从未同步更新。`NodeRepository::list()` 与 `get()` 因此**每次**都在 sqlx `FromRow` 阶段失败，导致 `GET /api/v1/nodes` 与 `GET /api/v1/nodes/{id}` 在真实部署中完全不可用。**没有任何测试覆盖这两个方法**，所以单测/CI 测试一路绿灯。
- **Fix**（提交 `4785a5f`）：`COLS` 补齐 `membership, orphaned_at`，并在 `crates/database/tests/pg_crud.rs` 新增 `node_list_and_get_map_all_row_fields` 覆盖 `list()` / `get()` 与迁移 0003 默认值。
- **回归测试非空的证明**（关键，不能只写「测试通过」）：**临时把 `COLS` 还原成修复前形式**后重跑，该测试**失败**并复现 CI 的原始错误 `no column found for name: membership`（`EXITCODE=101`）；恢复修复后通过。这证明测试确实能抓住这个 bug，而不是空断言。
- **Evidence**：校机 `cargo fmt --all --check` 0 diff；clippy `--workspace --all-targets -D warnings` 0 error；`cargo test --workspace`（全新一次性双库）**236 passed / 0 failed / 55 组**（比修复前多 1 个新测试）。
- **Residual risk**：无已知残留；此缺陷的外露依赖真实端到端调用，现已由卡 05 的 CI job 持续覆盖。
- **Commit**：`4785a5f`（共同作者 `OPaimon`）。

### P1-05 后续：真实 CI 结果（最终证据）
- 提交 `4785a5f` 的 CI run **`46644173504` → `conclusion: success`**，`gh run watch --exit-status` 返回 0；**6 个 job 全部 success**：
  - `fmt + clippy` ✅
  - `workspace tests (postgres)` ✅
  - `cargo deny` ✅
  - `docker build + compose config` ✅
  - `clean-room stack up + API smoke` ✅
  - **`real subscription loop (api + worker + postgres + apalis)` ✅**
- 这证明卡 05 的端到端场景（内联源 → fetch → check → 两档案订阅筛选 → token 吊销 401）**在真实 CI 上跑通**，而不只是静态检查。
- 同时，卡 01 的「隔离环境恢复后读到预置队列任务 + 原密钥/预置 token 下载含节点订阅」这一**备份恢复专属验收**仍未由此 job 覆盖——它验证的是正常栈的订阅闭环，不是恢复出来的栈；该项保持「未验证」，不可因为 05 通过就记为通过。

### 缺口闭合：卡 08/09/10/11（第四轮补测）

上一轮 7 张卡代码全部合并、CI 全绿，但留下 4 个**验收缺口**。本轮按卡补测，全部由真实证据闭合（除明确标注外）。

#### 卡 08 · P0 备份恢复的 compose 级验收（闭合卡 01 唯一缺口）
- **缺口**：卡 01 只做到宿主端 37 断言 + 真机 `pg_dump/pg_restore` 往返；「有效备份在**隔离环境恢复后**读到预置队列任务 + 用原密钥/预置 token 下载含节点订阅」未证明。卡 05 验证的是**正常栈**，不能顶替。
- **实施**（`649b3d3`）：新增 `backup-restore` CI job + `scripts/ci/backup_restore_verify.py`（标准库，seed/snapshot/compare/assert-queue/assert-sub/redact）。流程：起一次性源栈（postgres/curse/caddy/worker）→ 真实 API 播种（内联源、fetch、节点、按 source UUID 标记的 apalis FetchJob、token）→ `backup.sh` → 断言 manifest + 两份 PGDMP → **三个负例**（截断/缺失/交换）断言 `restore.sh` 非 0 且**源容器与卷未变** → **正例**恢复到独立项目（独立命名卷 + 原 `PAYLOAD_KEY`，只起 postgres/curse 避开 21380）→ 隔离库回读 apalis job（**非行数比较**）→ compose 网络内带 PROXY v1 头请求 `/sub`，断言正文含预置节点。
- **失败与修复**：首跑（run `46863778684`）job 在 `assert two PGDMP archives` 失败，根因是 `scripts/runtime.sh` **podman-first** 探测——runner 有 `podman` CLI 但**无 daemon**，`podman compose version` 仍成功，导致 `podman compose exec` 连 `podman.sock` 失败。修复（`9f7f0b2`）：新增 `PHLOGO_CONTAINER_RUNTIME` 显式覆盖（`podman|docker`，非法值硬报错），默认 podman-first 不变；该 job 导出 `docker`。
- **Evidence**：CI run **`46868231605` → success**，**7 个 job 全绿**，含 `two-db backup -> isolated restore proof` ✅。`bash -n` 三脚本通过；workflow precheck PASS（39 块 0 warning）；`runtime_cmd` 覆盖行为实测正确。
- **Residual risk**：负例的「源不变」按容器/卷名比较，不比卷内字节；隔离栈依赖 `curl --haproxy-protocol` 被 curse 接受（CI 已实测通过）。

#### 卡 09 · P1 fetch 派发在真机 compose 下 kill 后可恢复
- **缺口**：卡 04 用一次性双库 6 个故障注入测试覆盖了「push 后崩溃未 ack」等，但**真机 compose 的进程 kill** 未做。
- **实施**（`afb2017`）：`scripts/ci/subscription_loop.py` 新增**默认 OFF** 的 `kill-recovery` 场景（新子命令 / `run --kill-recovery` / `PHLOGO_CI_FETCH_KILL_RECOVERY=1` 三种激活，均默认关，原 `run` 行为用 monkeypatch 验证不变）。流程：建内联源 → 有界轮询确认 `source_fetch_dispatches` 已落库且 run 未完成 → `docker update --restart=no` + `docker kill` → 重启 → 断言 1 条 finished run、2 条 `node_sources`、每 server 恰好 1 节点（**不重复对账**）。
- **Evidence（仅静态）**：`py_precheck` PASS（4 循环/978 行）、`ruff` PASS、AST OK、纯函数与激活门 smoke PASS。
- **未验证**：**真机 compose kill/recovery 未运行**——默认 OFF 且 CI 的 `run` step 未设该 env，故本轮 CI 未执行此场景。启用需在 `.github/workflows/ci.yml` 的 `run real subscription loop` step 加一行 `PHLOGO_CI_FETCH_KILL_RECOVERY: "1"`（属后续工作，未做）。

#### 卡 10 · P0 密码认证失败类的真实日志验证
- **缺口**：卡 02 的 4 个真实场景已验，但**密码认证失败**未真实触发（校机 PG 为 trust 认证）。
- **实施**（`e138bfa`）：新增 `apps/worker/tests/startup_auth_failure.rs`，由 `PHLOGO_TEST_PG_AUTHDIR` 指向一个 `scram-sha-256` 的一次性集群；用**错密码**起真实 worker 二进制，捕获 stdout+stderr 断言。
- **Evidence（真机触发，非单测）**：一次性 `initdb` 集群（端口 55450，角色 `card10_authr`，凭据 `card10-wrong-pw-4d7b1e93`，用后集群与角色删除）。真实 JSON：
  `{"level":"ERROR","fields":{"message":"worker startup failed","stage":"database.connect","error":"error returned from database: password authentication failed for user \"card10_authr\""}}`，stderr 同文本，退出码 1。三条断言成立：**唯一凭据在 stdout+stderr 出现 0 次**；失败类保留 `stage=database.connect` 且**不含** `does not exist` / `timed out`；不含 `worker started`。正对照（用角色自身密码连接成功）证明集群确为密码认证。`cargo test -p worker --test startup_auth_failure` **3 passed / 0 failed**；fmt/clippy 干净。
- **未验证**：**未接入 CI**（workflow 不在该卡写范围）；不设 env 时测试走 skip 分支并打印明确原因，但 Rust 汇总仍计为 passed——已在文件与提交信息中如实标注，**不视为 CI 已验证**。仅覆盖 `database.connect` 一个 stage。

#### 卡 11 · P1 DB 故障返回 500（不被伪装成「无覆盖」）
- **缺口**：卡 03 的该语义只有编译/clippy 验证，无集成测试。
- **实施**（`68b7f25`）：`apps/curse/tests/subscription_render.rs` 增加 `db_failure_in_format_config_is_500_not_no_override` 与 `hidden_format_configs_guard_restores_from_drop`。用**已提交的** `ALTER TABLE ... RENAME` 隐藏表（池内所有连接可见），断言 `/sub` 返回 **500**、正文含 `format config`、**不含**默认模板标记与节点名（证明未回退默认）、`Cache-Control: no-store` 保持；恢复后同一 URL 回到 200。Drop 守卫保证 panic 也回退。
- **Evidence**：一次性集群（端口 55444，库 `phlogo_card11`，用后删除）：`cargo test -p curse --test subscription_render -- --test-threads=1` → **6 passed / 0 failed**；PG 日志坐实故障命中目标查询：`ERROR: relation "format_configs" does not exist ... SELECT config FROM format_configs WHERE format=$1`。clippy 干净。
- **未验证**：`.json`/`.base64` 的故障路径（共用 `stored_config`）未逐格式实测；Drop 的 panic 解栈路径未用真 panic 触发；仅校机 Windows GNU + PG 18.6。

#### 本轮集成门禁与 CI
- 校机（rust 1.99.1）：`cargo fmt --all --check` **0 diff**；`cargo clippy --workspace --all-targets -- -D warnings` **0 error**；`cargo test --workspace`（**全新一次性双库**）**241 passed / 0 failed / 56 组**（上轮 236/55，+5：卡 11 两例、卡 10 三例）。
- CI：`68b7f25` 首跑（run `46863778684`）新 job 失败 → 修复 `9f7f0b2` → run **`46868231605` success**，**7 job 全绿**。
- 提交均带 `Co-authored-by: OPaimon <62583707+OPaimon@users.noreply.github.com>`。

### 缺口闭合（第三轮）：卡 09 / 卡 10 接入真实 CI
上一轮两卡代码就绪但**从未在 CI 执行**（卡 09 默认 OFF、卡 10 走 skip 分支）。本轮把两者真正接进 CI，并在过程中修掉两个只有真实运行才会暴露的问题。

#### 卡 09 · 真机 compose kill/recovery（已由真实 CI 证明）
- **首次启用即失败（run `46904280389`）**：`FAILURE: ScenarioError: fetch finished before the worker could be killed; cannot prove dispatch recovery`。原实现是**竞态**——触发抓取后试图在 dispatch→fetch 窗口内 kill worker，而 inline 源抓取仅约 0.1 s，跑完才轮到 kill。
- **改为确定性故障注入**（`0f74e65`）：先 `docker update --restart=no` + `docker stop` **停掉 worker** → 在停机期间建内联源 → 把源标记为 not-due（`last_fetched_at=now()`），使周期 `claim_due_sources` 重启后**不会**再建第二条 dispatch → **注入一条已提交但从未推送的 dispatch 行**（`push_state='pending'`，带已知 `run_id`，正是卡 04 覆盖的崩溃窗口）→ 重启 worker → 断言其 `dispatch_pending` 恢复该行，且该 `run_id` 最终**恰好 1 条 finished run**（至多生效一次）。全程有界轮询，无固定 sleep。
- **Evidence**：run `46908124447` 的 `real subscription loop` job（含 kill-recovery step）**success**；run `46910101753` 同样 success。
- **遗留**：该场景证明的是**已提交未推送**这一崩溃窗口的恢复；「推送成功但未确认即退出」窗口由 `apps/worker/tests/fetch_dispatch.rs` 的故障注入测试覆盖（一次性双库），未在真机 compose 单独复现。

#### 卡 10 · 密码认证失败日志脱敏（已由真实 CI 证明）
- **接入方式**（`2ac1c5e`）：新增 CI job `postgres-auth-failure-log`。`services:` 方式无法把宿主机数据目录暴露给测试（测试要从目录里读 `port` 与 `pg_hba.conf`），故在 job 内 `initdb` 一个**一次性 scram-sha-256 集群**、建 `card10_authr` 角色与 `card10_authdb` 库，导出 `PHLOGO_TEST_PG_AUTHDIR/ROLE/DB` 后跑测试；**日志中出现 `skip:` 即判定失败**，保证「跳过」永远不会被报成绿。
- **两次真实失败与修复**：
  1. `listen_addresses = 127.0.0.1` 未加引号 → postgres 配置解析失败 → `pg_ctl: could not start server`（`4f09503` 修复：加引号并在失败时打印 `server.log`）。
  2. Debian 包的默认 `unix_socket_directories` 指向 `/var/run/postgresql`，runner 用户无权写 → `FATAL: could not create lock file "/var/run/postgresql/.s.PGSQL.55450.lock": Permission denied`（`4f09503` 修复：改指 `/tmp`）。
- **Evidence（真实 CI，run `46910101753` → success，8 job 全绿）**：真实 worker 启动输出
  `{"level":"ERROR","fields":{"message":"worker startup failed","stage":"database.connect","error":"error returned from database: password authentication failed for user \"card10_authr\""}}`，stderr 同文本，退出码 1；`test result: ok. 3 passed; 0 failed`，**无 `skip:`**。即：唯一凭据未出现在输出、失败类别可辨认、跳过被硬失败挡住。

#### 本轮 CI 与门禁
- CI run `46910101753` → **success**，**8 个 job 全绿**：`fmt + clippy`、`workspace tests (postgres)`、`cargo deny`、`docker build + compose config`、`clean-room stack up + API smoke`、`real subscription loop (api + worker + postgres + apalis)`（含 kill-recovery）、`two-db backup -> isolated restore proof`、`password-auth failure log redaction`。
- 流程中真实抓到的三个问题（podman-first 探测、race、socket 权限）均由 CI 暴露并修复，非静态检查所得。
- 提交：`2ac1c5e`（接线）、`0f74e65`（确定性重写 + 引号修复）、`4f09503`（socket 目录），均带 `Co-authored-by: OPaimon <62583707+OPaimon@users.noreply.github.com>`。
