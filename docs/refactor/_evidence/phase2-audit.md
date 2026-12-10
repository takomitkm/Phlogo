# Phase 2 — 六专题审计证据

> 生成阶段：Phase 2（只读）。所有结论均带 `path:line` 或命令输出片段。
> 分支：`main`（Phase 0 后从 `archive` 分出；审计时 HEAD `c21139f` 之前为 `cd3d542`）。
> 本文件是裁决依据，不是最终裁决表；最终裁决见 `TRIM-DECISIONS.md`。

## 专题 A：MiaoSpeed Checker

审计对象：`crates/checker-miaospeed/`、`apps/worker/src/check_job.rs`。

### A.1 接口事实核对

`SubmitRequest` — `crates/checker-miaospeed/src/types.rs:22-31`：

| 字段 | 行号 | 类型 | 说明 |
|---|---|---|---|
| `run_id` | `types.rs:24` | `Uuid` | `check_runs.id`，幂等键 |
| `checker_tag` | `types.rs:25` | `String` | 视图标签 |
| `vendor` | `types.rs:27` | `String` | `"Local"`（直连）或 `"Clash"`（payload = mihomo 代理配置） |
| `presets` | `types.rs:29` | `Vec<String>` | MiaoSpeed Matrix 白名单名 |
| `nodes` | `types.rs:31` | `Vec<VendorNode>` | `VendorNode{internal_node_id, vendor_id, payload}`（`types.rs:34-39`） |

`CheckResult` — `types.rs:42-47`：

| 字段 | 行号 | 类型 |
|---|---|---|
| `internal_node_id` | `types.rs:43` | `Uuid` |
| `initial` | `types.rs:45` | `InitialResult { latency_ms: i32 }`（`types.rs:50-52`） |
| `deep` | `types.rs:46` | `Option<DeepResult>` |

`DeepResult` — `types.rs:55-62`：`avg_latency_ms: i32`、`jitter_ms: i32`、`speed_kbps: i32`、`region: Option<String>`、`streaming: Value`、`metadata: Value`。

结论：字段与计划 §4.1 的既有接口事实完全一致；`CheckResult` 是 Gnosis 侧类型（`types.rs:1` 注释 “Not MiaoSpeed-native shapes”），不是 MiaoSpeed 原生帧。

### A.2 归一化/健康逻辑

- `NormalizedCheckResult` — `crates/checker-miaospeed/src/result.rs:13-24`：`node_id/checker_tag/run_id/checked_at/initial/deep/region`。
- `normalize` — `result.rs:36-63`：纯结构映射，盖章 `ctx`，过滤空 region；无协议字段解析。
- `reconcile` — `result.rs:67-84`：按 `node_id` 去重（first wins），返回未上报节点 id。
- `health_from_result` / `should_overwrite` / `cross_tag_alive` — `health.rs:25-62`。

**发现（层次重复）**：`normalize`/`reconcile`/`NormalizedCheckResult`/`health_from_result` 在 `crates/checker-miaospeed` 外**零调用**；worker 在 `apps/worker/src/check_job.rs:548-564` 手工把 `CheckResult` 拼成 `CheckResultRow`，`cross_tag_alive` 由 `crates/lifecycle/src/ops.rs:158-174` 的 SQL `bool_or` 重写。证据：`rg -n '\b(normalize|reconcile|NormalizeContext|NormalizedCheckResult)\b' apps crates --glob '!crates/checker-miaospeed/**'` 无相关命中。

### A.3 独立性（WebSocket 适配器）

```text
$ rg -n 'sqlx|apalis|axum' crates/checker-miaospeed/src
（无输出，exit=1）

$ cargo tree -p checker-miaospeed --depth 2
checker-miaospeed v0.1.0
├── base64 / chrono / futures-util / serde / serde_json / sha2 / thiserror / tokio / tokio-tungstenite / uuid
[dev-dependencies]
└── anyhow

$ cargo tree --workspace -i checker-miaospeed
checker-miaospeed v0.1.0
└── worker v0.1.0
    └── curse v0.1.0
```

结论：`checker-miaospeed` 是无内部依赖的 leaf crate；源码零 `sqlx/apalis/axum`；反向依赖只有 `worker → curse` 一条链。**可独立存在、独立编译、独立测试**。

WebSocket 实现：`adapter.rs:7` `use tokio_tungstenite::{connect_async, tungstenite::Message}`；连接 `adapter.rs:43-46`；发送 `adapter.rs:49-51`；接收循环 `adapter.rs:58-80`（仅 `Message::Text`，`serde_json::from_str` 在 `:62`，终态 `Result` 帧在 `:70-74`，提前 Close 报 `Protocol` 在 `:81-85`）。

**能力缺口**：`wss://` 在生产代码零出现（`rg -n 'wss://' . --glob '!docs/**' --glob '!*.lock'` 无输出）；`tungstenite` 依赖树无 `rustls`/`native-tls` feature。当前只支持 `ws://`；文档称支持 `wss://` 的说法与依赖事实不一致（见 `docs/rebuild/01-p0-upstream-verification/p0-02-miaospeed.md:90,105`）。

**调试日志缺陷**：`adapter.rs:227-275` 的 `debug_frame` 注释声称由 `PHLOGO_DEBUG_FRAMES` 控制（`adapter.rs:221`），但函数体无任何 env 检查；`adapter.rs:64` 对每个文本帧无条件调用，`adapter.rs:274` 无条件 `eprintln!`。生产路径会持续输出帧日志（Payload 已脱敏）。`rg -n 'PHLOGO_DEBUG_FRAMES' .` 只命中该注释行。

### A.4 七问作答

**Q1 哪些结果字段是通用测量数据？**
`internal_node_id`（`types.rs:43`）、`InitialResult.latency_ms`（`types.rs:51`）、`DeepResult.avg_latency_ms`（`:56`）、`jitter_ms`（`:57`）、`speed_kbps`（`:58`）、`region`（`:59`），以及归一化后的 `run_id/checker_tag/checked_at/node_id`（`result.rs:14-19`）。这些被 `crates/database/src/check.rs:38-44`、`crates/scoring/src/persist.rs:69-85` 直接消费。

**Q2 哪些只是 MiaoSpeed 专有协议字段？**
`SubmitRequest.vendor`（`types.rs:27`，`"Local"`/`"Clash"`）、`presets`（`:29`，Matrix 白名单）、`nodes[].payload`（`:38`，Clash/mihomo 代理对象）、`VendorNode.vendor_id`（`:37`，`ProxyInfo.Name` 映射）、`DeepResult.streaming`/`metadata`（`:60-61`，仅存 `metrics` jsonb，无下游消费者）、以及整个 `protocol.rs`（`BUILDTOKEN_KEY` `protocol.rs:14`、`hash_miao_speed` `:17`、`build_request_body` `:42`、`sign_request` `:106`、`finalize_request` `:111`）。

**Q3 WebSocket 适配器是否能独立存在？**
能。证据见 A.3：leaf crate、零 `sqlx/apalis/axum`、反向依赖仅 worker；`examples/live_check.rs:8,47-48` 可独立驱动真实端点。

**Q4 是否值得把 Checker 抽象为通用 Measurement Backend？**
值得，但当前抽象未完成：`Checker` trait（`adapter.rs:17-21`）仍是 `submit/collect/status` 两段式，生产实际只调用 `check`（`apps/worker/src/check_job.rs:526,532`；`adapter.rs:199-204` 注释自认 MiaoSpeed 是同连接推流）；建议未来把接口改为「提交并等待终态」，但本阶段**不实现**新的 Measurement Engine（计划 §0.3 明确不做）。

**Q5 测试执行位置是否必须从远程测活服务器迁移到用户端？**
当前不必须。执行点是 worker，端点由 `PHLOGO_CHECKER_WS_URL` 注入（`apps/worker/src/check_job.rs:384-385`，`deploy/compose.yaml:73-79`）；payload 在 DB 加密（`check_job.rs:397-419`），只有 worker 持有 `PHLOGO_PAYLOAD_KEY`（`deploy/compose.yaml:60`）；`vendor_id = n.id.to_string()`（`check_job.rs:514`）依赖 DB 节点 id。迁移到用户端需要重新设计 payload 交付与密钥分发，成本高，当前无必要性 → **DEFER**。

**Q6 现有协议适配是否可以保留为可选 Adapter？**
可以，且最合适。协议 100% 绑定 MiaoSpeed 4.7.9（`protocol.rs:1-14`），有 golden 签名测试（`protocol.rs:126-142`），compose 已部署（`deploy/compose.yaml:73-79`），MiaoSpeed AGPL/Mihomo GPL 通过进程边界隔离（`docs/THIRD_PARTY.md:4,12-13`）。删除会推翻 P0-02 已验证链路 → **OPTIONAL ADAPTER**。

**Q7 有没有可以直接保留的测试、协议序列化或归一化逻辑？**
有三块：
1. `protocol.rs` 的 `build_request_body`/`hash_miao_speed`/`sign_request`/`finalize_request`（`protocol.rs:42-118`）+ 3 条 golden 测试（`protocol.rs:125,144,162`）。
2. `result.rs` 的 `normalize`/`reconcile` 和 `health.rs` 纯函数（`result.rs:36-84`、`health.rs:25-62`）+ `p3_tests.rs:33-117` 4 条测试。
3. `mock.rs` 的 `MockMiaoSpeed`（验签路径与真实服务端共用，`mock.rs:52-56`）+ `ws_tests.rs:25-113` 4 条测试。

### A.5 测试覆盖

`rg -n '#\[test\]|#\[tokio::test\]' crates/checker-miaospeed` 共 **11 个**：`protocol.rs` 3、`ws_tests.rs` 4、`p3_tests.rs` 4。worker 侧 `apps/worker/tests/check_wiring.rs` 21 个测试驱动同一 crate（mock 在 `check_wiring.rs:26-140`），其中多项需要 `DATABASE_URL`，无则跳过（`check_wiring.rs:17-22`）。

### A.6 初步分类

| 对象 | 分类 | 理由 |
|---|---|---|
| `checker-miaospeed`（协议 + adapter） | **OPTIONAL ADAPTER** | leaf、golden 协议测试、已部署、许可边界；不应删除 |
| `result.rs` normalize/reconcile + `health.rs` | **KEEP AND DECOUPLE** | 纯函数、测试完整，可上提为通用测量数据层；当前外部零调用且 worker 有重复实现 |
| `Checker` trait | **EXTRACT（未来）** | 当前 submit/collect 方法与真实协议不符；本阶段不实现新引擎，只记录方向 |
| `debug_frame` | **INVESTIGATE** | 注释称 `PHLOGO_DEBUG_FRAMES` 门控，实际无条件输出；需确认是缺陷还是有意默认开启 |
| 用户端测活执行 | **DEFER** | payload 加密 + 密钥分发成本高，当前无必要性 |

## 专题 B：Scoring

审计对象：`crates/scoring/`（5 个源文件，541 行）。

### B.1 版本与参数

- `SCORE_VERSION = "ewma-v1"` — `crates/scoring/src/engine.rs:2`；对外再导出 `persist.rs:91`、`lib.rs:18`。
- `compute_score` — `engine.rs:72` 是唯一计算入口（Go `scoring.go:113-188` 的移植，`engine.rs:1`）。
- EWMA 权重 `w = alpha.powi(i)` — `engine.rs:104`；新记录 i=0 权重最大。
- 默认参数 — `engine.rs:28-39`：`alpha=0.7`、`w_latency=0.7`、`w_stability=0.3`、`w_speed=0.55`、`latency_curve_k=0.3`、`jitter_linear_threshold_ms=200.0`。
- 上限常量 — `engine.rs:4-6`：`MAX_LATENCY_MS=3000`、`MAX_JITTER_MS=1000`、`MAX_SPEED_KBPS=163840`。

### B.2 耦合分析

```bash
$ rg -n 'sqlx|FromRow|QueryAs|postgres|Uuid|uuid' crates/scoring/src
params.rs:9  use sqlx::PgPool;
params.rs:14 sqlx::query_scalar(...)
persist.rs:3  use sqlx::PgPool;
persist.rs:4  use uuid::Uuid;
persist.rs:10 pub node_id: Uuid
persist.rs:25,51,68 sqlx::query / query_as
persist.rs:65 node_id: Uuid
```

- `engine.rs` 完全纯算法：无 `sqlx`、无 `uuid`、无 `serde`、无 `anyhow`；`DeepCheck`、`ScoreParams`、`ScoreResult`、`clamp01`、`compute_score` 只依赖标准库数学。
- `params.rs` / `persist.rs` 是 I/O 层，硬依赖 `sqlx::PgPool` 与 `uuid::Uuid`。
- `cargo tree -p scoring --depth 2` 显示 scoring 直接编译依赖 `anyhow/serde_json/sqlx/uuid`，即使只用 `compute_score` 也会拉入 SQLx。

### B.3 算法审查（逐项）

1. **空 records**：`engine.rs:73-88` 返回 `score=0.0`、`ScoreStatus::InsufficientData`、`speed_score=None`，不 panic，正确。
2. **除零**：
   - `sum_w` 在 `alpha∈(0,1]` 时 `alpha^0=1`，恒 ≥1，不会除零（`engine.rs:90-92,109-110`）。
   - `total_q = w_lat_w + w_stab` 为 0 时回退 `(0.7,0.3)`（`engine.rs:133-138`）。
   - `t = clamp01(jitter_threshold/1000)` 为 0 或 1 时回退 `70/1000`（`engine.rs:121-123`）。
   - `ln(1+k)` 中 `k<=0` 回退 0.3（`engine.rs:114-116`）。
3. **权重全 0**：`w_latency=w_stability=0` 回退默认权重；`w_speed=0` 等价于忽略速度（`engine.rs:148`），行为合理。
4. **未知指标**：
   - `avg_latency_ms=-1` → `MAX_LATENCY_MS`（`engine.rs:98-100`）；
   - `jitter_ms=-1` → `MAX_JITTER_MS`（`engine.rs:101-103`）；
   - `speed_kbps=0`（untested）→ `Some(0.0)`，会拉低总分（`engine.rs:144`），与 Go baseline 一致（`lib.rs:5-6`）；
   - 负 speed 跳过速度分支（`engine.rs:144`）。
5. **NaN / Infinity**：这是实际缺陷。
   - `clamp01` 直接 `v.clamp(0.0,1.0)`（`engine.rs:67-69`）；Rust `f64::clamp` 对 NaN 返回 NaN。
   - `alpha <= 0.0 || alpha > 1.0`（`engine.rs:90`）对 `NaN` 比较为 false，NaN 穿透；
   - `k <= 0.0`（`:114`）、`t <= 0.0 || t >= 1.0`（`:121`）、`total_q <= 0.0`（`:134`）同样对 NaN 为 false；
   - 结果：`ScoreParams { alpha: NaN, ... }` → `score: NaN, status: Ok`，无告警。
   - 通过 `load_params` 读取 params 时有 `v.is_finite()` 过滤（`params.rs:28`），所以生产配置路径不触发；但直接构造 `ScoreParams`（测试、未来复用）会触发。
6. **`min_samples` 未被实际执行**：`ScoreStatus::InsufficientData` 文档写 “fewer than `score_min_samples` records; score not written”（`engine.rs:44`），但 `compute_score` 只检查 `records.is_empty()`（`engine.rs:73`），从未与 `min_samples` 比较；`min_samples`（`params.rs:63`）被导出但无调用点。最小复现：`score_min_samples=5`、传入 2 条记录 → 返回 `Ok` + 有效 score。
7. **`persist.rs:83-85` f64→i32 截断**：数据库 `float8` 转 `i32` 用 `as` 截断；`speed_kbps=999999999999.0` 会产生不可预测值。实际数据范围受 `MAX_SPEED_KBPS` 约束，风险低，但属潜在溢出。
8. **`engine.rs` 无 `unwrap`/`expect`**；`persist.rs` 的 `as` 转换见上。

### B.4 测试覆盖

`rg -n '#\[test\]|#\[cfg\(test\)\]' crates/scoring`：`p4_tests.rs` 5 个（`ewma_baseline_fixture:17`、`unreachable_record_worst_case:53`、`rounds_to_6_decimals:71`、`returns_version_and_insufficient_data:90`、`node_avg_ignores_zero_scores:98`），`params.rs` 2 个（`decimals_and_percents_agree:80`、`curve_k_keeps_small_values:90`）。
覆盖缺口：无 NaN 参数测试、无 `alpha=0/1` 边界、无权重全 0、无 `latency_curve_k` 极端值、无多记录衰减；DB 测试 D 在无 `DATABASE_URL` 时静默跳过（`p4_tests.rs:102-106`）。

### B.5 六问作答

**Q1 现有算法是否有可复用价值？**
有，但有限。`compute_score`（`engine.rs:72-166`）是自包含的 EWMA 加权评分：延迟对数曲线、稳定性分段函数、速度混合。核心公式 `score = quality*(1-w_speed) + speed_score*w_speed`（`engine.rs:148`）可复用；但 `MAX_LATENCY_MS` 等常量与 Phlogo 业务绑定，跨项目需重定义。

**Q2 是否与 Node、UUID、SQLx、PostgreSQL 强耦合？**
算法层无耦合，crate 层强耦合：`engine.rs` 无 `sqlx`/`uuid`；`params.rs`/`persist.rs` 硬依赖 `sqlx::PgPool` + `uuid::Uuid` + `node_check_results`/`node_scores` 表（`persist.rs:25,51,68`）。`cargo tree -p scoring --depth 2` 证实 `sqlx`、`uuid` 为直接编译依赖。

**Q3 是否应把纯算法部分提取为无数据库依赖的核心？**
应该，建议 **EXTRACT**。`engine.rs` 166 行纯算法；`lib.rs:10-12` 已按模块拆分；提取后 `params.rs`/`persist.rs` 只作为 I/O 适配层。

**Q4 EWMA 是否只适合历史质量统计、不适合实时路径选择？**
是。EWMA 依赖历史记录序列（`engine.rs:104`），输入来自 `recent_deep_checks` 查询最近 20 条（`persist.rs:63-88`）；空历史 `InsufficientData`（`engine.rs:73-88`）；alpha=0.7 时第 3 条新数据权重仅 0.343，滞后明显。实时路径选择需要即时信号，不能用 EWMA 直接替代。

**Q5 是否存在评分算法错误或对未知指标处理不当？**
存在：`min_samples` 文档与实现不一致（设计缺陷）；NaN 参数静默污染（`engine.rs:67-69,90,114,121,134`）；`persist.rs:83-85` f64→i32 截断。除零与 -1/0 指标处理本身正确。

**Q6 是否值得保留现有评分版本与测试作为 baseline？**
值得：`SCORE_VERSION="ewma-v1"` 已对外暴露（`engine.rs:2`；`persist.rs:91`），`p4_tests.rs:17-49` 黄金夹具锁定 `score=0.967722`，可作为版本对比与回归基线。分类 **KEEP AND DECOUPLE**。

### B.6 初步分类

| 对象 | 分类 | 说明 |
|---|---|---|
| `crates/scoring`（整体） | **KEEP AND DECOUPLE** | 保留 `ewma-v1` 算法与测试；I/O 层随旧数据库处置 |
| `engine.rs` 纯算法 | **EXTRACT** | 无外部依赖，抽为无 DB 核心（可保留在同一 crate 并删掉 persist/params，或独立 crate） |
| `params.rs` / `persist.rs` | **KEEP AND DECOUPLE / REMOVE** | 若旧 `configs`/`node_scores` 表被删除则无使用价值；可随旧数据库批次移除 |
| NaN / `min_samples` / f64 截断 | **INVESTIGATE / 技术债** | 记录在 `TRIM-DECISIONS.md` 与最终报告；本阶段不修改行为 |

## 专题 C：Node Domain

审计对象：`crates/domain/`、`crates/vproxy-adapter/`。

### C.1 `NormalizedNode` 字段

`crates/domain/src/node.rs:45-63`：

| 字段 | 行 | 类别 | 用途/证据 |
|---|---|---|---|
| `protocol` | `:47` | 身份 | 小写协议名；决定凭据/连接参数提取与 `nodeAuth` 指纹分支（`fingerprint.rs:54-92`） |
| `server` | `:48` | 身份 | 主机名/IP；DB `nodes.server`（`0001_init.up.sql:23`） |
| `port` | `:49` | 身份 | `u16` 端口；DB `nodes.port` |
| `credentials` | `:50` | 身份 | `Credential` 枚举：Uuid/Password/UsernamePassword/PrivateKey/Psk/Key/Tuic/None（`node.rs:7-17`） |
| `transport` | `:51` | 身份 | `Transport{kind,path,host,service_name}`（`node.rs:20-25`） |
| `tls` | `:52` | 身份 | `TlsSettings{enabled,sni,alpn,reality}`（`node.rs:29-35`） |
| `network_options` | `:53` | 身份 | 协议连接参数 JSON（ss cipher、vmess alterId、vless flow 等；`connection.rs:33-120`） |
| `display_name` | `:56` | 展示 | Clash `name`/sing-box `tag`/URI fragment；生产侧无读取，DB 不持久化 |
| `source_context` | `:57` | 来源追踪 | `source_id + fetch_run_id`（`node.rs:39-43`）；`rg '\.source_context'` 全仓无读取，是 write-only 字段 |
| `raw_config_reference` | `:58` | vendor 载荷 | 原始 Clash/sing-box 配置文本；实际存 `node_payloads` 加密（`database/src/reconcile.rs:83-89`）；`migrations/0012_node_payloads.up.sql:16` 清空 `nodes.raw_config_reference` |
| `identity_hash` | `:61` | 派生身份 | SHA-256 规范串前 16 字节 hex；`fingerprint.rs:172-199`；DB UNIQUE（`0001_init.up.sql:20`） |
| `fingerprint_version` | `:62` | 派生身份 | 当前 v2（`fingerprint.rs:14,23`）；v1→v2 迁移 `apps/worker/src/fingerprint_v2.rs:43-120` |

`identity_material()`（`node.rs:79-90`）只序列化身份字段，但实际 `compute_identity()`（`fingerprint.rs:172-191`）自行拼接规范串，**没有调用 `identity_material()`**；该方法是测试专用（`node.rs:137-144`、`vproxy-adapter/src/lib.rs:546-554`），存在双实现漂移风险。

### C.2 domain 类型与依赖

`rg -n '^\s*(pub )?(struct|enum|trait) ' crates/domain/src`：`Credential`（`node.rs:7`）、`Transport`（`:20`）、`TlsSettings`（`:29`）、`SourceContext`（`:39`）、`NormalizedNode`（`:45`）、私有 `IdentityMaterial`（`:66`）。无 trait/错误类型；`Credential::None` 全仓无构造/匹配（`rg 'Credential::None'` exit 1）；`thiserror` 在 `Cargo.toml:11` 声明但源码未使用。

```text
$ cargo tree --workspace -i domain --depth 1
domain v0.1.0
├── curse v0.1.0
├── database v0.1.0
├── registry v0.1.0
├── vproxy-adapter v0.1.0
└── worker v0.1.0
[dev-dependencies]
└── distribution v0.1.0
```

`rg -n 'use (crate|sqlx|apalis|axum|registry|distribution|fetch)' crates/domain/src` 只命中 `crate::node` 内部引用；domain 不依赖 SQLx/Apalis/Axum/registry/distribution/fetch。**它是干净的叶子**，但被旧产品链路包围。`apps/curse` 声明了 `domain` 依赖却无实际使用（`apps/curse/Cargo.toml:32`；`rg -n 'domain' apps/curse/src` 无命中）。

### C.3 vproxy-adapter 协议覆盖

文件：`lib.rs`（627 行）、`uri.rs`（903 行）、`connection.rs`（172 行）；`lib.rs:1-2` 明确 “minimal port; VProxy is NOT a dependency”。

| 输入格式 | 支持协议 | 证据 |
|---|---|---|
| Clash YAML | vmess、vless、trojan、anytls、hysteria2、hysteria、ss、shadowsocks、ssr、tuic、wireguard、snell、socks5/socks、http/https、mieru、sudoku | `lib.rs:43-99`、`:101-165` |
| sing-box JSON | 同一 `cred_for` 协议集合；`server_port`/`tls.server_name`/嵌套 transport | `lib.rs:167-216` |
| Base64 包装 | 解码后再尝试 URI 列表/Clash/sing-box | `lib.rs:305-323` |
| URI 列表 | ss、vmess、vless、trojan、hysteria2/hy2、tuic、socks5/socks、http | `uri.rs:268-277` |
| 明确跳过 | ssr、mieru 等未知 scheme | `uri.rs:746-752` |

已知限制：sing-box `tls.reality` 恒为 `None`（`lib.rs:194`，与 Clash reality 处理不对称）；vmess URI 端口只接受字符串（`uri.rs:333-336`）；URI 方言不支持 `hysteria://` v1、`ssr://`、`mieru://`；无外部 fixture 目录。

### C.4 `source_context` / `raw_config_reference` / `identity_hash` 使用点

- `source_context`：定义 `node.rs:39-42,57`；写入 `vproxy-adapter/src/lib.rs:160,211`、`uri.rs:178,407`；构造 `worker/src/fetch_loop.rs:84`、`fingerprint_v2.rs:92-95`、`registry/src/reconcile.rs:169-175`；**无读取**（`rg '\.source_context'` exit 1），DB 无列。属于旧抓取链路的冗余追踪字段。
- `raw_config_reference`：解析器写入 `lib.rs:161,212`、`uri.rs:179,408`；回填 `lib.rs:267-278`、`uri.rs:546-562`；`reparse_raw_node` 用于 v2 迁移（`lib.rs:327-341`）；DB 明文列已清空（`0012:16`）；实际存储 `node_payloads` 加密（`database/src/reconcile.rs:55-89`）。旧订阅产品专属。
- `identity_hash`：计算/写回 `domain/src/fingerprint.rs:172-199`、`worker/src/fingerprint_v2.rs:100-115`；DB UNIQUE + upsert（`0001_init.up.sql:20`、`database/src/repositories/node.rs:25-50`）；API/前端契约（`api-contract/src/schemas.rs:50`、`web/vben-admin/src/api/phlogo.ts:68`）。旧订阅产品数据库去重键。

### C.5 测试覆盖

| crate | 测试数 | 分布 |
|---|---:|---|
| `domain` | 14 | `node.rs` 1；`fingerprint.rs` 13 |
| `vproxy-adapter` | 25 | `lib.rs` 9；`uri.rs` 12；`connection.rs` 4 |

覆盖缺口：Clash 的 vless、sing-box 的 hysteria2/tuic/anytls/ss/wireguard/snell/socks5 无直接解析测试；Clash hysteria v1/ssr/sudoku/mieru/http 无测试；sing-box reality 无测试；无集成 fixture。

### C.6 逐问作答

**1. 当前节点模型是否仍有复用价值？**
作为「代理配置归一化/兼容导入模型」有较高价值：解析器自包含、无 DB/HTTP/异步依赖，覆盖 Clash/sing-box/Base64/URI 四类格式和 25 个测试。作为新产品通用核心领域模型价值有限：字段全部围绕“如何连接代理节点”，`identity_hash` 由代理凭据定义（`fingerprint.rs:54-92,172-191`），不是“测量哪条网络路径”的模型。

**2. 哪些字段只是旧订阅产品需要？**
`source_context`（write-only）、`raw_config_reference`（订阅重渲染/URI 导出/v2 迁移）、`display_name`（展示/导入）、`identity_hash`/`fingerprint_version`（旧 DB 去重/迁移）、`credentials`（生成可连接订阅；新产品是否保存凭据待决策）。

**3. 哪些可以作为某一种 Host Adapter 的专属数据？**
`protocol`、`credentials`、`transport`、`tls`、`network_options`、`raw_config_reference`、`display_name`、`server`/`port`（在未定义通用 Path/Endpoint 前）。`source_context` 属抓取编排层，不属于 Host Adapter。

**4. 是否应移出核心领域层？**
是。`crates/domain` 当前只有代理节点模型（`node.rs` 148 行 + `fingerprint.rs` 375 行），全部围绕代理订阅；直接/间接消费者全部在旧链路。建议 `KEEP AND DECOUPLE`：保留干净的 crate 边界，把 `NormalizedNode`/`fingerprint` 作为可选适配器模型，暂不作为新核心 Path 模型。**不要**把 `Node` 改名为 `Path`（计划红线）。

**5. 是否需要保留旧节点解析器作为独立插件或兼容工具？**
需要。解析器自包含、无 VProxy 依赖、25 个测试覆盖真实格式；旧产品迁移仍需 `reparse_raw_node` 解密 payload 后重建 v2 指纹。建议保留为 **OPTIONAL ADAPTER / 兼容工具**，默认不进入核心依赖图。

### C.7 初步分类

| 对象 | 分类 | 理由 |
|---|---|---|
| `crates/domain` | **KEEP AND DECOUPLE** | 干净叶子，无基础设施反向依赖；当前内容只服务旧代理模型，保留边界但不要当作新核心模型 |
| `NormalizedNode` / `Credential` / `Transport` / `TlsSettings` | **EXTRACT（到适配器模型）** | 代理协议专属字段；`source_context`/`display_name` 可从核心模型移除；禁止改名 `Path` |
| `crates/vproxy-adapter` | **OPTIONAL ADAPTER** | 纯解析器、25 测试、无 DB/HTTP；旧抓取/迁移依赖；保留为兼容工具 |
| `fingerprint.rs` | **KEEP AND DECOUPLE** | 通用规范化 + 版本化哈希可复用；`node_auth` 协议特定部分随适配器走 |
| `source_context` / `display_name` | **REMOVE（从核心模型）** | 无读取/无持久化；删除只需更新构造点与测试 |

## 专题 D：payload-crypto 与「后量子」能力

审计对象：`crates/payload-crypto/`（唯一源文件 `src/lib.rs`，271 行）。

### D.1 算法事实

- **XChaCha20-Poly1305（对称 AEAD）**：`lib.rs:5` 文档注释、`lib.rs:16-17` 导入 `XChaCha20Poly1305`/`XNonce`、`lib.rs:99-101` 构造 cipher。
- 密钥：32 字节（256-bit），`KEY_LEN=32`（`lib.rs:20`）。
- Nonce：24 字节，逐消息随机生成（`lib.rs:22,106-107`），解密显式校验长度（`lib.rs:132-137`）。
- AAD：`Payload { msg, aad }`（`lib.rs:112-115`、`:141-144`）；`aad_for(node_id)` 就是节点 UUID 字符串的 UTF-8 字节（`lib.rs:150-153`）。
- 密文结构 `Sealed { key_version, nonce, ciphertext }`（`lib.rs:27-32`）；`key_version` 当前恒 1（`lib.rs:24,119`）。
- **红线**：这是 256-bit 对称 AEAD，用于静态存储加密；**不是** ML-KEM、ML-DSA、Kyber、Dilithium、SPHINCS+、Falcon 或任何后量子公钥算法，也不提供 KEM/签名/前向保密。

### D.2 密钥来源与行为

- 环境变量 `PHLOGO_PAYLOAD_KEY`：`lib.rs:8,92-97`；支持 64 位 hex / base64/base64url（`lib.rs:63-89`）。
- `init_from_env()`：`lib.rs:161-172`：合法 key → `Ok(true)`；未配置/空 → 安装进程内 ephemeral key，`Ok(false)`（warn）；非法 key → `Err`，调用方启动失败（`apps/worker/src/main.rs:37-45`、`apps/curse/src/main.rs:11-19`）。
- 存储：`migrations/0012_node_payloads.up.sql:6-12` 建 `node_payloads(node_id,key_version,nonce,ciphertext,updated_at)`；同文件 `:17` 清空 `nodes.raw_config_reference`。
- 使用方：`database/src/reconcile.rs:83-89` 写入时 seal；`apps/curse/src/handlers/subscription.rs:163-168`、`apps/worker/src/check_job.rs:408-414`、`apps/worker/src/fingerprint_v2.rs:74-78` 读取时 open。`cargo tree --workspace -i payload-crypto`：直接依赖者 `curse`、`database`、`worker`（`registry` 通过 database 间接）；`scoring`/`filter`/`distribution`/`fetch`/`checker-miaospeed`/`domain` 不依赖它。

### D.3 PQC 全仓排查

```bash
$ rg -ni 'ml-kem|mlkem|kyber|ml-dsa|mldsa|dilithium|sphincs|falcon|ntru|classic-mceliece|pqcrypto|oqs|liboqs|hybrid.*kem|key.?encapsulation' --glob '!target' .
# 源码/依赖清单零命中；仅 docs（本计划与 mihomo 字段说明）命中；Cargo.lock 的 futures-intrusive/untrusted 为子串假阳性

$ rg -ni 'pqcrypto|kyber|dilithium|oqs|sphincs|ntru' --glob 'Cargo.toml' --glob 'Cargo.lock' .
# 仅 futures-intrusive / untrusted 假阳性；无 PQC crate
```

结论：**当前代码无 PQC 实现；无后量子 KEM/签名/密钥协商或相关依赖。** `x25519mlkem768` 只出现在 `docs/rebuild/12-protocol-coverage-audit.md:120`、`13-substore-compare-and-singbox-test.md:78`、`ACTION-LOG.md:963,1003`，是对 mihomo 配置字段覆盖的描述，不是本仓库实现。

### D.4 测试与缺口

`rg -n '#\[test\]|#\[cfg\(test\)\]|unwrap\(\)|expect\(' crates/payload-crypto/src`：6 个单测（`lib.rs:196-270`）：roundtrip、跨节点 AAD、篡改/错密钥、nonce 长度、hex/base64 编码、global key 稳定。测试内 `unwrap/expect` 均为测试辅助，生产路径无。

审计发现（加固项，不阻塞当前功能）：
1. `from_env()` 的 env 解析路径无单测；未覆盖未设置/空串/非 UTF-8/非法内容。
2. 非 UTF-8 env 被 `_ => Ok(None)` 静默当作缺失（`lib.rs:92-97`），可能把损坏配置降级为 ephemeral warn。
3. `init_from_env` 重复设置静默无效（`lib.rs:164,168` 的 `let _ = GLOBAL.set`）。
4. `key_version` 只写不读（`lib.rs:29`；`payload_store.rs:24-35`；`open()` 不接受版本参数）。
5. 无 zeroize。

### D.5 逐问作答

**Q1 当前代码中是否还有其他 PQC 实现？**
没有。Rust 源码对 PQC 关键词零命中；无 PQC crate 依赖。

**Q2 是否存在后量子密钥协商、KEM、签名或相关依赖？**
不存在。`protocol.rs` 的 “signature” 是业务请求签名，不是密码学签名；`x25519mlkem768` 仅文档描述 mihomo 字段。

**Q3 这一能力究竟属于哪一个安全边界？**
仅属于**静态存储加密（encryption at rest）**，且是对称的：`node_payloads` 落库前 seal、读库后 open（`database/src/reconcile.rs:83-89`、`subscription.rs:163-168`、`check_job.rs:408-414`）。密钥是单一预共享 32 字节环境变量；无密钥协商/握手/公钥。出站 TLS 由 `reqwest`+`rustls` 负责，与本 crate 无关；AAD 只防跨节点密文搬移/篡改，不是签名。

**Q4 新产品是否还需要保存节点凭据？**
取决于新产品是否要真实拨测代理节点：若需要，必须保存（否则无法认证连接；`domain/src/node.rs:7-17`、`distribution/src/uri.rs:114-258`、`check_job.rs:408-414`）；若只做订阅 URL 级排序/优选、不拨测节点，则不需要。`migrations/0012` 已清空明文，凭据只存在于 `node_payloads`，不保存意味着放弃现有节点可连接性，只能重新抓取源。

**Q5 若不保存凭据，是否还有保留该模块的意义？**
没有独立意义：它没有通用密钥库/KEM/签名/传输能力，API 绑定节点语义（`aad_for(node_id)`、`node_payloads`）。若凭据不再落库，写入/读取路径都消失；应 **REMOVE/DEFER**，而不是留在优选引擎里。

**Q6 是否应拆成独立的安全存储组件，而非优选引擎的一部分？**
是，且它现在已经是独立 crate，与优选/评分链路无依赖（`cargo tree --workspace -i payload-crypto` 的依赖者只有 curse/database/worker）。正确边界是“持久化层的加密存储能力”；优选引擎只消费已解密数据或句柄，不持有密钥。若保留凭据，建议将 API 泛化为通用 blob 加密（AAD 由调用方提供），但这属于未来改造，不是本阶段新功能。

### D.6 初步分类

| 对象 | 分类 | 说明 |
|---|---|---|
| `crates/payload-crypto` | **KEEP AND DECOUPLE** | 代码小、6 测试、算法正确；保持独立安全存储边界，优选引擎不依赖它 |
| 若新产品不再保存节点凭据 | **REMOVE / DEFER** | 必须先处理旧 `node_payloads` 密文与 `PHLOGO_PAYLOAD_KEY`；密钥丢失即不可恢复 |
| 若保留凭据但通用化 | **EXTRACT** | 将 `aad_for(node_id)` 泛化为通用加密 blob 组件 |
| PQC / ML-KEM / ML-DSA 能力 | **REMOVE（不存在）** | 全仓无实现无依赖；未来若需要应作为新需求引入 |

## 专题 E：PostgreSQL / Apalis / Axum / SQLx

审计对象：全 workspace 的数据库/队列/Web 依赖面。

### E.1 依赖分布（Cargo.toml + cargo metadata）

`cargo metadata --no-deps` 显示直接依赖：

| crate | sqlx | apalis / apalis-sql | axum |
|---|---:|---:|---:|
| `curse` | yes | `apalis-sql` | yes |
| `worker` | yes | `apalis` + `apalis-sql` | dev-only |
| `database` | yes | - | - |
| `registry` | yes | - | - |
| `lifecycle` | yes | - | - |
| `scoring` | yes | - | - |
| `fetch` | - | - | dev-only |
| `checker-miaospeed` | - | - | - |
| `domain` | - | - | - |
| `payload-crypto` | - | - | - |
| `observability` | - | - | - |
| `distribution` | - | - | - |
| `filter` | - | - | - |
| `vproxy-adapter` | - | - | - |
| `api-contract` | - | - | - |
| `app-config` | - | - | - |

数据库访问代码分布（`rg -ln 'sqlx::|PgPool|FromRow|query_as|migrate!' --glob '!target' .`）：`crates/database/src/*`、`crates/registry/src/*`、`crates/lifecycle/src/ops.rs`、`crates/scoring/src/params.rs`/`persist.rs`、`apps/worker/src/*`、`apps/curse/src/*`。

### E.2 Apalis / Axum / 迁移

- Apalis 任务定义：`apps/worker/src/check_job.rs:56` `CheckJob`、`apps/worker/src/fetch_job.rs:29` `FetchJob`；`apps/worker/src/main.rs` `Monitor`/`WorkerBuilder`；队列存储为 `apalis-sql` Postgres（`apps/worker/src/lib.rs:23` 派生 `phlogo_jobs` DSN）。
- Axum 路由：`apps/curse/src/router.rs:40-145`，32 个 `.route(` 调用；公开面包括 `/health`、`/api-docs/openapi.json`、`/metrics`、`/sub/:spec`、`/api/v1/auth/login` 与 `/api/v1/*` 管理面。
- 迁移：`migrations/` 18 组 up/down（0001–0018），由 `crates/database/src/lib.rs:31` 的 `migrate` 执行；关键表见 `CODE-INVENTORY.md`。业务库 `phlogo` 与队列库 `phlogo_jobs` 分离（`deploy/compose.yaml`、`deploy/postgres-init/01-jobs-db.sql`）。
- 本地轻量存储候选：`rg -n 'sqlite|sled|redb|rocksdb|rusqlite' --glob 'Cargo.toml' --glob 'Cargo.lock' .` **无命中**（`Cargo.lock` 仅有 sqlx 元包声明的 `sqlx-sqlite`/`libsqlite3-sys` 条目，`cargo tree -p sqlx` 实际只解析 `sqlx-postgres`；`Cargo.toml` 的 sqlx feature 只启用 `postgres`）。当前没有任何可用的本地存储实现。
- **关键发现（E 专题 Q7）**：`crates/scoring` 在 workspace 中**没有任何调用方**——`rg -n 'scoring::' -g '!crates/scoring/**'` 无命中；`scoring` 只在 `Cargo.toml` members 列表中。即 `compute_score` 算法已写好但尚未接入旧产品。

### E.3 逐问作答

**Q1 通用优选引擎是否需要数据库？**
不需要。测量/评分/选择的核心数据是 CPU 内的测量记录与候选集合；`scoring/src/engine.rs` 已是纯算法，`filter/src/ast.rs`/`parse.rs` 也不依赖数据库。数据库只是旧产品的节点池、来源、订阅档案与历史存储。新引擎核心应为纯 Rust library。

**Q2 测量历史是否需要持久化？**
可以可选持久化，但不是核心必需。当前历史写入 `node_check_results`/`node_scores`（`crates/database/src/check.rs`、`scoring/src/persist.rs`），且评分输入来自数据库查询（`persist.rs:63-88`）。新引擎可先把历史作为内存/调用方输入；若需要持久化，交由调用方或独立轻量存储组件，不进入核心。

**Q3 是否只需要本地轻量存储？**
如果未来需要落盘，本地轻量存储（SQLite/sled/redb 等）足够；当前仓库没有任何本地存储依赖（E.2 的 `rg` 无命中），因此本阶段不选型、不引入。旧 PostgreSQL 不应成为新引擎的默认依赖。

**Q4 是否需要独立的本地 Daemon？**
当前不需要。没有测量引擎/Path Selector 实现，也没有 Daemon 入口；`apps/worker` 是旧产品抓取/测活编排，不是新引擎。新引擎可先作为库被调用，是否做 Daemon 留给下一阶段。

**Q5 是否有必要保留 Apalis？**
没有必要作为核心依赖。Apalis 只用于旧产品的 FetchJob/CheckJob 调度（`apps/worker/src/main.rs`、`check_job.rs`、`fetch_job.rs`），依赖 PostgreSQL 队列库 `phlogo_jobs`。core 是同步/异步纯库，不需要外部队列；若未来需要调度，可在边缘进程单独选型。

**Q6 是否有必要保留原有 API 服务？**
没有必要。`apps/curse` 的 32 条路由全部是旧产品管理/订阅面（`router.rs:40-145`）：sources/nodes/search/subscriptions/sponsors/format-configs、`/sub/:spec`、登录/认证、metrics。新引擎没有这些实体，保留 API 只会拖入 Axum/SQLx/认证/Postgres。旧 API 记录在 archive。

**Q7 是否应把引擎核心变成纯 Rust library？**
是。`scoring/src/engine.rs` 已证明算法可以无数据库（无 `use` 外部 crate）；`checker-miaospeed` 也是 leaf crate；`filter` 纯解析/求值；`fetch` 是独立安全组件。建议新 workspace 保留“库 crates”，不保留 `apps/` 二进制与数据库层。

### E.4 初步分类

| 对象 | 分类 | 证据 |
|---|---|---|
| `apps/curse` | **REMOVE** | 32 条旧管理/订阅路由；依赖 Axum/SQLx/Apalis/JWT |
| `apps/worker` | **REMOVE** | 旧 FetchJob/CheckJob 调度 + Apalis + PostgreSQL |
| `crates/database` | **REMOVE** | 纯 SQLx 仓库/迁移层；无新产品核心用途 |
| `crates/lifecycle` | **REMOVE** | 旧节点/源状态机与清理；依赖 SQLx |
| `crates/scoring` | **KEEP AND DECOUPLE** | 纯 `engine.rs` 保留；`params.rs`/`persist.rs` 的 DB I/O 随 database 删除 |
| `crates/api-contract` | **REMOVE** | 旧 OpenAPI 契约 |
| `crates/app-config` | **REMOVE** | 旧 server/database/auth 配置面；新引擎可自行加载配置 |
| PostgreSQL / Apalis / Axum / SQLx 依赖 | **REMOVE（从核心）** | 旧产品运行面；新核心纯 Rust library |
| 本地轻量存储 | **DEFER** | 当前无需求/无依赖；未来按需选型 |


## 专题 F：Fetch / Subscription / Distribution / Admin UI

审计对象：`crates/fetch`、`crates/distribution`、`crates/filter`、`crates/registry`、`crates/vproxy-adapter`、`apps/curse`、`apps/worker`、`web/`、`migrations/`。

### F.1 旧产品功能定位

| 功能 | 代码证据 |
|---|---|
| 订阅源抓取 | `crates/fetch/src/lib.rs:13-38`（`FetchPolicy`）、`:67-138`（逐跳重定向 + IP 钉扎）、`crates/fetch/src/ssrf.rs:24-137`（SSRF BLOCKED 段/`check_ip`/`resolve_and_guard_with`）；消费方 `apps/worker/src/fetch_loop.rs:75-80` |
| 节点导入/解析 | `crates/vproxy-adapter/src/lib.rs:256-265`（`parse_subscription`）、`:281-325`（URI→Clash→sing-box→base64 探测）、`:101-165`（Clash）、`:167-216`（sing-box）、`:335-341`（`reparse_raw_node`）；`uri.rs:262,546,566`；消费方 `worker/src/fetch_loop.rs:85`、`fingerprint_v2.rs:96` |
| 节点去重/来源关联 | `domain/src/fingerprint.rs:14,54,172,194`；`worker/src/fingerprint_v2.rs:48`；`registry/src/reconcile.rs:33-151`；`database/src/reconcile.rs:58,94,110,119,134,145`；唯一索引 `migrations/0001_init.up.sql`（`nodes.identity_hash`） |
| Sponsor 管理 | `registry/src/sponsor.rs:34-197`；`apps/curse/src/handlers/sponsor_admin.rs:38-157`；路由 `apps/curse/src/router.rs:115-124`；表 `migrations/0011_sponsors.up.sql`；注入 `distribution/src/subscription.rs:137-158` |
| 地区分组/配额 | `distribution/src/lib.rs:161-171`（`compute_quotas`）、`:351-367`（`select_with_preset`）、`:101-148`（`weighted_sample`）、`:225-311`（`collect_common`/`collect_proportional`） |
| 订阅模板 | `distribution/src/subscription.rs:111-131`、`:164-278`；`distribution/src/naming.rs:60-132`；`apps/curse/src/handlers/format_config.rs:95-117,190-236`；表 `migrations/0010_config_wiring.up.sql:19-23` |
| Clash/sing-box/Base64 导出 | `distribution/src/output.rs:20-126`（`mihomo_yaml`/`singbox_json`/`base64_subs`）、`:128-153`（默认模板）、`:224-714`（sing-box outbound 转换）；`distribution/src/uri.rs:100`（`uri_from_clash`）；`apps/curse/src/handlers/subscription.rs:205`（`/sub/:spec`） |
| 用户认证/管理面板 | `apps/curse/src/auth.rs:77-130`（`auth_kind`/`require_api_auth`）、`handlers/auth.rs:28`、`router.rs:58-64`；`web/vben-admin/src/router/routes/modules/phlogo.ts:14-64`（8 路由）、`src/views/phlogo/*.vue`（8 页面）、`src/api/phlogo.ts` |
| 老产品管理接口 | `apps/curse/src/router.rs:40-145`：`/fetch/trigger`、`/check/trigger`、sources/nodes/search/subscriptions/config/sponsors/format-configs 全套；`/sub/:spec`、`/metrics` 等 |

### F.2 可抽取的通用实现

| 组件 | 证据 | 独立性/复用评估 | 测试 |
|---|---|---|---|
| SSRF 防护 | `crates/fetch/src/ssrf.rs:24-44`（BLOCKED 段）、`:63-77`（`check_ip`）、`:93-130`（`resolve_and_guard_with`）；`lib.rs:76-138`（IP 钉扎） | 不依赖旧产品类型；依赖 `ipnetwork`/`reqwest::Url`/`tokio::lookup_host`；防 DNS rebinding 的 IP 钉扎设计通用。消费方仅 `fetch_loop.rs:77` | 单测 5 + 集成 3（`ssrf.rs:139-225`、`lib.rs:198-254`） |
| HTTP 客户端策略 | `crates/fetch/src/lib.rs:13-38`（`FetchPolicy`）、`:85-137`（手动重定向/超时/大小上限/IP 钉扎） | 与 SSRF 同属 `crates/fetch`；可独立复用为受控 HTTP 客户端；`PHLOGO_FETCH_ALLOW_LOOPBACK` 仅测试旁路（`lib.rs:24-30`） | 6 个集成测试（`lib.rs:162-254`） |
| 表达式解析器 | `crates/filter/src/ast.rs:9-50`、`parse.rs:24-90`（字段/运算符白名单/深度限制）、`eval.rs:47`、`sql.rs:228,249` | 无 sqlx/axum/domain 依赖（`Cargo.toml` 只有 serde 系 + uuid）；是替换 expr-lang 的类型化 AST；适合作为通用过滤原语 | `p5_tests.rs` 7 个 |
| 脱敏 | `crates/observability/src/redact.rs:14-34,42-59,127-142`；`lib.rs:16` | 被 curse/worker 共用，不绑定业务 | 8 个单测（`redact.rs:334-421`） |
| 限流 | `apps/curse/src/rate_limit.rs:15-54` | 纯 axum 中间件，无业务耦合；仅登录路由使用（`router.rs:50-63`） | `apps/curse/tests/login_limit.rs` 4 个 |
| PROXY protocol | `apps/curse/src/proxy_protocol.rs:33-290` | 通用 TCP 协议处理；仅 curse 监听使用（`main.rs:33-41`）；部署于 Caddy（`deploy/Caddyfile`） | `apps/curse/tests/proxy_protocol.rs` 5 个 |

### F.3 非代码资产

- `web/vben-admin`：17 个 `src` 文件；`src/views/` 共 9 个 Vue 页面（Login + 8 业务页）；`src` 约 1,370 行；构建产物 `web/vben-admin/dist` 与 `deploy/web-dist` 各约 1.5 MB（双份提交，应清理）。
- `migrations/`：18 个迁移 × up/down = 36 个文件；表清单见 `CODE-INVENTORY.md` §非 Rust 资产与 `DATA-MIGRATION.md`。
- CI：`.github/workflows/ci.yml` 的 `docker` job 构建 `deploy/Dockerfile.curse`/`Dockerfile.worker`（`ci.yml:87-90`）；`subscription-loop` job（`ci.yml:225-380`）依赖 api+worker+postgres+apalis；`backup-restore` job 依赖两数据库；`web-build`（`ci.yml:122-147`）构建管理面板。
- `deploy/`：`compose.yaml` 服务 `postgres/curse/worker/miaospeed/caddy/apalis-board`；`substore-sidecar/` 服务订阅转换（`server.mjs:18` 引用 `distribution::mihomo_yaml`）；`Caddyfile` 四处反代 `curse:8080`。

### F.4 逐问/初步分类

**只服务旧产品功能的代码**：订阅档案/token（`subscriptions_admin.rs:79-275`、`router.rs:98-113`、`migrations/0009`）、Sponsor（`registry/sponsor.rs`、`sponsor_admin.rs`、`migrations/0011`）、格式模板（`format_config.rs`、`migrations/0010`）、Clash/sing-box/Base64 导出（`distribution/output.rs`、`subscription.rs:252-277`、`uri.rs`、`/sub` handler）、订阅抓取调度（`fetch_loop.rs`、`fetch_job.rs`、`fetch_trigger.rs`、`router.rs:67`）、管理面板 `web/`、旧管理 API 与认证（`auth.rs`、`handlers/auth.rs`、`router.rs:66-134`）。

**可抽取的通用实现**：SSRF 防护、HTTP 客户端策略、表达式解析器、脱敏、限流、PROXY protocol（证据见 F.2）。其中 SSRF/HTTP 策略已有独立测试，最适合先抽出；`filter` 已基本无业务依赖；限流/PROXY protocol 在删除 curse 前可先抽为独立模块或记录为参考实现。

**初步分类建议**：
| 对象 | 分类 |
|---|---|
| `crates/fetch`（SSRF + HTTP policy） | **KEEP AND DECOUPLE**（先保证独立于旧抓取消费方） |
| `crates/filter` | **KEEP AND DECOUPLE**（通用过滤原语） |
| `crates/vproxy-adapter` | **OPTIONAL ADAPTER（保守保留；F 审计认为仅旧抓取链路使用，存在与专题 C 的冲突，见 TRIM-DECISIONS「冲突待决」）** |
| `crates/distribution` | **REMOVE** |
| `crates/registry` | **REMOVE** |
| `apps/curse` | **REMOVE** |
| `apps/worker` | **REMOVE** |
| `web/` | **REMOVE** |
| `migrations/` | **REMOVE（新 main；archive 保留）** |
| `deploy/`、`scripts/backup*`/`restore*`、`api/openapi` | **REMOVE（旧部署面；archive 保留）** |
| `crates/observability` | **KEEP** |
| 限流 / PROXY protocol | **DEFER / 参考实现**（当前位于 apps/curse；若删除 app 则不在新 workspace 保留实现，仅在 archive 可查） |

