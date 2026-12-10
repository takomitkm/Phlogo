# CURRENT-ARCHITECTURE — PhlogoGnosis 裁剪前架构

> 生成阶段：Phase 1（只读盘点）。所有结论均来自当前 `main` 的源码、`cargo metadata` 与命令输出。
> 本项目在文档中统一称 **PhlogoGnosis**；代码中的真实 crate 名、路径、环境变量名保持原样。

## 基线

- branch：`main`（从 `archive` 的 `24dcf50` 分出；本阶段开始时 HEAD 为 `cd3d542`，即 Phase 0 文档提交）
- 日期：2026-12-10（UTC+08:00）
- 工作区：干净（`git status --porcelain` 无输出）
- remote（`git remote -v`）：

```text
origin	https://github.com/takomitkm/Phlogo.git (fetch)
origin	https://github.com/takomitkm/Phlogo.git (push)
```

- `archive` 基线 SHA：`24dcf507caceb79bea0ce548a8afde778a73aa68`
- 新 `main` 起点 SHA：`24dcf507caceb79bea0ce548a8afde778a73aa68`；文档提交后 `cd3d542`

## 产品定位（旧）

当前代码是**免费订阅项目**：从互联网上的订阅源和节点源收集节点，经过解析、去重和测活后，
按地区与评分筛选，生成 Clash、Sing-box 或 Base64 订阅（README.md:12-14）。
上游 `openpaily/paily-core` 的三服务（paily-core / paily-fetch / paily-check）在本 Rust 重构中收敛为
`apps/curse` + `apps/worker` 一对进程（README.md:18-26）。

旧产品**不做**：通用网络路径测量、实时路径选择、宿主适配体系。这些属于下一阶段目标，本仓库当前没有实现。

## 进程与入口

| 进程 | 入口 | 启动方式 | 说明 |
|---|---|---|---|
| `curse`（API/管理面） | `apps/curse/src/main.rs:5` | `cargo run -p curse`，默认端口 21380（`crates/config/src/lib.rs:50`） | 加载配置 → 初始化 payload key → 连接并迁移业务库 → `router::build`（`apps/curse/src/router.rs:40`）→ Axum 监听；生产环境经 Caddy 以 PROXY protocol 进入 |
| `worker`（抓取/测活/清理） | `apps/worker/src/main.rs:37` | `cargo run -p worker` | 连接业务库 + `phlogo_jobs` 队列库 → 建 Apalis storage → 启动 fetch/check 两个 worker + 三个周期 tick（fetch 60s、cleanup 可配、check 按边界对齐） |
| `caddy`（唯一入口） | `deploy/Caddyfile` | `podman compose -f deploy/compose.yaml up -d` | 静态 UI + `/api/*`、`/sub/*`、`/health` 反代；21380 唯一宿主端口 |
| 管理面板 | `web/vben-admin/src/main.ts` | `pnpm build`，产物复制到 `deploy/web-dist/` 由 Caddy 托管 | Vue3 + Element Plus 自研外壳 |

## 核心数据流

以下按实测代码路径核对（不是 README 描述推断）：

1. **订阅源 / 节点源输入**：`sources` 表保存 `type=url` 或 `type=content`；管理 API 在 `apps/curse/src/handlers/source.rs`，上传入口 `source.rs:222`（10 MiB 上限）。
2. **Fetch**：worker 的 `FetchJob`（`apps/worker/src/fetch_job.rs:29`）经 Apalis 队列调度；`fetch_loop.rs:43` 的 `run_fetch_once` 读取 source → `type=content` 直接取内联内容，其余走 `fetch::fetch`（`crates/fetch/src/lib.rs:67`）。HTTP 抓取带 SSRF 防护、手动重定向逐跳检查、超时/大小限制（`crates/fetch/src/lib.rs:1-34`，`crates/fetch/src/ssrf.rs:133`）。
3. **解析 / 归一化**：`vproxy_adapter::parse_subscription`（`crates/vproxy-adapter/src/lib.rs:256`）解析订阅文本，输出 `domain::NormalizedNode`（`crates/domain/src/node.rs:45`），随后 `domain::stamp` 计算 `identity_hash`（`crates/domain/src/fingerprint.rs:194`）。
4. **去重 / 对账**：`registry::reconcile_fetch_result`（`crates/registry/src/reconcile.rs:33`）在事务中写节点与 `node_sources` 关系；`database::reconcile` 负责 `upsert_node_by_hash` / `link_node_source`（`crates/database/src/reconcile.rs:58`、`:94`）。
5. **测活**：worker `CheckJob`（`apps/worker/src/check_job.rs:56`）经 Apalis 调度，`run_check_once`（`check_job.rs:454`）解密节点载荷（`payload-crypto`，AAD=节点 id）后调用 `checker_miaospeed::MiaoSpeedAdapter::check`（`crates/checker-miaospeed/src/adapter.rs:205`），WebSocket 协议在 `protocol.rs`；结果经 `result::normalize`（`crates/checker-miaospeed/src/result.rs:36`）归一化并持久化到 `check_runs` / `node_check_results` / `node_status`（`crates/database/src/check.rs`）。
6. **评分**：`scoring::compute_score`（`crates/scoring/src/engine.rs:72`）按 `ewma-v1` 计算 EWMA 延迟/抖动/质量/速度分；`scoring::persist::compute_and_update_tag_scores`（`crates/scoring/src/persist.rs:17`）写 `node_scores`。
7. **筛选**：`filter` crate 解析类型化 Filter-AST（`crates/filter/src/parse.rs:77`）并生成参数化 SQL（`crates/filter/src/sql.rs:228`）；订阅渲染也走内存 `matches`（`crates/filter/src/eval.rs:47`）。
8. **分发**：`apps/curse/src/handlers/subscription.rs:205` 的 `/sub/:spec` 校验 token、解密 payload、按 profile 选节点；`distribution::render_subscription_with_config`（`crates/distribution/src/subscription.rs:164`）生成 Clash YAML / Sing-box JSON / Base64；输出逻辑在 `crates/distribution/src/output.rs`，URI 生成在 `crates/distribution/src/uri.rs`。
9. **清理**：`lifecycle::run_cleanup_cycle`（`crates/lifecycle/src/ops.rs:109`）按窗口退役/删除孤儿节点并清理 check 历史。

## crate 职责表

> 实测 workspace 成员 16 个（`cargo metadata --no-deps --format-version 1` 的 `packages` 长度）。
> 注意：目录 `crates/config` 的 package name 是 `app-config`，不是 `config`。

| crate（package） | 路径 | 类型 | 职责 | 入口/主要类型 | 证据 |
|---|---|---|---|---|---|
| `curse` | `apps/curse` | app | 管理 API、认证/限流、订阅分发、metrics、PROXY protocol | `src/main.rs`、`src/router.rs`、`AppState` | `apps/curse/src/router.rs:40`；32 个 `.route(` 调用 |
| `worker` | `apps/worker` | app | 抓取、测活、周期调度、指纹迁移 | `src/main.rs`、`CheckJob`、`FetchJob` | `apps/worker/src/main.rs:37`、`check_job.rs:56`、`fetch_job.rs:29` |
| `api-contract` | `crates/api-contract` | lib | utoipa 路径/模式契约 | `ApiDoc`、`paths2.rs` | `crates/api-contract/src/lib.rs:208`、`paths2.rs` |
| `checker-miaospeed` | `crates/checker-miaospeed` | lib | MiaoSpeed WebSocket 适配、协议签名、结果归一化 | `MiaoSpeedAdapter`、`SubmitRequest`、`CheckResult` | `src/adapter.rs:205`、`src/types.rs:22,42` |
| `app-config` | `crates/config` | lib | Figment 配置 + `PHLOGO_` 环境变量覆盖 | `Config` | `crates/config/src/lib.rs:10`、`:74` |
| `database` | `crates/database` | lib | SQLx 连接/迁移、节点与 source 仓库、check 持久化、payload 存取 | `PgPool`、`persist_check_run` | `crates/database/src/lib.rs:16,31`、`src/check.rs:58` |
| `domain` | `crates/domain` | lib | 归一化节点模型、身份指纹 | `NormalizedNode`、`compute_identity` | `crates/domain/src/node.rs:45`、`src/fingerprint.rs:172` |
| `distribution` | `crates/distribution` | lib | 选节点/配额/命名/订阅输出/URI | `Candidate`、`render_subscription_with_config`、`mihomo_yaml` | `src/lib.rs:20`、`src/subscription.rs:164`、`src/output.rs:20` |
| `fetch` | `crates/fetch` | lib | HTTP 抓取策略与 SSRF 防护 | `FetchPolicy`、`fetch`、`guard` | `crates/fetch/src/lib.rs:13,67`、`src/ssrf.rs:133` |
| `filter` | `crates/filter` | lib | Filter-AST 解析/求值/SQL 下推 | `FilterNode`、`parse`、`matches`、`to_sql` | `src/ast.rs:9`、`src/parse.rs:77`、`src/sql.rs:228` |
| `lifecycle` | `crates/lifecycle` | lib | 源/节点状态机、孤儿清理、检查历史清理 | `SourceStatus`、`run_cleanup_cycle` | `src/state.rs:7`、`src/ops.rs:109` |
| `observability` | `crates/observability` | lib | tracing 初始化、DSN/secret redaction | `redact_secret`、`redact_dsn_in_text` | `src/lib.rs:16`、`src/redact.rs:42,127` |
| `payload-crypto` | `crates/payload-crypto` | lib | XChaCha20-Poly1305 静态存储加密（对称 AEAD） | `PayloadKey`、`Sealed`、`aad_for` | `src/lib.rs:28,47,150-175` |
| `registry` | `crates/registry` | lib | 源/节点服务、对账、Sponsor 管理 | `ReconcileError`、`reconcile_fetch_result` | `src/reconcile.rs:33`、`src/sponsor.rs` |
| `scoring` | `crates/scoring` | lib | `ewma-v1` 评分与持久化 | `compute_score`、`ScoreParams` | `src/engine.rs:72`、`src/persist.rs:17` |
| `vproxy-adapter` | `crates/vproxy-adapter` | lib | 订阅/URI 解析为 `NormalizedNode`，输出 URI | `parse_subscription`、`uri_from_clash` | `src/lib.rs:256`、`src/uri.rs:100` |

## 存储与迁移

- 数据库类型：PostgreSQL（`sqlx` 0.8，`postgres` feature；`Cargo.toml` workspace dependencies）。
- 两个独立数据库：业务库 `phlogo` + Apalis 队列库 `phlogo_jobs`（`apps/worker/src/lib.rs:23`、`deploy/compose.yaml`）。
- SQLx 迁移在 `database::migrate`（`crates/database/src/lib.rs:31`）执行；迁移文件为 18 组 `*.up.sql` / `*.down.sql`（36 个文件）。
- 关键表（`rg -n 'CREATE TABLE' migrations/*.up.sql`）：
  `sources`、`nodes`、`node_sources`、`source_fetch_runs`、`configs`、`check_runs`、`node_check_results`、`node_status`、`node_scores`、`subscription_profiles`、`subscription_tokens`、`format_configs`、`sponsors`、`node_payloads`、`source_fetch_dispatches`。
- 迁移清单：0001_init → 0018_fetch_dispatch（见 `migrations/` 文件名；36 个 SQL 文件）。

## 外部服务依赖

| 依赖 | 用途 | 证据 |
|---|---|---|
| PostgreSQL | 业务数据、Apalis 队列 | `crates/database/src/lib.rs:16`；`deploy/compose.yaml` |
| Apalis（内嵌 worker 队列） | FetchJob / CheckJob 调度、重试、lease | `apps/worker/src/main.rs`（`WorkerBuilder` / `Monitor`）、`apps/worker/src/lib.rs:3-14` |
| MiaoSpeed WebSocket 服务 | 真实测活（初筛+复筛） | `deploy/compose.yaml` 的 `miaospeed` 服务；`crates/checker-miaospeed/src/adapter.rs` |
| 外部 HTTP 订阅源/节点源 | `type=url` 的抓取目标 | `crates/fetch/src/lib.rs`；`apps/worker/src/fetch_loop.rs` |
| Caddy | 唯一入口/静态 UI/PROXY protocol | `deploy/Caddyfile`、`deploy/compose.yaml` |
| Docker / Podman | 部署与镜像构建 | `deploy/Dockerfile.curse`、`deploy/Dockerfile.worker` |

## 配置面

核心启动配置：`crates/config/src/lib.rs`（`Config` 三段：server / database / auth）。

常用环境变量（代码实际读取，完整清单见 `_evidence/phase1-env-vars.txt`）：

- `PHLOGO_CONFIG`、`PHLOGO_SERVER_PORT`、`PHLOGO_SERVER_VERBOSE`、`PHLOGO_SERVER_PROXY_PROTOCOL`、`PHLOGO_SERVER_EXPECT_PROXY`
- `PHLOGO_DATABASE_TYPE`、`PHLOGO_DATABASE_DSN`、`PHLOGO_DATABASE_JOBS_DSN`
- `PHLOGO_AUTH_ADMIN_PASSWORD`、`PHLOGO_AUTH_SERVICE_SECRET`、`PHLOGO_AUTH_JWT_SECRET`
- `PHLOGO_PAYLOAD_KEY`（32 字节 hex/base64；XChaCha20-Poly1305 静态存储加密密钥）
- `PHLOGO_CHECKER_WS_URL`、`PHLOGO_CHECKER_SECRET`、`PHLOGO_CHECKER_VENDOR`、`PHLOGO_CHECK_TIMEOUT_SECS`
- `PHLOGO_LOGIN_RATE_LIMIT_PER_MIN`、`PHLOGO_SERVER_RATE_LIMIT_PER_MIN`
- `PHLOGO_TOKEN_PEPPER`（订阅 token 哈希 pepper）
- `PHLOGO_FETCH_ALLOW_LOOPBACK`（仅测试/开发）、`PHLOGO_FINGERPRINT_V2_REBUILD`、`PHLOGO_DEBUG_FRAMES`

## 测试与 CI 现状

- Rust 测试属性：240 个（`rg -o '#\\[(tokio::)?test\\]' crates apps --glob '*.rs' | wc -l`）。
- 22 个集成测试文件（`find crates apps -path '*/tests/*.rs' -o -name '*_test.rs'`）；主要分布在 `apps/curse/tests`（9）、`apps/worker/tests`（8）、`crates/database/tests`（2）、`crates/lifecycle/tests`（2）、`crates/registry/tests`（1）。
- 无 `benches/` 目录。
- CI workflow：`.github/workflows/ci.yml`，jobs：`lint`（fmt+clippy）、`test`（workspace tests + PostgreSQL service）、`deny`、`docker`（两镜像 + compose config）、`web-build`（pnpm typecheck+build）、`smoke`、`subscription-loop`、`backup-restore`、`postgres-auth-failure-log`。
- CI 基线（GitHub Actions 实测，见 `_evidence/phase1-ci-baseline.md`）：
  - commit `24dcf50`（archive 基线）：9 个 jobs 中 7 个 success；`cargo deny` failure（RUSTSEC-2026-0649 / 0650 / 0659，均为 `serde_json` advisory）；`two-db backup -> isolated restore proof` failure。
  - commit `cd3d542`（Phase 0 文档）：8 个 success，仅 `cargo deny` 仍 failure（同一组 advisory）；说明代码本身的 check/test/clippy/docker/smoke 基线可通过，`cargo deny` 是既有外部 advisory 问题。
- 本任务执行口径（用户明确指令）：**编译/测试/clippy 等重量级验证放在 GitHub Actions；本机只做语言检查与只读分析**。

## 与用户先前描述的差异

1. **crate 名差异**：计划清单写 `config`，实际 package name 为 **`app-config`**（目录仍为 `crates/config`）。`cargo metadata` 实测：16 个 package。
2. **额外资产**：仓库包含完整的 `web/vben-admin` 管理面板（17 个 `src` 文件、8 个页面）与 `deploy/web-dist` 构建产物，计划未单列这些细节。
3. **docs/rebuild 规模**：实际为 19 个阶段页 + 审计/等价性/协议覆盖文档（共 40+ 文件），比计划骨架中的 `docs/rebuild/` 清单更完整。
4. **`CheckResult` 是 Gnosis 侧类型**：`crates/checker-miaospeed/src/types.rs:42` 明确注释 “Not MiaoSpeed-native shapes.”；`SubmitRequest` 字段为 `run_id/checker_tag/vendor/presets/nodes`，与计划核对项一致，但 `nodes` 元素是 `VendorNode { internal_node_id, vendor_id, payload }`，不是直接协议节点。
5. **当前 `main` 已包含大量后续功能**（管理 UI、订阅热路径、P2-07 验收测试等），并非早期骨架；裁剪必须基于当前源码而非计划里的假设。

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `f183754`）的当前状态；本节以上的内容是历史记录（Rust 裁剪前的盘点），不代表当前实现。当前的权威架构说明见 `docs/architecture/README.md`，实现状态见 `docs/implementation/ROADMAP.md`。

### 新增包与文件

| 包/文件 | 角色 |
|---|---|
| `domain/path.go` | `PathTemplate`、`PathInstance`、`Hop`、`TargetScope`、`PathSnapshot`、`DiffPaths`、校验生命周期与失效原因 |
| `domain/observation.go` | `MetricState`（measured/zero/unknown/failed/unsupported）、`MeasurementScope`、`Provenance`、`Observation`、`PassiveSample`、`NetworkEvent`、`PathChange`、`Workload` |
| `selection/policy.go` | 工作负载策略：`online_game`、`voice`、`video`、`download`、`web`、`general_vpn`；硬约束、字典序 rank keys、权重指标 |
| `selection/decision.go` | 五阶段决策：硬约束 → 置信度/探索 → 字典序排序 → 相对迟滞/驻留/冷却/确认 → 失败降级/恢复；输出 Top-N、权重与原因 |
| `security/guard.go` | 目标 allow/deny、端口/CIDR 策略、metadata CIDR 拒绝、DNS rebinding 检查（先解析并校验所有地址，再拨已校验 IP） |
| `measurement/budget.go` | 全局/每路径滚动字节预算，预留与退还 |
| `measurement/netmacro/stun.go` | STUN binding、RFC 5780 mapping/filtering 分类；仅当 mapping 与 filtering 都可测时才给出 NAT type，否则 `unknown` + 原因 |
| `scheduler/periodic.go` | 自适应间隔、`FreshFor` 懒探测、`SetDemand`/`IdleTimeout` 空闲暂停、`Trigger` |
| `storage/records.go` | `PathRecord`、`RecommendationRecord`、`FeedbackRecord`、`Trend`、辅助记录保留 |
| `engine/contract.go`（就地扩展） | 路径目录/拨号/探测/被动遥测/网络变化/路径变化/选择状态与反馈接口；节点时代接口保留 |
| `adapters/generic/` | 宿主中立的 `Host`/`Adapter`/`Session`；路径级 dial，无直连回退 |
| `adapters/standalone/` | 参考宿主：绑定本地 IP/地址族的真实直连路径，带拨号审计 |
| `cmd/phlogo-demo/` | 可运行示例；真实 socket，服务端控制延迟/断连，明确只验证直连路径 |
| `examples/` | `config/*.json` 与 `integrations/generic_host.go` 集成样例 |
| `scoring/summary.go` | 百分位/中位数/均值/抖动/丢包/突发丢包/相对增益/归一化等汇总函数 |
| `observability/redact/target.go` | 目标地址脱敏辅助 |

### 路径中心运行环

1. 宿主适配器发布同一 generation 的 `domain.PathInstance`，并如实声明每路径能力。
2. 调度器或适配器显式选择路径，构造该路径的地址感知 dial 函数（节点级 dialer 不允许冒充路径 dialer）。
3. 测量执行矩阵；每个结果带四态值与 `domain.Provenance`。
4. 结果持久化并以 path ID 为键摄入 observation 序列。
5. `selection.DecisionEngine` 依次做硬约束、置信度门控、工作负载字典序排序，再应用迟滞/驻留/冷却/确认与失败/恢复状态。
6. 输出推荐（Top-N + 权重 + 排除原因 + 有效期）；宿主决定是否应用，应用结果回传为 feedback。

### Node 模型不变

`domain.Node`、`ComputeIdentity`、`CatalogSnapshot`、`DiffCatalog` 以及节点时代的 `selection.Selector`、`engine.StreamDialer`/`PacketDialer` 均未改动；路径 API 是追加层。节点级测量仍可用，不应被描述为已被路径模型取代。
