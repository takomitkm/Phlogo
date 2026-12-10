# PRESERVED-COMPONENTS — PhlogoGnosis 保留组件

> 本文件记录裁剪后仍保留的代码与理由。所有路径均可在当前 `main` 找到。
> 保留原则：纯 Rust library、无旧产品数据库/队列/管理面耦合；协议/安全/算法能力优先。

## 保留总览

| 分类 | 组件 |
|---|---|
| **KEEP** | `crates/fetch`（SSRF + HTTP 策略）、`crates/filter`（Filter-AST）、`crates/observability`（日志/脱敏）、`crates/payload-crypto`（静态存储加密）、`crates/scoring`（纯 `ewma-v1`） |
| **KEEP AND DECOUPLE** | `crates/scoring`（已剥离 `params.rs`/`persist.rs` 的 SQLx I/O，只留纯算法） |
| **OPTIONAL ADAPTER** | `crates/checker-miaospeed`（MiaoSpeed WS 适配）、`crates/vproxy-adapter`（Clash/sing-box/Base64/URI 解析）、`crates/domain`（代理节点模型，作为适配器数据模型） |
| **REMOVED（不再保留）** | `apps/curse`、`apps/worker`、`crates/api-contract`、`crates/app-config`、`crates/database`、`crates/distribution`、`crates/lifecycle`、`crates/registry`、`web/`、`migrations/`、`deploy/`、`scripts/` |

## 逐项保留记录

| 组件 | 分类 | 路径 | 具体用途 | 现有测试 | 未来需要的适配 | 风险 |
|---|---|---|---|---|---|---|
| `fetch` | KEEP | `crates/fetch/src/lib.rs`、`src/ssrf.rs` | 受控 HTTP 抓取：手动重定向逐跳检查、超时/大小上限、SSRF BLOCKED 段（loopback/private/link-local/metadata/CGNAT/ULA）、DNS 解析一次 + IP 钉扎防 rebinding | 11 个（lib 6 + ssrf 5） | 若新引擎需要抓取测量目标/配置，可直接复用；`PHLOGO_FETCH_ALLOW_LOOPBACK` 旧前缀可改为 feature/参数 | 低；出站网络需调用方提供策略 |
| `filter` | KEEP AND DECOUPLE | `crates/filter/src/ast.rs`、`parse.rs`、`eval.rs`、`sql.rs` | 类型化 Filter-AST：字段/运算符白名单、深度/条件数限制、参数化 SQL、内存求值 | 7 个（`p5_tests.rs`） | `sql.rs` 的表列名（`s.health`/`n.region`/`sc.score`）是旧 schema；新引擎按新字段重写或仅用 AST/eval | 低；旧 SQL 片段不应直接用于新库 |
| `observability` | KEEP | `crates/observability/src/lib.rs`、`redact.rs` | tracing 初始化、secret/DSN/订阅 URL 脱敏 | 10 个（redact） | 直接复用；如需新日志格式再扩展 | 极低 |
| `payload-crypto` | KEEP | `crates/payload-crypto/src/lib.rs` | XChaCha20-Poly1305 **对称 AEAD**，32B key、24B random nonce、AAD=节点 id；节点凭据静态存储加密 | 6 个单测 + registry/worker 集成（旧集成测试已随 crate 删除；算法回归仍在 6 个单测） | 若新引擎保存凭据，可直接复用；建议把 `aad_for(node_id)` 泛化为通用 blob id（未来） | 低；密钥丢失不可恢复；**不是 PQC** |
| `scoring` | KEEP AND DECOUPLE | `crates/scoring/src/engine.rs`、`p4_tests.rs` | 纯 `ewma-v1` 评分：EWMA 延迟/抖动/质量/速度；黄金夹具 `score=0.967722` | 4 个（A/B/C/E；DB 测试 D 已随 database 移除） | 需把 `min_samples` 作为显式输入（当前仅空数组判断）；NaN 参数需 `is_finite` 守卫（见技术债） | 中低；全仓无调用方，未来需接线 |
| `checker-miaospeed` | OPTIONAL ADAPTER | `crates/checker-miaospeed/src/{adapter,protocol,types,result,health,mock,p3_tests,ws_tests}.rs` | MiaoSpeed WebSocket 协议签名/请求体、结果映射、健康快照；协议 golden 签名 | 11 个（protocol 3 + ws 4 + p3 4） | 未来若要通用 Measurement Backend，把 vendor/presets/payload 下沉到 adapter 内部；`wss://` 需补 TLS feature；`debug_frame` 需门控 | 中；只支持 `ws://`；`debug_frame` 每帧 eprintln |
| `vproxy-adapter` | OPTIONAL ADAPTER | `crates/vproxy-adapter/src/{lib,uri,connection}.rs` | Clash YAML / sing-box JSON / Base64 / URI 解析为 `NormalizedNode`；25→23 个测试（删除 2 条 builder-roundtrip） | 23 个（lib 9 + uri 10 + connection 4） | 作为兼容导入工具；若不需要可 future DEFER；`sing-box tls.reality` 恒 None（`lib.rs:194`） | 中；协议覆盖面大但测试为内联样例 |
| `domain` | OPTIONAL ADAPTER | `crates/domain/src/node.rs`、`fingerprint.rs` | `NormalizedNode`/`Credential`/`Transport`/`TlsSettings`/`SourceContext` + 身份指纹 v1/v2 | 14 个（node 1 + fingerprint 13） | 作为 Host Adapter 数据模型；`source_context` write-only、`identity_material()` 双实现待未来统一；**不改名 Path** | 中；模型只适用于代理节点 |

## 可选适配器清单

| 名称 | 如何启用 | 默认是否启用 |
|---|---|---|
| `checker-miaospeed` | 作为 workspace library 直接依赖；需要 MiaoSpeed 服务端点（`ws://`）与协议 secret | 否（无默认 app，无默认网络调用） |
| `vproxy-adapter` + `domain` | 作为 workspace library 直接依赖，用于解析 Clash/sing-box/Base64/URI 配置 | 否（仅兼容工具） |
| `payload-crypto` | 作为 workspace library 直接依赖；通过 `PHLOGO_PAYLOAD_KEY` 或调用方注入 32B key | 否（无默认密钥/无默认持久化） |

## 测试与基准基础设施

- 当前 workspace（8 crates）测试属性总数 **86**：`rg -o '#\[(tokio::)?test\]' crates --glob '*.rs' | wc -l`。
- 分布：checker-miaospeed 11、domain 14、fetch 11、filter 7、observability 10、payload-crypto 6、scoring 4、vproxy-adapter 23。
- 无 `benches/`；性能相关测试已随 `apps/curse` 删除（旧订阅热路径测试）。
- 测试运行口径：GitHub Actions `trim-verify` 的 `cargo test --workspace`；本机只做 `cargo metadata`/`cargo fmt`。

## 安全相关保留项

- `payload-crypto` 是 **XChaCha20-Poly1305 对称 AEAD**（256-bit key、24-byte random nonce、AAD=node id），用于节点载荷的**静态存储加密**。
- 它**不是** ML-KEM、ML-DSA、Kyber、Dilithium、SPHINCS+、Falcon 或任何后量子公钥算法；本仓库**不存在**后量子 KEM/签名实现或依赖（全仓 PQC 关键词扫描零命中）。
- `fetch` 的 SSRF 防护是网络侧安全原语：私网/loopback/link-local/metadata/CGNAT/ULA 拒绝 + DNS 解析后 IP 钉扎；保留它避免未来出站请求重蹈旧产品缺失 SSRF 的覆辙。

## 下一阶段候选

1. **`checker-miaospeed` 的协议/归一化层**：唯一与上游 MiaoSpeed 逐字节对齐的 golden 实现；未来 Measurement Backend 可复用它做第一类 Measurement Adapter，但需要把 vendor/presets/payload 从通用接口下沉。
2. **`scoring` 的 `engine.rs`**：纯算法、黄金夹具；可作为新评分/路径质量基线的对照实现。
3. **`fetch` 的 SSRF + HTTP 策略**：任何“从 URL 拉取配置/测量目标”的能力都需要它，属于安全底座。
4. **`payload-crypto`**：若新产品保存节点/路径凭据，直接复用；否则未来可 DEFER/REMOVE。
5. **`vproxy-adapter` + `domain`**：代理配置兼容导入工具，适合放在 Host Adapter/兼容层，不进入核心。
6. **`filter`**：通用过滤原语；新引擎可按新字段重建白名单，避免直接复用旧 SQL 映射。

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前状态；本节以上的内容是历史记录（Rust 裁剪阶段的保留清单），不代表当前实现。以下保留项均在当前 Go 工作树中可核对。

| 保留项 | 证据 | 状态 |
|---|---|---|
| **`ewma-v1` 冻结** | `scoring/engine.go` 的 `ScoreVersion = "ewma-v1"` 与 `ComputeScore` 未改；`scoring/engine_test.go` `TestEWMABaselineFixture` 仍断言 `0.967722`（容差 `1e-6`） | 未改变；实时路径排序不使用 EWMA |
| **Matrix/Macro 共享执行** | `measurement/executor.go` 仍按 `(macro, node/path, generation, params)` 共享一次宏执行；`measurement/measurement_test.go` `TestExecutorSharesMacroExecution` | 保留；路径请求复用同一执行器 |
| **legacy Selector** | `selection/selection.go` 与 `selection/selection_test.go` 未改；`selection/selection_test.go` 继续验证初始选择/迟滞/failover | 保留，供节点时代调用方使用 |
| **`domain.Node` 与节点身份** | `domain/node.go`、`domain/catalog.go`、`domain/state.go`；`domain/domain_test.go` | 未改；路径 API 是追加层 |
| **存储 `runs` 兼容** | `storage/store.go` 保留 `RunRecord` 旧字段名与 `runs` 键；`storage/store_test.go` `TestStoreLoadsLegacyRunsOnlyFile` | 保留；新集合为可选键 |
| **节点时代 engine 接口** | `engine/contract.go` 保留 `StreamDialer`/`PacketDialer`/`NetworkStreamDialer`/`CatalogSource`/`OptimizationSink` | 保留；路径接口并列新增 |
| **观测脱敏** | `observability/redact/redact.go` 与 `redact_test.go`；新增 `target.go` 为追加 | 保留并扩展 |
| **配置旧字段** | `config/config.go` 保留 `selection.min_score`/`keep_current_if_healthy` 等旧字段；新字段追加 | 保留；缺失新字段时使用默认值 |

说明：上述保留不等于“所有未来能力已实现”。daemon、代理引擎适配器、netem 自动场景等仍为 DEFER，见 `docs/implementation/ROADMAP.md`。
