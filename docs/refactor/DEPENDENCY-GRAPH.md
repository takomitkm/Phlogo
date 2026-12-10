# DEPENDENCY-GRAPH — PhlogoGnosis 依赖图

> 生成阶段：Phase 1（只读）。依赖事实来自 `cargo metadata --no-deps`（含 `kind`）与 `cargo tree`。
> 计划中的 `crates/config` 实际 package 为 `app-config`，下文按实测名书写。

## 生成方式

```bash
cargo metadata --no-deps --format-version 1 > docs/refactor/_evidence/phase1-metadata.json
cargo metadata --no-deps --format-version 1 | jq -r '.packages[] | "\(.name)\t\(.manifest_path)"'
cargo tree --workspace --edges normal,build,dev --depth 3
```

说明：`cargo tree` 首次运行更新了 crates.io 索引并下载少量元数据；未修改 `Cargo.toml` / `Cargo.lock`。

## 内部依赖图（仅 normal 依赖）

方向：`依赖者 → 被依赖者`。`dev` 依赖单独列在 §4，不参与运行时依赖图。

```text
curse
 ├── api-contract
 ├── app-config
 ├── database
 │    ├── domain
 │    └── payload-crypto
 ├── distribution
 │    └── filter
 ├── domain
 ├── filter
 ├── observability
 ├── payload-crypto
 ├── registry
 │    ├── database
 │    ├── domain
 │    └── filter
 └── worker
      ├── app-config
      ├── checker-miaospeed
      ├── database
      ├── domain
      ├── fetch
      ├── lifecycle
      ├── observability
      ├── payload-crypto
      ├── registry
      └── vproxy-adapter
           └── domain
```

> `distribution` 的 normal 依赖只有 `filter`；`domain` 与 `vproxy-adapter` 是 dev-dependencies（见 §4）。
> `lifecycle` / `scoring` 没有 normal 内部依赖（`lifecycle` 直接用 sqlx，`scoring` 只用 sqlx/uuid/serde_json）。

## 外部依赖分组

按用途分组（每行是 package 的 direct dependency；版本以 `Cargo.lock` 为准）：

| 分组 | 依赖 |
|---|---|
| 数据库 / 队列 | `sqlx`、`apalis`、`apalis-sql` |
| Web / API | `axum`、`tower`、`hyper`、`hyper-util`、`utoipa`、`utoipa-swagger-ui` |
| 序列化 | `serde`、`serde_json`、`serde_yaml`、`bytes` |
| 加密 / 哈希 / 编码 | `chacha20poly1305`、`jsonwebtoken`、`sha2`、`rand`、`rand_chacha`、`base64`、`hex`、`uuid` |
| 网络 / 协议 | `reqwest`、`tokio-tungstenite`、`futures-util`、`ipnetwork`、`percent-encoding`、`url` |
| 可观测性 / 配置 | `tracing`、`tracing-subscriber`、`figment` |
| 错误处理 | `thiserror`、`anyhow` |
| 运行时 | `tokio`（workspace 统一 `features=["full"]`） |

分 crate 的直接外部依赖（`cargo metadata` 实测，仅列包名）：

```text
api-contract: serde, utoipa, uuid
app-config: figment, serde
checker-miaospeed: anyhow, base64, chrono, futures-util, serde, serde_json, sha2, thiserror, tokio, tokio-tungstenite, uuid
curse: anyhow, apalis-sql, axum, base64, chrono, hyper, hyper-util, jsonwebtoken, rand, serde, serde_json, serde_yaml, sqlx, tokio, tower, tracing, tracing-subscriber, utoipa, uuid
database: anyhow, chrono, serde_json, sqlx, thiserror, tokio, uuid
distribution: anyhow, base64, hex, rand, rand_chacha, serde, serde_json, serde_yaml, sha2, uuid
domain: hex, percent-encoding, serde, serde_json, sha2, thiserror, uuid
fetch: axum, bytes, ipnetwork, reqwest, serde, thiserror, tokio, tracing
filter: serde, serde_json, thiserror, uuid
lifecycle: anyhow, chrono, serde, sqlx, thiserror, tokio, uuid
observability: tracing, tracing-subscriber, url
payload-crypto: base64, chacha20poly1305, rand, thiserror
registry: anyhow, chrono, serde, serde_json, sqlx, thiserror, tokio, uuid
scoring: anyhow, serde_json, sqlx, tokio, uuid
vproxy-adapter: base64, serde, serde_json, serde_yaml, thiserror, uuid
worker: anyhow, apalis, apalis-sql, axum, chrono, futures-util, serde, serde_json, sha2, sqlx, tokio, tokio-tungstenite, tracing, tracing-subscriber, uuid
```

## 叶子与根

### 无 normal 内部依赖的 crate（叶子）

- `api-contract`
- `app-config`
- `checker-miaospeed`
- `domain`
- `fetch`
- `filter`
- `lifecycle`
- `observability`
- `payload-crypto`
- `scoring`

### 被依赖最多的 crate（normal 入边）

| crate | 被哪些 crate 依赖（normal） | 入度 |
|---|---|---:|
| `domain` | curse, database, registry, vproxy-adapter, worker | 5 |
| `database` | curse, registry, worker | 3 |
| `filter` | curse, distribution, registry | 3 |
| `payload-crypto` | database, worker | 2 |
| `app-config` | curse, worker | 2 |
| `registry` | curse, worker | 2 |
| `observability` | curse, worker | 2 |
| `api-contract` | curse | 1 |
| `checker-miaospeed` | worker | 1 |
| `distribution` | curse | 1 |
| `vproxy-adapter` | worker | 1 |
| `worker` | curse | 1 |

### 顶层（不被任何 workspace crate 依赖）

- `curse`
- `worker`

## 裁剪顺序建议（供 Phase 4 使用，最终以 TRIM-DECISIONS 为准）

按「先删不被依赖的叶子 / 旧产品链路，再删被依赖者」：

1. **旧产品分发/筛选链路（叶子或近叶子）**：`distribution`（normal 仅依赖 `filter`）、`filter`；`vproxy-adapter`（normal 仅依赖 `domain`）。
2. **抓取链路**：`fetch`（叶子；若 SSRF 判定 EXTRACT，先抽出 `crates/fetch/src/ssrf.rs` 的通用能力再删原 crate）。
3. **注册/来源管理**：`registry`（依赖 database/domain/filter）。
4. **旧管理 API 与认证**：`apps/curse` 的旧路由/处理器/`api-contract` 旧契约（`apps/curse` 是顶层，删前先处理对 `worker` 的依赖）。
5. **worker 与任务队列**：`apps/worker`（顶层；依赖 checker-miaospeed/fetch/lifecycle/registry/vproxy-adapter）。
6. **数据库与迁移**：`database`（依赖 domain/payload-crypto；删除前先确认 `payload-crypto` 去留）。
7. **核心解耦**：`domain`、`scoring`、`checker-miaospeed`。
8. **前端与部署**：`web/`、`deploy/`、CI。

> 注意：上表是**建议顺序**，不是最终裁决。若某 crate 在 Phase 3 被判 KEEP，则跳过对应批次并在 `TRIM-DECISIONS.md` 标注「未执行，原因：KEEP」。

## 关键耦合点（需要解耦的具体边）

1. **`curse → worker`（normal）**：API 进程直接依赖 worker 库（`apps/curse/Cargo.toml` 的 `worker = { path = "../worker" }`）。这意味着删除 `apps/worker` 前必须先把 `curse` 对 worker 类型/函数的引用剥离或改为独立契约。
2. **`database → payload-crypto`（normal）**：存储层直接绑定 XChaCha20-Poly1305 与 `node_payloads` 语义（`crates/database/src/reconcile.rs:83-89`、`payload_store.rs`）。若未来不保存节点凭据，这条边是拆除重点。
3. **`registry → database` + `registry → filter`（normal）**：注册/来源服务直接持有 SQLx 仓库和筛选 AST；不是纯领域服务。
4. **`distribution → filter`（normal）**：分发选点直接依赖 Filter-AST 求值；若保留通用过滤原语，应抽成独立 crate 后再让分发依赖它。
5. **`worker → checker-miaospeed` / `worker → vproxy-adapter` / `worker → fetch`（normal）**：worker 是旧产品编排层；检查、解析、抓取三者本身是叶子/近叶子，适合作为「可选 Adapter」或独立组件保留。
6. **`scoring → sqlx`（direct external）但没有 `scoring → database`（normal）**：算法核心已经通过 `persist.rs` 与纯 `engine.rs` 分开；`engine.rs` 只依赖标准库数学与 serde，适合 EXTRACT 为无数据库核心。
7. **dev-only `distribution ↔ vproxy-adapter` 循环**：`distribution` 的 `vproxy-adapter` 是 dev-dependency（example `uri_export`），`vproxy-adapter` 的 `distribution` 也是 dev-dependency（测试）。删除任一 crate 时需同步清理对方的 dev-dependency，否则 `cargo metadata` 会报缺包。

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前 Go 依赖图；本节以上的内容是历史记录（Rust 阶段依赖图），不代表当前实现。依赖事实来自 `go list` 与源码 import 扫描。

### 新增内部边

方向为「依赖者 → 被依赖者」，只列非测试 import：

| 依赖者 | 被依赖者 | 证据 |
|---|---|---|
| `adapters/generic` | `domain`, `engine`, `measurement`, `security`, `selection`, `storage` | `adapters/generic/generic.go`、`session.go` |
| `adapters/standalone` | `domain`, `engine` | `adapters/standalone/host.go` |
| `cmd/phlogo-demo` | `adapters/generic`, `adapters/standalone`, `config`, `domain`, `measurement`, `measurement/defaults`, `security`, `selection`, `storage` | `cmd/phlogo-demo/main.go` |
| `scheduler` | `domain`, `engine`, `measurement`, `security`, `storage` | `scheduler/scheduler.go`、`periodic.go` |
| `selection` | `domain`, `engine`, `scoring` | `selection/decision.go`、`policy.go`、`selection.go` |
| `storage` | `domain` | `storage/store.go`、`records.go` |
| `config` | `security` | `config/config.go` |
| `measurement` | `domain`, `security`, `measurement/netmacro`, `measurement/scriptmacro` | `measurement/executor.go`、`registry.go` |

补充事实：

- 组合方向：`cmd/phlogo-demo → adapters/standalone` 与 `cmd/phlogo-demo →
  adapters/generic`；两个 adapter 都依赖 `engine`/`domain`（`adapters/generic`
  还依赖 `measurement`/`security`/`selection`/`storage`）。Core 位于链条下方，
  不反向 import 任何 adapter。
- `domain`、`scoring`、`security` 不 import 任何 Phlogo 内部包。
- `engine` 只 import `domain`。
- `observability` import `domain` 与 `observability/redact`。
- 测试文件额外 import 不构成运行时边：`adapters/generic` 测试还 import
  `measurement/defaults`；`adapters/standalone` 测试还 import
  `adapters/generic`、`measurement`、`measurement/defaults`、`selection`。

### Core 仍不 import adapters

Core 包（`domain`、`engine`、`measurement/...`、`scheduler`、`storage`、
`scoring`、`selection`、`security`、`config`、`observability/...`）不依赖
`adapters/generic` 或 `adapters/standalone`；适配器单向依赖 Core，`cmd/` 负责组合。

`CORE_CLEAN` 检查命令与实测输出：

```bash
go list -deps ./domain ./engine ./measurement/... ./scheduler ./storage ./scoring ./selection ./security ./config ./observability/... \
  | grep "Phlogo/adapters" && echo VIOLATION || echo CORE_CLEAN
```

```text
CORE_CLEAN
```

（2026-12-11 在 WSL2、go1.26.8 linux/amd64 实测；无 adapters 依赖命中。）

### 模块与外部依赖

- 模块路径：`github.com/takomitkm/Phlogo`（`go.mod`）。
- Go 版本声明：`go 1.26.0`。
- 直接外部依赖：仅 `github.com/google/uuid v1.6.0`。
- 未引入代理引擎、数据库驱动、消息队列或加密传输库。
