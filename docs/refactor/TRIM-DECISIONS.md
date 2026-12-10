# TRIM-DECISIONS — PhlogoGnosis 裁剪裁决

> 生成阶段：Phase 3。依据为 Phase 2 六专题审计（见 `_evidence/phase2-audit.md`）与 Phase 1 依赖图。
> 结论：只保留可复用的纯 Rust 库组件；删除旧订阅产品的应用、数据库、分发与管理面。
> 本文件是 **裁决记录**，不是执行结果；执行结果见 `REMOVED-FEATURES.md` 与最终报告。

## 裁决口径

分类定义按计划 §1.2：

- **KEEP**：基本不需要修改，继续保留。
- **KEEP AND DECOUPLE**：有价值，但需要解除旧产品耦合。
- **EXTRACT**：有价值，拆成独立组件或模块。
- **OPTIONAL ADAPTER**：不进入默认核心，但保留为可选适配/兼容工具。
- **REMOVE**：明确不属于新产品。
- **DEFER**：未来可能有用，现在不需要。
- **INVESTIGATE**：证据不足，不能直接决定。

每条裁决的证据格式：`path:line` 或命令输出。没有证据的项一律 INVESTIGATE。

## 逐 crate 裁决表

| 对象 | 分类 | 依据（路径:行号 / 命令输出） | 依赖关系 | 使用场景 | 测试覆盖 | 对未来目标的帮助 | 删除成本与风险 | 后续动作 |
|---|---|---|---|---|---|---|---|---|
| `apps/curse` | **REMOVE** | `apps/curse/src/router.rs:40-145` 32 条旧管理/订阅路由；`handlers/*`（sources/nodes/search/subscriptions/sponsors/format-config/auth）；`apps/curse/Cargo.toml:10,22,28` 依赖 axum/apalis-sql/sqlx | 顶层 binary；依赖 api-contract/app-config/database/distribution/domain/filter/observability/payload-crypto/registry/worker | 旧管理 API、登录、`/sub/:spec`、metrics；无新产品用途 | 9 个集成测试文件（auth/source/subscription 等） | 无（旧产品面） | 失去旧管理面；删除后旧 API 无服务；archive 保留 | 整 app 删除；CI 的 smoke/subscription-loop 同步删除 |
| `apps/worker` | **REMOVE** | `apps/worker/src/main.rs:1-232`（Monitor/WorkerBuilder/三个 tick）；`check_job.rs:56`、`fetch_job.rs:29`；`apps/worker/Cargo.toml:14-17`（apalis/sqlx） | 顶层 binary；依赖 checker-miaospeed/fetch/lifecycle/registry/vproxy-adapter/database | 旧抓取/测活编排、Apalis 队列消费、周期调度 | 8 个集成测试文件（check_wiring 21 等） | 无（旧产品编排）；调度概念可参考 archive | 删除后旧抓取/测活闭环停止；archive 保留 | 整 app 删除；checker 保留为可选库 |
| `crates/api-contract` | **REMOVE** | `crates/api-contract/src/lib.rs:208` `ApiDoc`；`paths2.rs` 全部旧路径定义；仅 `curse` 使用 | 仅 `curse` 依赖 | 旧 OpenAPI 契约 | 无独立测试 | 无 | 低；archive 可查 | 删除 |
| `crates/checker-miaospeed` | **OPTIONAL ADAPTER** | `crates/checker-miaospeed/src/types.rs:22,42`；`adapter.rs:205`；`cargo tree -p checker-miaospeed` 无内部依赖；`rg 'sqlx|apalis|axum'` 无命中；11 个 crate 内测试 + golden 签名测试 | leaf；唯一消费者 `worker`（已删） | MiaoSpeed WebSocket 测活、协议签名、结果映射 | 11 个单测（protocol 3 / ws 4 / p3 4） | 保留唯一已与上游逐字节对齐的测量适配器；未来可作可选 Adapter | 不删；删除会失去协议 golden 与已验证链路；只保留库形态，不进入默认核心 | 保持 crate；不实现新 Measurement Engine |
| `crates/app-config` | **REMOVE** | `crates/config/src/lib.rs:10-64`（server/database/auth 三段、`PHLOGO_` 前缀）；无 binary 消费者（apps 全删） | 原被 curse/worker 依赖 | 旧产品启动配置 | 无独立测试 | 低（可重建） | 低；删除 `config.yaml` 约定与旧 `PHLOGO_*` 配置面 | 删除；未来按新需求重建 |
| `crates/database` | **REMOVE** | `crates/database/src/lib.rs:16,31`（PgPool/`sqlx::migrate!`）；`src/reconcile.rs`、`check.rs`、`payload_store.rs`；8 个源文件；14 张表/18 组迁移 | 依赖 `sqlx`（Postgres only）、domain、payload-crypto | 旧节点池/来源/订阅/评分历史持久化 | 2 个集成测试文件 | 无；测量历史可换本地轻量存储（本阶段不选型） | 删除后旧数据库访问层消失；用户数据库不受影响；archive 保留迁移 | 删除 crate 与 `migrations/`（新 main）；`DATA-MIGRATION.md` 只给方案 |
| `crates/distribution` | **REMOVE** | `crates/distribution/src/output.rs:20-714`（Clash/sing-box/Base64）；`subscription.rs:111-278`；`lib.rs:161-367`（配额/选点）；`token.rs:6-28` | 依赖 filter；dev-dep domain/vproxy-adapter | 旧订阅分发/模板/配额/Token | 45 个单测（p5 12、output 16、subscription 5、uri 6、token 3、naming 3） | 无（旧产品核心分发） | 删除后旧订阅导出全消失；archive 保留 | 整 crate 删除；`/sub` handler 与 CI subscription-loop 同批删除 |
| `crates/domain` | **KEEP AND DECOUPLE** | `crates/domain/src/node.rs:45-63`（NormalizedNode）；`fingerprint.rs:172-199`；`cargo tree -i domain`；`rg 'use (crate\|sqlx\|apalis\|axum\|registry\|distribution\|fetch)' crates/domain/src` 只命中 `crate::node` | 叶子；被 vproxy-adapter（保留）使用；原 database/registry/worker 已删 | 代理节点归一化模型；作为可选适配器模型 | 14 个测试（node 1 + fingerprint 13） | 作为 Host Adapter/兼容解析的模型基础；**不改名 Path** | 删除会破坏 vproxy-adapter；archive 保留 | 保留；后续若不需要代理模型可再 DEFER；本阶段不实现新核心模型 |
| `crates/fetch` | **KEEP** | `crates/fetch/src/lib.rs:13-38,67-138`（FetchPolicy/手动重定向/IP 钉扎）；`ssrf.rs:24-137`（BLOCKED/check_ip/resolve_and_guard）；11 个测试 | 叶子；原仅 worker 使用（已删） | 受控 HTTP 抓取 + SSRF 防护 | 6 个 lib 测试 + 5 个 ssrf 测试 | 通用安全组件，未来任何出站抓取可复用 | 低；保留 | 保留；清理 `PHLOGO_FETCH_ALLOW_LOOPBACK` 旧前缀可后续处理 |
| `crates/filter` | **KEEP AND DECOUPLE** | `crates/filter/src/ast.rs:9-50`、`parse.rs:24-90`（白名单/深度限制）、`eval.rs:47`、`sql.rs:228,249`；`Cargo.toml` 仅 serde/uuid | 叶子；原被 curse/distribution/registry 使用（已删） | 类型化 Filter-AST、通用过滤原语 | 7 个验收测试（`p5_tests.rs`） | 替换 expr-lang 的安全过滤引擎；未来可复用 | 低；保留 | 保留；`sql.rs` 的旧表列名（`s.health`/`n.region`/`sc.score`）属旧模式，未来按新 schema 适配 |
| `crates/lifecycle` | **REMOVE** | `crates/lifecycle/src/state.rs`（旧状态枚举）、`ops.rs:109-176`（清理/历史裁剪）；直接依赖 sqlx | 依赖 sqlx；原被 worker 使用 | 旧节点/来源生命周期、历史清理 | 6 个测试（p401 2 + p402 4） | 清理窗口算法可参考 archive；新引擎暂无生命周期需求 | 低；archive 保留 | 删除 |
| `crates/observability` | **KEEP** | `crates/observability/src/lib.rs:16`（tracing 初始化）；`redact.rs:42-142`（secret/DSN/URL 脱敏）；10 个 redact 测试 | 叶子；原被 curse/worker 使用 | 结构化日志 + 敏感字段脱敏 | 10 个单测 | 生产化通用组件；新引擎可直接复用 | 低；保留 | 保留 |
| `crates/payload-crypto` | **KEEP** | `crates/payload-crypto/src/lib.rs:5,16-17,99-101`（XChaCha20-Poly1305）；`:20-22,106-107`（32B key/24B random nonce）；`:150-153`（AAD=node id）；6 个测试 | 叶子；原被 curse/database/worker 使用 | 节点凭据静态存储加密（对称 AEAD） | 6 个单测 + registry/worker 集成测试 | 安全存储组件；若新产品保存凭据可复用 | 低；不删；但若无凭据需求则可在未来 REMOVE/DEFER | 保留；明确标注为非 PQC |
| `crates/registry` | **REMOVE** | `crates/registry/src/reconcile.rs:33-175`（抓取对账/删除源）；`sponsor.rs:34-197`（Sponsor CRUD/匹配）；依赖 database/filter/domain | 原被 curse/worker 使用 | 旧节点来源管理、Sponsor | 7 个测试（`tests/reconcile.rs`） | 无（旧产品管理面） | 低；archive 保留 | 删除 |
| `crates/scoring` | **KEEP AND DECOUPLE** | `crates/scoring/src/engine.rs:2,72-166`（纯 EWMA `ewma-v1`）；`params.rs`/`persist.rs` 为 SQLx I/O；`Cargo.toml:8` 直接 sqlx；全仓无调用方（`rg 'scoring::' -g '!crates/scoring/**'` 无命中） | 无正常内部依赖；dev-dep database；当前无消费者 | 历史质量评分 baseline | 7 个测试（p4 5 + params 2） | EWMA 算法作为 baseline；保留 golden 夹具 | 删除会失去算法与测试；保留纯核心成本低 | 保留 `engine.rs`+`p4_tests` 的纯算法测试；删除 `params.rs`/`persist.rs`（DB I/O）与 sqlx/uuid 依赖 |
| `crates/vproxy-adapter` | **OPTIONAL ADAPTER** | `crates/vproxy-adapter/src/lib.rs:1-2`（无 VProxy 依赖）、`:256-341`（解析/重解析）；`uri.rs:268-277`；`connection.rs:33-120`；25 个测试 | 依赖 domain；dev-dep distribution | 旧订阅节点导入/兼容解析 | 25 个单测（lib 9/uri 12/connection 4） | 可保留为兼容导入工具/Host Adapter 原型 | 删除会失去 1,702 行解析器与协议覆盖；F 审计认为仅旧抓取链路使用（与专题 C 冲突，见「冲突待决」） | 保守保留为 OPTIONAL ADAPTER；不进入默认核心 |

## 逐模块裁决表

> 模块级裁决以 crate 裁决为前提；被 REMOVE 的 crate 内模块随 crate 删除，不再单独保留（除非明确标 EXTRACT）。

| 模块/文件组 | 所属 | 分类 | 依据与说明 |
|---|---|---|---|
| `apps/curse/src/main.rs`、`router.rs`、`state.rs`、`telemetry.rs` | apps/curse | REMOVE | 旧 API 入口/路由/状态；`router.rs:40-145` 32 条路由 |
| `apps/curse/src/auth.rs`、`handlers/auth.rs`、`rate_limit.rs` | apps/curse | REMOVE（能力参考 archive） | JWT/登录/限流；`auth.rs:77-130`、`rate_limit.rs:15-54`；仅旧面板使用 |
| `apps/curse/src/proxy_protocol.rs` | apps/curse | REMOVE（参考 archive） | 通用 PROXY v1 但只服务旧部署；`proxy_protocol.rs:33-290`；F 审计认为可复用但本阶段不保留 app |
| `apps/curse/src/handlers/*`（source/node/search/subscription/subscriptions_admin/sponsor_admin/config/format_config/views/check_trigger/fetch_trigger/metrics） | apps/curse | REMOVE | 旧管理/订阅处理器；逐文件见 `CODE-INVENTORY.md` |
| `apps/worker/src/main.rs`、`lib.rs`、`check_job.rs`、`fetch_job.rs`、`fetch_loop.rs`、`fingerprint_v2.rs` | apps/worker | REMOVE | 旧 Apalis 编排/抓取/测活/指纹迁移；`main.rs:1-232` |
| `crates/api-contract/src/{lib,paths2,schemas}.rs` | api-contract | REMOVE | 旧 OpenAPI 契约/视图 DTO |
| `crates/checker-miaospeed/src/{adapter,protocol,types,result,health,mock,p3_tests,ws_tests,lib}.rs` | checker-miaospeed | OPTIONAL ADAPTER | 全部保留为可选测量适配器；`result.rs`/`health.rs` 同时具备通用归一化价值（A 专题） |
| `crates/config/src/lib.rs` | app-config | REMOVE | 旧 server/database/auth 配置；无 binary 消费者 |
| `crates/database/src/{lib,models,check,reconcile,payload_store,repositories/*}.rs` | database | REMOVE | 旧 SQLx 仓储/迁移/持久化；`lib.rs:31` `sqlx::migrate!` |
| `crates/distribution/src/{lib,subscription,output,uri,naming,token,p5_tests}.rs` | distribution | REMOVE | 旧选点/模板/三格式导出/token |
| `crates/domain/src/node.rs` | domain | KEEP AND DECOUPLE | `NormalizedNode`/`Credential`/`Transport`/`TlsSettings`/`SourceContext` 保留为可选适配器模型；不改为 Path |
| `crates/domain/src/fingerprint.rs` | domain | KEEP AND DECOUPLE | 身份规范化/版本化哈希保留；`node_auth` 协议特定部分随模型 |
| `crates/fetch/src/lib.rs` | fetch | KEEP | 受控 HTTP 客户端（重定向/超时/大小/IP 钉扎） |
| `crates/fetch/src/ssrf.rs` | fetch | KEEP | SSRF 防护（BLOCKED 段/IP 分类/DNS 解析）；通用安全原语 |
| `crates/filter/src/{ast,parse,eval,p5_tests,lib}.rs` | filter | KEEP AND DECOUPLE | 类型化 AST/解析/求值；白名单/深度限制 |
| `crates/filter/src/sql.rs` | filter | DEFER（保留） | 旧表列名专用 SQL 下推；无 DB 后仅作参考；本阶段不删 crate，保留文件但标旧模式 |
| `crates/lifecycle/src/{state,transitions,ops,lib}.rs` | lifecycle | REMOVE | 旧状态机/清理；随 worker/database 删除 |
| `crates/observability/src/{lib,redact}.rs` | observability | KEEP | tracing + 脱敏；通用 |
| `crates/payload-crypto/src/lib.rs` | payload-crypto | KEEP | XChaCha20-Poly1305 对称 AEAD；独立安全存储组件 |
| `crates/registry/src/{source,node,reconcile,sponsor,lib}.rs` | registry | REMOVE | 旧源/节点服务、抓取对账、Sponsor |
| `crates/scoring/src/engine.rs` + `p4_tests.rs` | scoring | KEEP AND DECOUPLE | 纯 EWMA 算法 + 黄金夹具测试保留；无 DB |
| `crates/scoring/src/params.rs` + `persist.rs` | scoring | REMOVE | 从 `configs` 读参数/写 `node_scores` 的 SQLx I/O；无 database 后无用途 |
| `crates/vproxy-adapter/src/{lib,uri,connection}.rs` | vproxy-adapter | OPTIONAL ADAPTER | 解析器 25 测试；保留为兼容工具 |

## 主要数据结构裁决表

| 数据结构 | 分类 | 依据 | 后续动作 |
|---|---|---|---|
| `NormalizedNode`（`domain/src/node.rs:45-63`） | **EXTRACT / OPTIONAL ADAPTER** | 代理协议/凭据/传输/TLS/来源上下文字段；`source_context` write-only（`rg '\.source_context'` 无读取）；`raw_config_reference` 实际在 `node_payloads` 加密（`database/src/reconcile.rs:83-89`） | 保留为可选适配器模型；**不改名 Path**；未来 Host Adapter 专属数据 |
| `Credential` / `Transport` / `TlsSettings`（`node.rs:7-35`） | **EXTRACT / OPTIONAL ADAPTER** | 代理协议专属；`Credential::None` 死变体（无引用） | 随 NormalizedNode；未来按适配器接口重设 |
| `SubmitRequest`（`checker/src/types.rs:22-31`） | **KEEP AND DECOUPLE** | 字段 `run_id/checker_tag/vendor/presets/nodes`；vendor/presets/nodes[].payload 是 MiaoSpeed 专有（A 专题 Q2） | 保留 crate；未来把 vendor/presets/payload 下沉到 adapter 内部，通用接口只留 node id + 测量参数 |
| `CheckResult` / `InitialResult` / `DeepResult`（`types.rs:42-63`） | **KEEP AND DECOUPLE** | initial.latency/deep.avg_latency/jitter/speed/region 是通用测量数据；streaming/metadata 无下游（`database/src/check.rs:26-27` 只存 metrics jsonb） | 保留 crate；未来通用化时保留通用字段，streaming/metadata 留 adapter |
| `NormalizedCheckResult` / `normalize` / `reconcile`（`result.rs:13-84`） | **KEEP** | 纯函数、4 个 p3 测试；当前 crate 外零调用（worker 手工重复实现） | 保留；未来统一调用点 |
| `ewma-v1` / `ScoreParams` / `ScoreComponents` / `ScoreResult`（`scoring/src/engine.rs:2,19-65`） | **KEEP AND DECOUPLE** | `compute_score` 纯函数；空/NaN/`min_samples` 问题见 B.3/B.5；全仓无调用方（E 专题 Q7） | 保留纯算法与测试；删除 `params.rs`/`persist.rs`；技术债见 INVESTIGATE |
| 订阅/来源/Sponsor 类型（`distribution/src/subscription.rs:14-59`、`registry/src/sponsor.rs:14`、`api-contract/schemas.rs`） | **REMOVE** | 全部服务旧订阅/管理产品 | 随 crate 删除；archive 保留 |
| 数据库行模型（`database/src/models.rs:7,26`、`check.rs:36`、`payload_store.rs:11`） | **REMOVE** | 旧 PostgreSQL schema 映射 | 随 database 删除；`DATA-MIGRATION.md` 记录 schema 供迁移参考 |

## 非代码资产裁决表

| 资产 | 分类 | 依据 | 后续动作 |
|---|---|---|---|
| `web/vben-admin`（17 src 文件、8 业务页；dist 双份提交） | **REMOVE** | `web/vben-admin/src/router/routes/modules/phlogo.ts:14-64`、`views/phlogo/*.vue`、`api/phlogo.ts`；CI `web-build` | 删除 `web/` 与 `deploy/web-dist`；archive 保留 |
| `migrations/`（18 组 up/down、14 表） | **REMOVE（新 main）** | `migrations/0001-0018`；旧 DB schema；用户数据库不动 | 新 main 删除；`DATA-MIGRATION.md` 记录现状与方案；archive 保留 |
| CI workflows（`.github/workflows/ci.yml` 9 jobs） | **REPLACE** | `ci.yml:87-90` docker、`:225-380` subscription-loop、`:122-147` web-build、backup-restore 全依赖旧产品 | 替换为仅 `cargo metadata/check/test/clippy` 的 trim-verify；旧 CI 在 archive 保留 |
| Docker / deploy（`deploy/`、`Dockerfile.*`、`compose.yaml`、`Caddyfile`、`substore-sidecar`） | **REMOVE** | `deploy/compose.yaml` 服务 postgres/curse/worker/miaospeed/caddy；`substore-sidecar/server.mjs:18` 引用 `distribution::mihomo_yaml` | 新 main 删除；archive 保留；`deploy/.env` 为本地 ignored 文件，不纳入提交、不删除用户密钥 |
| `README.md` 与领域 docs（`docs/*.md`、`docs/rebuild/`） | **REWRITE / ARCHIVE** | README.md:12-14 旧产品定位；docs/rebuild 为旧重构记录 | README 重写为新项目说明；旧领域 docs/rebuild 移到 `docs/archive/` 并加标注；不删除 |
| `api/openapi` | **ARCHIVE** | `api/openapi/spec.*` 旧 API 契约 | 移到 `docs/archive/legacy-product/openapi/`；不删除 |
| `scripts/backup.sh`、`restore.sh`、`runtime.sh`、`run-local-from-ci.sh`、`scripts/ci/*` | **REMOVE（新 main）** | 旧部署/备份/CI 订阅闭环脚本 | 删除；archive 保留 |
| `assets/phlogo.png` | **KEEP** | 品牌图，可用于新 README | 保留 |

## 六专题问答

本阶段全部六专题已在 `_evidence/phase2-audit.md` 逐问作答，结论摘要：

### A. MiaoSpeed
- `SubmitRequest`/`CheckResult` 字段与计划前提一致（`types.rs:22-62`）。
- checker 是 leaf crate，可独立存在；`normalize`/health 为通用纯函数但当前外部零调用（worker 重复实现）。
- MiaoSpeed 协议保留为 **OPTIONAL ADAPTER**；用户端测活迁移 **DEFER**；`debug_frame` 无门控与 `wss://` 缺失记录为风险。

### B. Scoring
- `ewma-v1` 纯算法在 `engine.rs`，与 SQLx/UUID 的耦合只在 `params.rs`/`persist.rs`。
- 除零/空记录/-1 映射正确；发现 `min_samples` 未执行、NaN 参数穿透、`persist.rs:83-85` f64→i32 截断三个问题。
- 保留算法与测试作为 baseline；**KEEP AND DECOUPLE**（纯核心）。

### C. Node Domain
- `NormalizedNode` 全部字段核对；`source_context` write-only，`raw_config_reference` 已迁 `node_payloads`，`identity_hash` 是旧 DB 去重键。
- domain 是干净叶子但只服务旧代理链路；解析器 25 测试、无 VProxy 依赖。
- vproxy-adapter 建议 **OPTIONAL ADAPTER**；`Node` 不改名 `Path`。

### D. payload-crypto
- XChaCha20-Poly1305 对称 AEAD（32B key / 24B random nonce / AAD=node id）；**不是**后量子公钥算法。
- 全仓无 PQC/KEM/签名实现或依赖。
- 若保留节点凭据则 **KEEP AND DECOUPLE**；若不保存凭据则 **REMOVE/DEFER**；本阶段保留安全组件。

### E. PostgreSQL / Apalis / Axum / SQLx
- 7 个 crate 直接依赖 sqlx/apalis/axum（curse/worker/database/registry/lifecycle/scoring；fetch 仅 dev axum）。
- 迁移 18 组、14 张表；SQLx 只启用了 postgres feature，无 SQLite/sled/redb 等本地存储。
- 引擎核心不需要数据库/Apalis/Axum；`scoring` 全仓无调用方。旧 app/database/registry/lifecycle 全部 REMOVE。

### F. Fetch / Subscription / Distribution / Admin UI
- 旧订阅分发链路、Sponsor、模板、Clash/sing-box/Base64、管理面板、旧管理 API 全部可定位到文件/行号。
- 通用可抽取：SSRF/HTTP 策略（fetch）、表达式解析（filter）、脱敏（observability）、限流/PROXY protocol（归档参考）。
- `distribution`/`registry`/`apps/curse`/`apps/worker`/`web/`/`migrations/`/`deploy/` 删除；`fetch`/`filter`/`observability` 保留。

## INVESTIGATE 清单

| 项 | 缺失证据/问题 | 补证方式 | 兜底处理 |
|---|---|---|---|
| `checker-miaospeed::debug_frame` 无 `PHLOGO_DEBUG_FRAMES` 门控 | `adapter.rs:221` 注释 vs `:274` 无条件 `eprintln!` | 在 CI 上跑 check_wiring/协议测试并观察 stderr；确认是否有意默认开启 | 本阶段不改行为；记录为技术债 |
| `wss://` 能力缺失 | `rg 'wss://'` 源码零命中；tungstenite 无 TLS feature | 未来若需要 TLS 端点，增加 `tokio-tungstenite` TLS feature 并加测试 | 当前只支持 `ws://`；文档同步标注 |
| `scoring` 的 `min_samples` 未执行 | `engine.rs:44,73` vs `params.rs:63` | 未来接新引擎时把 `min_samples` 作为显式输入并补测试 | 暂不修；`TRIM-DECISIONS` 记录 |
| `scoring` NaN 参数穿透 | `clamp01` 对 NaN 返回 NaN（`engine.rs:67-69`） | 未来在 core 入口加 `is_finite` 守卫并写回归测试（需 red-green） | 暂不修；生产 `load_params` 已过滤 `is_finite`（`params.rs:28`） |
| `scoring::persist.rs` f64→i32 截断 | `persist.rs:83-85` | 随 `persist.rs` 删除后不再存在；若保留需 `try_into` | 本阶段删除该模块 |
| `vproxy-adapter` sing-box `reality` 恒 None | `lib.rs:194` 与 Clash `lib.rs:132-142` 不对称 | 若保留解析器，补 sing-box reality 解析 + 测试 | 本阶段保留现状；记录技术债 |
| `domain::source_context` write-only | `rg '\.source_context'` 无读取 | 若未来抽适配器模型时删除字段；当前保留 | 本阶段不改；记录 |
| `domain::identity_material()` 与实际 `compute_identity()` 双实现 | `node.rs:79-90` vs `fingerprint.rs:172-191` | 未来抽适配器时统一 canonical 序列化；补对拍测试 | 本阶段不改 |
| `app-config` 去留 | E 审计将其列为纯库 KEEP；但无 binary 消费者 | 本阶段按“无消费者 + 旧配置面”判 REMOVE；若未来需要配置可重建 | 已裁决 REMOVE |
| `filter::sql.rs` 旧表列名 | `sql.rs:228,249` 引用 `s.health/n.region/sc.score` | 未来按新 schema 重写；本阶段保留文件但标旧模式 | 保留 crate，不删 sql.rs |

## 与用户初步建议的冲突

> 计划 §6.4 的批次表、§4 的裁决提示属于初步建议，不是最终裁决；以下为源码证据与建议不一致之处。

| 冲突点 | 用户初步建议 | 源码证据 | 最终裁决 |
|---|---|---|---|
| `filter` 是否作为旧产品 crate 删除 | 计划 §6.4 B1 将 `filter` 与 `distribution` 并列为叶子旧产品 crate | `crates/filter/Cargo.toml` 仅 serde/serde_json/thiserror/uuid，无 sqlx/axum/domain；`p5_tests.rs` 7 个通用过滤测试；F 专题建议 KEEP | **KEEP AND DECOUPLE**（不按 B1 删除） |
| `config` crate 名称 | 计划对象清单写 `crates/config` | 实际 package 为 `app-config`（`cargo metadata` 实测） | 按实测记录；决定 REMOVE |
| MiaoSpeed 是否整体删除 | 计划提示“不要把 MiaoSpeed 删得过于草率” | 11 个测试、golden 签名、leaf crate、已部署 | **OPTIONAL ADAPTER** 保留 |
| PostgreSQL 是否跟随旧项目保留 | 计划提示“不要因为旧项目用 PostgreSQL 就让新引擎也必须部署 PostgreSQL” | E 专题：核心无 sqlx；旧 DB 只在 apps/database/registry/lifecycle | **REMOVE** 旧 DB 层；新核心纯库 |
| 本地验证 vs GitHub Actions | 计划 §1.5 要求每批本地跑 `cargo check/test/clippy` | 用户在本次命令中明确要求“编译等等重量级都要在 GitHub Actions 做，本机只做语言检查” | 采用用户当次指令：CI 跑 check/test/clippy；本地只跑 `cargo metadata`/`cargo fmt --check`；差异记录在最终报告 |

## 冲突待决

| 冲突项 | A 方证据 | B 方证据 | 保守处理 |
|---|---|---|---|
| `crates/vproxy-adapter` 去留 | 专题 C：解析器自包含、无 VProxy 依赖、25 个测试、旧产品迁移仍需 `reparse_raw_node`，建议 **OPTIONAL ADAPTER** | 专题 F：生产消费方只有 `worker`（已删），若新产品不导入节点可 **REMOVE** | **按保守处理保留为 OPTIONAL ADAPTER**；不删除，标注「仅兼容工具、默认不进入核心」 |
| `crates/distribution` 的算法（配额/采样）是否 EXTRACT | 专题 F：`compute_quotas`/`select_with_preset` 算法本身可独立，若未来有分发需求可 EXTRACT | 专题 F 同时建议整 crate REMOVE；新产品目标不含订阅分发 | **REMOVE**（算法只留 archive 参考，不新建 crate） |
| `crates/app-config` 去留 | 专题 E：零 sqlx/apalis/axum，纯库，可 KEEP | 无 binary 消费者；配置字段全是旧 server/database/auth | **REMOVE**（若未来需要，重建更干净） |

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `f183754`）的当前裁决；本节以上的内容是历史记录（Rust 裁剪裁决），不代表当前实现。当前裁决只针对 Go Core 的路径与决策层，不追溯修改历史裁剪结论。

### 本轮新裁决

| 决策 | 依据 | 后果 |
|---|---|---|
| **新增路径类型，但 `domain.Node` 不动** | `domain/path.go` 与 `domain/observation.go` 以追加方式引入 `PathTemplate`/`PathInstance`/`Observation`；`domain/node.go`、`catalog.go`、`state.go` 未改 | 节点级调用方无需迁移；路径调用方获得独立决策对象；两者可并存 |
| **`ewma-v1` 冻结** | `scoring/engine.go` 与 `scoring/engine_test.go` 的 golden `0.967722` 未改；`selection/decision_test.go` 断言 EWMA profile 不参与实时排序 | 长期评分只作解释；实时决策使用工作负载策略的字典序 rank keys；不因新功能回归既有评分基线 |
| **决策引擎独立于 legacy Selector** | `selection/decision.go` 新增 `DecisionEngine`；`selection/selection.go` 的 `Selector` 未改 | 节点时代 API 保留；路径 API 是追加层；两条路径各有测试 |
| **本地 daemon 与 IPC 暂缓** | 当前是嵌入式库，无进程/监听/HTTP 服务；只有类型契约和运行环 | 不声称存在 daemon；未来最小 HTTP 面（`/v1/paths`、`/v1/observe`、`/v1/recommend`、`/v1/health`）写入 `docs/implementation/ROADMAP.md`，并要求 fail-open |
| **不新增代理引擎适配器** | 只有 `adapters/generic`（宿主中立）与 `adapters/standalone`（直连参考）；Core 不 import adapters | Mihomo/Xray/sing-box 仍是 DEFER；凭据与引擎配置不进入 Core；适配器必须证明流量走请求的路径 |
| **存储追加而非破坏式迁移** | `storage/store.go` 的 `storeData` 增加 `paths`/`recommendations`/`feedback`（omitempty）；`runs` 键名与旧字段名不变 | 旧 `{"runs":[...]}` 文件可直接加载；无数据库迁移脚本；旧二进制可读新文件但回写会丢新集合（见 `docs/implementation/MIGRATION.md`） |
| **保留默认值改为更保守的保留策略** | `config.Default()` 的 run 保留从 14 天/10 万改为 90 天/50 万；辅助记录 90 天/10 万；0 关闭裁剪 | 默认保留更久，但不是自动删除用户库；显式配置优先 |
| **安全目标校验进入 Core** | `security/guard.go` 提供 host/port/CIDR allow/deny、metadata 拒绝、DNS rebinding 防护；`config → security` 成为新依赖边 | 测量目标在拨号前校验；不存储凭据；与旧产品凭据/数据库无关 |
| **调度器扩展路径作业与周期探测** | `scheduler/scheduler.go` 新增 heavy/light 预算、path 作业、`WaitIdle`；`scheduler/periodic.go` 新增自适应/懒探测/空闲暂停/Trigger | 节点作业保持原签名；路径作业必须用 `SubmitPath` |
| **netem 自动场景、QUIC、IPv6 STUN、WASM、PQC、多跳编排、MPTCP、连接迁移、Pareto/ML、移动省电模式均 DEFER** | 当前环境（WSL2 非 root、无 `tc`）或依赖的宿主能力不存在 | 在 `docs/implementation/ROADMAP.md` 逐项列出触发条件；未实现项不得写成已实现 |

### 未改变的历史结论

- `archive` 分支与 `docs/archive` 的历史资料未删除、未改写。
- Rust 阶段的 REMOVE/KEEP/EXTRACT 裁决仍按其历史语境成立；本节不把 Rust crate 结论套用到 Go 包。
- CI 工作流结构未因本轮文档工作而修改；文档只追加本节。
