# CODE-INVENTORY — PhlogoGnosis 代码盘点

> 生成阶段：Phase 1（只读）。统计命令见 §1；数字均来自命令输出。
> 代码事实（crate 名/路径/字段名）保持原样。

## 统计口径

```bash
cargo metadata --no-deps --format-version 1 > docs/refactor/_evidence/phase1-metadata.json
cargo metadata --no-deps --format-version 1 | jq -r '.packages[] | "\(.name)\t\(.manifest_path)"'
find crates apps -name '*.rs' | sort | xargs wc -l
rg -o '#\[(tokio::)?test\]' crates apps --glob '*.rs' | wc -l
rg -n 'CREATE TABLE' migrations/*.up.sql
```

结果：**16 个 workspace package**；112 个 Rust 文件（不含 `target/`）；Rust 源码 23,307 行（`find ... | xargs wc -l` 总计）；240 个测试属性；22 个集成测试文件；无 benches。

## crate 清单

| crate | 路径 | 类型 | 源文件数 | Rust 行数 | 内部依赖 | 直接外部依赖数 |
|---|---|---|---:|---:|---|---:|
| `curse` | `apps/curse` | app | 22 | 3,155 | api-contract, app-config, database, distribution, domain, filter, observability, payload-crypto, registry, worker | 23 |
| `worker` | `apps/worker` | app | 6 | 2,015 | app-config, checker-miaospeed, database, domain, fetch, lifecycle, observability, payload-crypto, registry, vproxy-adapter | 16 |
| `api-contract` | `crates/api-contract` | lib | 3 | 560 | - | 3 |
| `checker-miaospeed` | `crates/checker-miaospeed` | lib | 9 | 1,039 | - | 11 |
| `app-config` | `crates/config` | lib | 1 | 126 | - | 2 |
| `database` | `crates/database` | lib | 8 | 731 | domain, payload-crypto | 7 |
| `distribution` | `crates/distribution` | lib | 7 | 3,080 | domain, filter, vproxy-adapter | 10 |
| `domain` | `crates/domain` | lib | 3 | 531 | - | 7 |
| `fetch` | `crates/fetch` | lib | 2 | 480 | - | 9 |
| `filter` | `crates/filter` | lib | 6 | 794 | - | 4 |
| `lifecycle` | `crates/lifecycle` | lib | 4 | 361 | database | 7 |
| `observability` | `crates/observability` | lib | 2 | 449 | - | 3 |
| `payload-crypto` | `crates/payload-crypto` | lib | 1 | 271 | - | 4 |
| `registry` | `crates/registry` | lib | 5 | 506 | database, domain, filter, payload-crypto | 8 |
| `scoring` | `crates/scoring` | lib | 5 | 541 | database | 5 |
| `vproxy-adapter` | `crates/vproxy-adapter` | lib | 3 | 1,702 | distribution, domain | 6 |

> 源文件数来自各 crate `src/` 下 `.rs` 文件；不含 `tests/`、`examples/`（测试与示例另见 §4）。
> 直接外部依赖数包含 dev-dependencies 中重复声明的包（例如 `curse` 的 `jsonwebtoken` 在 normal/dev 各一行）。

## 模块清单

### `apps/curse`（API/管理面）

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/main.rs` | 进程入口：配置、payload key、DB migrate、监听/ PROXY protocol | `main` |
| `src/router.rs` | 路由装配（32 条 `.route(`）；登录限流独立 mini-router | `build` |
| `src/state.rs` | `AppState`（配置 + PgPool） | `AppState` |
| `src/auth.rs` | 三层身份矩阵（Public/AdminJWT/ServiceBearer，fail-closed） | `AuthState`、`AuthKind`、`require_api_auth`、`auth_kind` |
| `src/rate_limit.rs` | IP 桶登录限流（PROXY protocol 真实 IP） | `RateLimitState`、`rate_limit` |
| `src/proxy_protocol.rs` | PROXY protocol v1 解析/写头/监听包装 | `parse_v1`、`serve_with_proxy_protocol` |
| `src/telemetry.rs` | tracing 初始化 | `init` |
| `src/handlers/auth.rs` | `POST /api/v1/auth/login` | `login` |
| `src/handlers/check_trigger.rs` | `POST /api/v1/check/trigger`（Apalis 入队） | `trigger` |
| `src/handlers/fetch_trigger.rs` | `POST /api/v1/fetch/trigger` | `trigger` |
| `src/handlers/source.rs` | 源 CRUD / 上传 / 节点列表 | `list/get/create/patch/delete/upload/nodes` |
| `src/handlers/node.rs` | 节点列表/详情/删除 | `list/get/delete` |
| `src/handlers/search.rs` | 节点/源搜索、Filter preview | `nodes_search/sources_search/preview` |
| `src/handlers/subscription.rs` | `/sub/:spec` 订阅渲染主路径 | `sub` |
| `src/handlers/subscriptions_admin.rs` | 订阅档案/Token 管理 | `list_profiles/create_profile/update_profile/delete_profile/issue_token/...` |
| `src/handlers/sponsor_admin.rs` | Sponsor 管理 | `list/get/create/update/delete` |
| `src/handlers/config.rs` | 动态 `configs` 读写、等级阈值 | `get_config/put_config/grade_thresholds` |
| `src/handlers/format_config.rs` | 三格式模板配置、默认模板、渲染配置 | `default_config/stored_config/template_of/render_config` |
| `src/handlers/views.rs` | stats/checkers/logs/node checks | `stats/checkers/logs_check/logs_fetch/node_*` |
| `src/handlers/metrics.rs` | Prometheus `/metrics` | `metrics` |
| `src/handlers/mod.rs` | handler 模块声明 | - |

### `apps/worker`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/main.rs` | worker 入口：DB/Jobs 迁移、指纹 v2、Apalis Monitor、三个周期 tick | `main`、`startup_failure` |
| `src/lib.rs` | worker 模块导出、`jobs_dsn` | `jobs_dsn` |
| `src/check_job.rs` | CheckJob 定义、幂等/lease/retry、周期调度、结果持久化 | `CheckJob`、`Claim`、`run_check_once`、`handle_check`、`enqueue_scheduled` |
| `src/fetch_job.rs` | FetchJob 定义、dispatch、周期入队 | `FetchJob`、`dispatch_pending`、`enqueue_due_sources` |
| `src/fetch_loop.rs` | 单次 fetch 执行 + 原子对账 | `run_fetch_once`、`RunOutcome` |
| `src/fingerprint_v2.rs` | v1→v2 指纹迁移重建 | `rebuild_fingerprint_v2`、`RebuildReport` |

### `crates/api-contract`

| 路径 | 职责 | 主要类型 |
|---|---|---|
| `src/lib.rs` | utoipa `ApiDoc`、source/node/health 路径定义 | `ApiDoc` |
| `src/paths2.rs` | subscriptions/views/search/sponsors/misc 路径定义 | - |
| `src/schemas.rs` | Source/Node 视图与请求 DTO | `CreateSourceReq`、`PatchSourceReq`、`SourceView`、`NodeView` |

### `crates/checker-miaospeed`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/adapter.rs` | `Checker` trait、MiaoSpeed WebSocket 适配器 | `Checker`、`MiaoSpeedAdapter` |
| `src/protocol.rs` | MiaoSpeed 请求签名/请求体构造（golden 兼容） | `hash_miao_speed`、`build_request_body`、`sign_request` |
| `src/types.rs` | 提交/结果/健康类型 | `SubmitRequest`、`CheckResult`、`VendorNode` |
| `src/result.rs` | 结果归一化/去重/未上报检测 | `NormalizedCheckResult`、`normalize`、`reconcile` |
| `src/health.rs` | 健康状态映射/覆盖规则/跨 tag 存活 | `NodeHealth`、`health_from_result`、`should_overwrite` |
| `src/mock.rs` | 测试用 mock WS server | `MockMiaoSpeed` |
| `src/p3_tests.rs` | P3 验收测试 | - |
| `src/ws_tests.rs` | WebSocket 测试 | - |
| `src/lib.rs` | 模块导出 | - |

### `crates/config`

| 路径 | 职责 | 主要类型 |
|---|---|---|
| `src/lib.rs` | Figment 配置加载 + `PHLOGO_` env overlay | `Config`、`ServerConfig`、`DatabaseConfig`、`AuthConfig`、`Config::load` |

### `crates/database`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | PgPool 连接/迁移 | `connect`、`connect_lazy`、`migrate`、`count_configs` |
| `src/models.rs` | sources/nodes 行模型 | `SourceRow`、`NodeRow` |
| `src/check.rs` | check 结果/状态持久化 | `CheckResultRow`、`persist_check_run`、`upsert_node_status` |
| `src/reconcile.rs` | fetch run/节点/mapping 事务操作 | `finish_fetch_run`、`upsert_node_by_hash`、`link_node_source`、`mark_orphaned_if_lonely` |
| `src/payload_store.rs` | `node_payloads` 读写 | `StoredPayload`、`upsert_node_payload`、`load_node_payload` |
| `src/repositories/source.rs` | Source 仓库 | `SourceRepository` |
| `src/repositories/node.rs` | Node 仓库 | `NodeRepository` |
| `src/repositories/mod.rs` | 仓库模块声明 | - |

### `crates/distribution`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | 选节点/配额/采样/区域工具 | `Candidate`、`SelectedNode`、`weighted_sample`、`compute_quotas`、`select_with_preset` |
| `src/subscription.rs` | 订阅渲染管线（profile/filter/sponsor/template） | `ProfileSpec`、`PipelineNode`、`RenderedSubscription`、`RenderConfig`、`render_subscription_with_config` |
| `src/output.rs` | Clash YAML / Sing-box JSON / Base64 输出 | `OutputNode`、`mihomo_yaml`、`singbox_json`、`base64_subs` |
| `src/uri.rs` | 节点 URI 生成/从 Clash 反向解析 | `uri_from_clash` |
| `src/naming.rs` | 等级阈值、旗帜、模板命名 | `GradeThresholds`、`NameFields`、`render` |
| `src/token.rs` | 订阅 token 哈希/校验/签发 | `hash_token`、`verify`、`issue` |
| `src/p5_tests.rs` | P5 验收测试 | - |

### `crates/domain`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/node.rs` | 归一化节点模型/凭据/传输/TLS/来源上下文 | `NormalizedNode`、`Credential`、`Transport`、`TlsSettings`、`SourceContext` |
| `src/fingerprint.rs` | 身份材料规范化 + 指纹 v1/v2 | `compute_identity`、`stamp`、`node_auth` |
| `src/lib.rs` | 模块导出 | - |

### `crates/fetch`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | 受控 HTTP 抓取（手动重定向、大小/超时） | `FetchPolicy`、`FetchError`、`fetch`、`fetch_with_resolver` |
| `src/ssrf.rs` | SSRF 防护（IP 分类、DNS 解析、固定 IP） | `SsrfError`、`check_ip`、`resolve_and_guard_with`、`guard` |

### `crates/filter`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/ast.rs` | Filter-AST 类型/字段白名单/操作符 | `FilterNode`、`Condition`、`CompareOp`、`FilterValue` |
| `src/parse.rs` | JSON → AST（深度/数量限制） | `FilterError`、`parse`、`parse_with` |
| `src/eval.rs` | 内存求值（NodeView/SourceView） | `NodeView`、`SourceView`、`matches`、`matches_source` |
| `src/sql.rs` | AST → 参数化 SQL | `SqlParam`、`to_sql`、`to_search_sql` |
| `src/p5_tests.rs` | P5 验收测试 | - |
| `src/lib.rs` | 模块导出 | - |

### `crates/lifecycle`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/state.rs` | 源/健康/成员状态枚举 | `SourceStatus`、`FetchPolicy`、`NodeHealth`、`NodeMembership` |
| `src/transitions.rs` | 状态机合法转移 | `can_transition_*`、`transition_*` |
| `src/ops.rs` | 清理循环/孤儿/历史清理 | `run_cleanup_cycle`、`retire_expired_orphans`、`prune_check_history` |
| `src/lib.rs` | 模块导出 | - |

### `crates/observability`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | tracing subscriber 初始化 | `init` |
| `src/redact.rs` | secret/DSN/订阅 URL 脱敏 | `redact_secret`、`redact_subscription_url`、`redact_dsn_in_text` |

### `crates/payload-crypto`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | XChaCha20-Poly1305 对称 AEAD 封装 | `Sealed`、`PayloadKey`、`aad_for`、`init_from_env`、`global` |

### `crates/registry`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/source.rs` | Source 服务 | `SourceService`、`CreatedSource` |
| `src/node.rs` | Node 服务 | `NodeService` |
| `src/reconcile.rs` | 抓取结果对账（原子替换/累积） | `ReconcileError`、`FetchRunSummary`、`reconcile_fetch_result` |
| `src/sponsor.rs` | Sponsor CRUD/匹配 | `SponsorRow`、`match_text` |
| `src/lib.rs` | 模块导出 | - |

### `crates/scoring`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/engine.rs` | `ewma-v1` 纯算法 | `DeepCheck`、`ScoreParams`、`ScoreComponents`、`ScoreResult`、`compute_score` |
| `src/params.rs` | 从 `configs` 加载参数 | `load_params`、`min_samples` |
| `src/persist.rs` | 读最近 deep check、写 `node_scores` | `TagScoreInput`、`compute_and_update_tag_scores`、`recent_deep_checks` |
| `src/p4_tests.rs` | P4 验收测试 | - |
| `src/lib.rs` | 模块导出 | - |

### `crates/vproxy-adapter`

| 路径 | 职责 | 主要类型/函数 |
|---|---|---|
| `src/lib.rs` | 订阅解析主入口、协议分发、`reparse_raw_node` | `AdapterError`、`parse_subscription`、`reparse_raw_node` |
| `src/uri.rs` | 各协议 URI 解析/重建 | `UrlParts`、`RebuildRaw` |
| `src/connection.rs` | 传输/连接选项归一化 | `connection_options` |

## 主要数据结构

| 名称 | 文件:行号 | 字段/要点 | 用途 | 被引用处 |
|---|---|---|---|---|
| `NormalizedNode` | `crates/domain/src/node.rs:45-63` | protocol, server, port, credentials, transport, tls, network_options, display_name, source_context, raw_config_reference, identity_hash, fingerprint_version | 归一化节点模型；前 7 个为身份字段，后 5 个为展示/来源追踪 | `vproxy-adapter`、`worker`、`registry`、`database` |
| `Credential` | `crates/domain/src/node.rs:7-17` | Uuid/Password/UsernamePassword/PrivateKey/Psk/Key/Tuic/None | 协议凭据 | `vproxy-adapter`、`distribution`、`payload-crypto` |
| `SourceContext` | `crates/domain/src/node.rs:39-43` | source_id, fetch_run_id | 来源追踪（明确注释：NOT identity） | `vproxy-adapter`、`registry` |
| `SubmitRequest` | `crates/checker-miaospeed/src/types.rs:22-31` | run_id, checker_tag, vendor, presets, nodes: Vec<VendorNode> | 向 checker 提交一次测活任务 | `apps/worker/src/check_job.rs` |
| `VendorNode` | `crates/checker-miaospeed/src/types.rs:34-40` | internal_node_id, vendor_id, payload | 供应商节点 + 回映射 id | `check_job.rs`、`adapter.rs` |
| `CheckResult` | `crates/checker-miaospeed/src/types.rs:42-48` | internal_node_id, initial, deep | Gnosis 侧测活结果（非 MiaoSpeed 原生） | `result.rs`、`check_job.rs` |
| `InitialResult` / `DeepResult` | `crates/checker-miaospeed/src/types.rs:50-63` | latency_ms；avg_latency_ms/jitter_ms/speed_kbps/region/streaming/metadata | 初筛/深检结果 | `result.rs`、`database/check.rs` |
| `NormalizedCheckResult` | `crates/checker-miaospeed/src/result.rs:13-24` | node_id/checker_tag/run_id/checked_at/initial/deep/region | 归一化后结果 | `database/check.rs` |
| `DeepCheck` | `crates/scoring/src/engine.rs:9-16` | avg_latency_ms, jitter_ms, speed_kbps | EWMA 输入记录 | `scoring/persist.rs` |
| `ScoreParams` | `crates/scoring/src/engine.rs:19-28` | alpha, w_latency, w_stability, w_speed, latency_curve_k, jitter_linear_threshold_ms | 评分参数 | `scoring/params.rs` |
| `ScoreComponents` / `ScoreResult` | `crates/scoring/src/engine.rs:49-65` | weighted_latency/jitter, latency/stability/quality/speed score, sample_count, score/status/version | 可解释评分结果 | `scoring/persist.rs` |
| `CheckResultRow` | `crates/database/src/check.rs:36` 附近 | check run 结果行 | DB 持久化 | `database/check.rs` |
| `NodeRow` / `SourceRow` | `crates/database/src/models.rs:7,26` | DB 行模型 | 仓库层 | `database/repositories` |
| `Candidate` / `SelectedNode` | `crates/distribution/src/lib.rs:20,29` | 选节点输入/输出 | 分发选点 | `distribution/subscription.rs` |
| `ProfileSpec` / `PipelineNode` / `RenderConfig` | `crates/distribution/src/subscription.rs:14,29,59` | 订阅档案/管线节点/渲染配置 | `/sub` 渲染 | `apps/curse/src/handlers/subscription.rs` |
| `FilterNode` / `Condition` / `CompareOp` / `FilterValue` | `crates/filter/src/ast.rs:9,17,25,40` | AST 结构 | 筛选查询 | `filter/parse.rs`、`filter/sql.rs` |
| `SponsorRow` | `crates/registry/src/sponsor.rs:14` | Sponsor 数据 | 订阅文案注入 | `distribution/subscription.rs` |
| `Config` / `ServerConfig` / `DatabaseConfig` / `AuthConfig` | `crates/config/src/lib.rs:10,17,31,41` | server/database/auth 配置 | 启动配置 | `curse`、`worker` |
| `PayloadKey` / `Sealed` | `crates/payload-crypto/src/lib.rs:28,47` | key_version, nonce, ciphertext；32-byte key | 静态存储加密 | `database/reconcile.rs`、`subscription.rs`、`check_job.rs` |

## 测试与基准清单

- 单元测试分布（`#[test]` / `#[tokio::test]`）：共 240 个。密度最高：`crates/distribution/src/output.rs`（16）、`apps/worker/tests/check_wiring.rs`（21）、`crates/distribution/src/p5_tests.rs`（12）、`crates/vproxy-adapter/src/uri.rs`（12）、`crates/domain/src/fingerprint.rs`（13）、`crates/observability/src/redact.rs`（10）。
- 集成测试文件（22 个）：
  - `apps/curse/tests/`：`auth_boundaries.rs`、`auth_matrix.rs`、`check_trigger.rs`、`login_limit.rs`、`proxy_protocol.rs`、`search_endpoints.rs`、`source_upload.rs`、`subscription_hotpath.rs`、`subscription_render.rs`
  - `apps/worker/tests/`：`check_job.rs`、`check_wiring.rs`、`fetch_dispatch.rs`、`fetch_loop.rs`、`fetch_schedule.rs`、`fingerprint_v2.rs`、`request_fingerprint.rs`、`startup_auth_failure.rs`
  - `crates/database/tests/`：`check_persist.rs`、`pg_crud.rs`
  - `crates/lifecycle/tests/`：`p401.rs`、`p402.rs`
  - `crates/registry/tests/`：`reconcile.rs`
- 基准：无 `benches/` 目录；分布式热路径性能测试以 `apps/curse/tests/subscription_hotpath.rs` 形式存在（timings informational）。

## 非 Rust 资产

| 资产 | 规模/内容 |
|---|---|
| `web/vben-admin` | 17 个 `src` 文件；8 个页面（`Login.vue`、`views/phlogo/*.vue`：dashboard/checks/node-detail/nodes/scoring/sources/sponsors/subscriptions）；Vue3 + Element Plus |
| `migrations/` | 18 组 up/down，共 36 个 SQL 文件（0001–0018） |
| `deploy/` | `compose.yaml`、`Dockerfile.curse`、`Dockerfile.worker`、`Caddyfile`、`postgres-init/01-jobs-db.sql`、`substore-sidecar/`、`web-dist/`（构建产物） |
| `.github/workflows/` | `ci.yml`：9 个 jobs（lint/test/deny/docker/web-build/smoke/subscription-loop/backup-restore/postgres-auth-failure-log） |
| `scripts/` | `backup.sh`、`restore.sh`、`build-admin-ui.sh`、`run-local-from-ci.sh`、`runtime.sh`、`supply-chain.sh`、`ci/subscription_loop.py`、`ci/backup_restore_verify.py` 等 |
| `api/openapi` | `openapi.json`、`spec.json`、`spec.yaml`、README |
| `docs/` | 领域文档 7 份 + `docs/rebuild/` 19 个阶段页/审计文档 + 本 `docs/refactor/` |

## 待补证据

- `cargo tree --workspace` 使用了 crates.io 索引更新（首次运行下载了少量 crate 元数据）；依赖版本以 `Cargo.lock` 为准（`Cargo.lock` 已存在，未修改）。
- 本机未执行 `cargo check/test/clippy`（用户明确要求重量级验证放 GitHub Actions）；因此本文档的“编译/测试状态”只记录 CI 配置与测试清单，不声称本地通过。
- `web/vben-admin` 的构建状态由 CI `web-build` job 覆盖；本地未运行 pnpm。

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前状态；本节以上的内容是历史记录（Rust 裁剪阶段的代码盘点），不代表当前 Go 实现。当前包清单可用 `go list ./...` 核对（18 个包）。

### 判定口径

- **ADD**：本轮新增的 Core 能力或 Core 测试（此前工作树中不存在）。
- **KEEP**：本轮新增、保留为适配边界，但不在 Core 依赖图内（`adapters/generic`）。
- **EXTRACT**：本轮新增、保留为 Core 之外的参考/示例资产（`adapters/standalone`、`cmd/`、`examples/`），不作为库的核心依赖。

### 新增文件与判定

| 文件 | 判定 | 说明 |
|---|---|---|
| `domain/path.go` | ADD | 路径模板/实例/跳/目标域/快照/差异与校验状态 |
| `domain/observation.go` | ADD | 四态观测、provenance、被动样本、负载枚举 |
| `domain/path_test.go` | ADD | 路径身份、生命周期、观测状态测试 |
| `measurement/budget.go` | ADD | 滚动全局/每路径字节预算 |
| `measurement/netmacro/stun.go` | ADD | STUN binding 与 NAT mapping/filtering 分类 |
| `measurement/netmacro/stun_test.go` | ADD | 本地假 STUN 服务器与分类测试 |
| `measurement/state_test.go` | ADD | 四态/provenance/能力缺失/预算测试 |
| `measurement/scriptmacro/runner_test.go` | ADD | 脚本 DSL 限制测试 |
| `security/guard.go` | ADD | 目标校验、metadata 拒绝、DNS rebinding 防护 |
| `security/guard_test.go` | ADD | 安全策略与拨号校验测试 |
| `selection/policy.go` | ADD | 内置工作负载策略与注册表 |
| `selection/decision.go` | ADD | 路径决策引擎 |
| `selection/decision_test.go` | ADD | 策略差异/迟滞/降级恢复测试 |
| `scoring/summary.go` | ADD | 百分位/抖动/丢包等汇总函数 |
| `scoring/summary_test.go` | ADD | 汇总函数测试 |
| `storage/records.go` | ADD | 路径/推荐/反馈记录与辅助保留 |
| `scheduler/periodic.go` | ADD | 自适应/懒探测/空闲暂停/Trigger |
| `scheduler/periodic_test.go` | ADD | 周期调度测试 |
| `scheduler/paths_test.go` | ADD | 路径作业拨号/预算/超时测试 |
| `observability/redact/target.go` | ADD | 目标地址脱敏辅助 |
| `adapters/generic/generic.go` | KEEP | 宿主中立适配器（非 Core import，供集成方使用） |
| `adapters/generic/session.go` | KEEP | 测量/推荐/应用/刷新会话 |
| `adapters/generic/generic_test.go` | KEEP | 路径级路由证明测试 |
| `adapters/standalone/host.go` | EXTRACT | 参考直连宿主，不进入 Core |
| `adapters/standalone/host_test.go` | EXTRACT | 参考宿主集成测试 |
| `cmd/phlogo-demo/main.go` | EXTRACT | 可运行 demo |
| `examples/config/local-demo.json` | EXTRACT | 本机回环示例配置 |
| `examples/config/public-demo.json` | EXTRACT | 公网直连示例配置 |
| `examples/integrations/generic_host.go` | EXTRACT | 可编译的 `generic.Host` 示例 |
| `examples/README.md` | EXTRACT | 示例说明 |

### 新增文件清单（按包）

- `domain/`: `path.go`, `observation.go`, `path_test.go`
- `measurement/`: `budget.go`, `state_test.go`
- `measurement/netmacro/`: `stun.go`, `stun_test.go`
- `measurement/scriptmacro/`: `runner_test.go`
- `security/`: `guard.go`, `guard_test.go`
- `selection/`: `policy.go`, `decision.go`, `decision_test.go`
- `scoring/`: `summary.go`, `summary_test.go`
- `storage/`: `records.go`
- `scheduler/`: `periodic.go`, `periodic_test.go`, `paths_test.go`
- `observability/redact/`: `target.go`
- `adapters/generic/`: `generic.go`, `session.go`, `generic_test.go`
- `adapters/standalone/`: `host.go`, `host_test.go`
- `cmd/phlogo-demo/`: `main.go`
- `examples/`: `config/local-demo.json`, `config/public-demo.json`,
  `integrations/generic_host.go`, `README.md`

### 就地修改的既有文件（非新增）

以下文件本轮被修改但没有改包名或模块路径：`config/config.go`、
`config/config_test.go`、`engine/contract.go`、`engine/contract_test.go`、
`measurement/defaults/registry.go`、`measurement/executor.go`、
`measurement/netmacro/netmacro.go`、`measurement/registry.go`、
`measurement/scriptmacro/runner.go`、`observability/redact/redact_test.go`、
`scheduler/scheduler.go`、`storage/store.go`、`storage/store_test.go`。
`go.mod` 模块路径仍为 `github.com/takomitkm/Phlogo`，直接依赖仍只有
`github.com/google/uuid v1.6.0`。

### 新增文件总量

`go list ./...` 报告 18 个包；本节表格列出的是本轮新增的 Go 源文件、测试、
示例与配置。历史 Rust crate 清单已不适用于当前工作树，不能再作为代码盘点依据。
