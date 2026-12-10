# POST-TRIM-ARCHITECTURE — 裁剪后真实结构

> 只描述裁剪后**真实存在**的结构；不描述尚未实现的 Path Selector / Measurement Engine / Host Adapter。
> 基线：`main`（从 `archive` 的 `24dcf50` 分出）；裁剪完成时 HEAD 见文末「基线」小节（文档提交后更新）。

## workspace 结构

当前 `cargo metadata --no-deps` 报告 **8 个 package**：

```text
crates/
├── checker-miaospeed/   # 可选 MiaoSpeed WS 适配器
├── domain/              # 代理节点模型 + 身份指纹（可选适配器模型）
├── fetch/               # 受控 HTTP + SSRF
├── filter/              # 类型化 Filter-AST
├── observability/       # tracing + 脱敏
├── payload-crypto/      # XChaCha20-Poly1305 对称 AEAD（静态存储）
├── scoring/             # 纯 ewma-v1 评分核心
└── vproxy-adapter/      # Clash / sing-box / Base64 / URI 解析（可选兼容工具）
```

无 `apps/`、`web/`、`migrations/`、`deploy/`、`scripts/`、`api/`（全部在 archive 保留）。

## crate 职责表（裁剪后）

| crate | 路径 | 职责 | 主要文件/类型 |
|---|---|---|---|
| `checker-miaospeed` | `crates/checker-miaospeed` | MiaoSpeed WebSocket 协议签名/提交/结果归一化；可选 adapter | `src/adapter.rs`（`MiaoSpeedAdapter`）、`protocol.rs`、`types.rs`、`result.rs`、`health.rs` |
| `domain` | `crates/domain` | 代理节点归一化模型、身份指纹 | `src/node.rs`（`NormalizedNode`）、`fingerprint.rs` |
| `fetch` | `crates/fetch` | 受控 HTTP 抓取、SSRF 防护、DNS IP 钉扎 | `src/lib.rs`（`FetchPolicy`）、`src/ssrf.rs` |
| `filter` | `crates/filter` | Filter-AST 解析/求值/SQL 生成 | `src/ast.rs`、`parse.rs`、`eval.rs`、`sql.rs` |
| `observability` | `crates/observability` | tracing 初始化、secret/DSN/URL 脱敏 | `src/lib.rs`、`redact.rs` |
| `payload-crypto` | `crates/payload-crypto` | XChaCha20-Poly1305 对称 AEAD 静态存储加密 | `src/lib.rs`（`PayloadKey`、`Sealed`、`aad_for`） |
| `scoring` | `crates/scoring` | 纯 `ewma-v1` 评分（无 DB） | `src/engine.rs`、`p4_tests.rs` |
| `vproxy-adapter` | `crates/vproxy-adapter` | Clash/sing-box/Base64/URI → `NormalizedNode` | `src/lib.rs`、`uri.rs`、`connection.rs` |

## 依赖图（裁剪后）

`cargo metadata --no-deps` 实测正常内部依赖（normal）：

```text
vproxy-adapter
└── domain

checker-miaospeed   （无内部依赖）
fetch               （无内部依赖）
filter              （无内部依赖）
observability       （无内部依赖）
payload-crypto      （无内部依赖）
scoring             （无内部依赖）
```

共 **1 条内部依赖边**：`vproxy-adapter -> domain`。所有其他 crate 均为叶子。

外部依赖（direct，摘要）：

- `checker-miaospeed`: tokio, tokio-tungstenite, futures-util, serde, serde_json, sha2, base64, uuid, thiserror, chrono（+ dev anyhow）
- `domain`: serde, serde_json, uuid, thiserror, hex, percent-encoding, sha2
- `fetch`: reqwest, tokio, ipnetwork, thiserror, tracing, bytes, serde（+ dev axum）
- `filter`: serde, serde_json, thiserror, uuid
- `observability`: tracing, tracing-subscriber, url
- `payload-crypto`: chacha20poly1305, rand, base64, thiserror
- `scoring`: 无外部依赖（纯标准库）
- `vproxy-adapter`: domain, serde, serde_json, serde_yaml, base64, uuid, thiserror

## 剩余外部服务依赖

**无默认外部服务依赖**（无 app/worker/数据库/队列/反向代理）。`checker-miaospeed` 是可选库：只有调用方主动使用并配置 `ws://` MiaoSpeed 端点时才会建立对外 WebSocket 连接；workspace 本身不启动任何网络服务。`payload-crypto` 不访问网络/数据库。

证据：当前 `cargo metadata --no-deps` 的 8 个 package 中无 `sqlx`/`apalis`/`axum`（normal）依赖；`rg -n 'sqlx|apalis' Cargo.toml crates/*/Cargo.toml` 无命中。

## 编译与测试状态

- 本地（用户要求只做语言检查）：`cargo metadata --no-deps` 成功（8 packages）；`cargo fmt --all -- --check` 通过（0 diffs）。
- GitHub Actions：`trim-verify.yml` 运行 `cargo metadata`、`cargo fmt --check`、`cargo check --workspace`、`cargo clippy --workspace --all-targets -- -D warnings`、`cargo test --workspace`；最终运行结果见最终报告「验收结果」。
- 当前 workspace 测试属性：86 个（`rg -o '#\[(tokio::)?test\]' crates --glob '*.rs' | wc -l`）。

## 已知缺口

以下能力**本阶段刻意不做**（范围外，不是 TODO 实现）：

- Path Selector（路径选择）
- 新的 Measurement Engine（测量引擎）
- Host Adapter 体系
- 新的 Path/Candidate/Hop 领域模型（`Node` 未改名）
- 本地 Daemon / HTTP API / 数据库持久化
- 任何 PQC/KEM/签名能力（当前不存在）
- 真实用户端测活执行

## 遗留技术债

| 项 | 影响 | 建议处理时机 |
|---|---|---|
| `checker-miaospeed::debug_frame` 注释称 `PHLOGO_DEBUG_FRAMES` 门控，实际每帧无条件 `eprintln!`（`adapter.rs:64,221,274`） | 使用该 adapter 时 stderr 噪声/日志量 | 接入前修：加 env/feature 门控并补测试 |
| `wss://` 未启用（tungstenite 无 TLS feature；源码无 `wss://`） | 不能连接 TLS MiaoSpeed 端点 | 需要 TLS 时加 feature + 测试 |
| `scoring::compute_score` 的 `min_samples` 未执行（`engine.rs:44,73`） | 少于阈值的记录仍会得分 | 新引擎接线时把 `min_samples` 作为显式参数 |
| `scoring::clamp01` 对 NaN 返回 NaN（`engine.rs:67-69`） | 直接构造 NaN 参数时 score 变 NaN | 新引擎入口加 `is_finite` 守卫 + 回归测试 |
| `vproxy-adapter` sing-box `tls.reality` 恒 None（`lib.rs:194`） | sing-box reality 节点身份字段可能缺失 | 若保留解析器使用则修 + 测试 |
| `domain::source_context` write-only（`rg '\.source_context'` 无读取） | 冗余字段/未来误导 | 抽 Host Adapter 模型时删除 |
| `domain::identity_material()` 与 `fingerprint::compute_identity()` 双实现 | 修改一侧可能漂移 | 抽适配器时统一 canonical 序列化 |
| `filter::sql.rs` 使用旧表列名（`s.health`/`n.region`/`sc.score`） | 不能直接用于新 schema | 新引擎按新字段重写 |
| `payload-crypto` `key_version` 只写不读、无 zeroize、env 非 UTF-8 当缺失 | 未来密钥轮换/硬化需补 | 保留凭据功能启用前评估 |
| `scoring` 全仓无调用方 | 算法未接线 | 下一阶段设计 Measurement Engine 时接入 |

## 基线

- 裁剪完成时 branch：`main`
- 裁剪起点：`24dcf50`（archive 基线）
- 裁剪完成（代码）HEAD：`c11f174`；Phase 5 文档提交后 HEAD：`0909a5c`；最终代码 + Cargo.lock 验证提交：`3368c0a`；最终 HEAD 见最终报告。
- `archive`：`24dcf50`（只读，未改动）

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前真实结构；本节以上的内容是历史记录（Rust 裁剪完成时的结构），不代表当前实现。当前结构以 `go list ./...` 为准，并详见 `docs/refactor/CURRENT-ARCHITECTURE.md` 与 `docs/architecture/README.md`。

- 模块：`github.com/takomitkm/Phlogo`（`go.mod`，`go 1.26.0`）。
- 包数量：18（`go list ./... | wc -l` 实测）。
- 直接外部依赖：仅 `github.com/google/uuid v1.6.0`。
- 不再存在 Rust workspace/crate；Rust 代码与历史记录在 `archive` 分支和 `docs/archive` 中，只读保留。

### 当前包结构（真实存在）

```text
adapters/generic/          宿主中立适配器 + Session
adapters/standalone/       参考直连宿主（绑定本地 IP/地址族，拨号审计）
cmd/phlogo-demo/           可运行 demo（-local / -config）
config/                    JSON 配置、默认值、校验、security 策略转换
domain/                    Node + Path + Observation + Catalog + 身份/快照
engine/                    宿主契约（节点时代 + 路径时代接口）
examples/                  config/*.json 与 integrations/generic_host.go
measurement/               Matrix/Macro 注册表、执行器、四态、预算
measurement/defaults/      默认矩阵目录
measurement/netmacro/      HTTP/speed/UDP/STUN/GeoIP/IP-stack 宏
measurement/scriptmacro/   受限算术 DSL
observability/             JSON 日志 + 脱敏
observability/redact/      脱敏规则与目标地址辅助
scheduler/                 作业预算、路径作业、周期/懒探测/空闲暂停
scoring/                   ewma-v1 + 汇总 + 多指标评分
security/                  目标校验 / SSRF guard
selection/                 legacy Selector + 工作负载策略 + DecisionEngine
storage/                   本地 JSON runs/paths/recommendations/feedback
```

### 依赖方向

Core 包不 import `adapters/`；适配器单向依赖 Core；`cmd/phlogo-demo` 负责组合。`CORE_CLEAN` 命令与实测输出见 `docs/refactor/DEPENDENCY-GRAPH.md` 的 2026-12-11 节。

### 与历史结构的关系

历史章节中的 8 个 Rust package、`crates/*`、`apps/*`、`migrations/`、`deploy/`、`web/` 均不在当前工作树。不要用历史 package 数量或 crate 依赖图描述当前结构；需要当前事实时以本节的 `go list` 结果为准。
