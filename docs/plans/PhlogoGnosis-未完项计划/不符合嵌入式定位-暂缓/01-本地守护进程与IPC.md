> **已移入原因（2026-12-11 用户裁决：产品定位变更为「作为 Go 代码直接嵌入 mihomo / sing-box 等宿主使用」）**
>
> 嵌入式定位下，宿主在自身进程内 import 调用即可；独立常驻守护进程 + UDS / Named Pipe IPC 与定位直接冲突（不得要求独立常驻进程、对外 API 必须是 Go 包接口）。ROADMAP §3 的 daemon API 面在嵌入式定位下**不适用**。
> **是否仍可保留为仓库内部工具**：可以，仅作为仓库内部调试 / 演示工具（不进产品路径、不进宿主依赖），不得写入 README 的产品能力。
> **未来恢复条件**：若定位变回独立服务 / 守护进程形态，本文件整体移回主文件夹即可。
> 以下原计划内容完整保留，仅作参考；其中「唯一 owner / 单写者」类表述已被 00 总则的冲突裁决规则取代。

# 01 本地守护进程与 IPC（Local daemon + IPC）

> 本文件是**执行计划**，不是实现报告。除明确标注「ROADMAP 原文」的引用外，不含任何“已实现/已执行”的结论。以执行中的可复核证据为准；不符时按第 7 节记录，不得隐藏差异。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 01 |
| 标题 | 本地守护进程与 IPC |
| 来源 | ROADMAP.md §2 DEFER 表第 1 行 + §3「Agent local API and deferred daemon surface」 |
| ROADMAP 记载状态 | 原文：Core 是嵌入式库，没有共享多消费者 daemon、UDS 或 Named Pipe；触发条件：多个本地消费者需要共享选择，或 host 需要进程隔离 |
| 优先级建议 | 高（已有 mihomo/sing-box/Xray 三个 agent 消费者形态，触发条件最接近） |
| 依赖 | 无硬依赖；与 07/09 共享 `engine/contract.go`（同一 owner） |

## 1. 所需设备与环境

本项是**纯软件**工作，不需要真实硬件、板卡或外设；难点是跨平台 IPC 与 fail-open 语义。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 一台开发机（Windows 11 或 Linux）；无需服务器、无需多网卡 | 必需 |
| 操作系统 | Linux（推荐，UDS 原生）或 Windows 11（Named Pipe 原生）；WSL2 可覆盖 UDS，Windows 原生覆盖 Named Pipe | 必需（至少覆盖一个） |
| Go 工具链 | go1.26.x（`go.mod` 声明 `go 1.26.0`）；`go test -race` 需 cgo/gcc（Linux）或 MinGW（Windows） | 必需 |
| 跨平台 IPC | Linux: `golang.org/x/sys/unix` 的 UDS；Windows: `github.com/Microsoft/go-winio` 的 Named Pipe。**新增依赖需先做许可审查**（本仓库 AGPL-3.0） | 必需（择一或两者） |
| 代理核心 | Mihomo / sing-box / Xray 任一，用于验证 daemon 与 agent 协作；CI 可用 `.github/workflows/e2e-build.yml` 产物 | 可选（可替代：只跑 `phlogognosis-demo -local` 与 adapter 测试） |
| 真实订阅/节点 | 不需要；用 `examples/config/*.json` 或本地 loopback 即可 | 可选 |
| 网络与代理 | 仅拉取 Go module 需要网络；其余可离线 | 必需（仅依赖拉取） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB（`-race` 建议 8 GB） | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要；跑真实 e2e 才需自己的订阅配置（**不要**写进仓库） | 可选 |
| 权限 | 普通用户即可；UDS/Named Pipe 不需 root/管理员 | 必需 |

**能否离线完成**：除首次 `go mod download` 外可离线；真实代理 e2e 需要网络与节点。

## 2. 目标与验收标准

1. 出现独立 daemon 进程（建议 `cmd/phlogognosis-daemon`），可启动、响应 §3 的 5 个端点、优雅退出。
2. 至少一个 IPC 传输落地：Linux UDS **或** Windows Named Pipe；loopback HTTP 作为兼容兜底保留。
3. 客户端严格 fail-open：daemon 缺失/慢/重启/报错时，host 保持当前选择与连通性，数据面不阻塞。
4. `POST /v1/observe` 幂等：重放不产生重复记录、不伪造成功；无 path ID 的端到端样本被拒绝。
5. `GET /v1/health` 返回 `api_version` 与 `capabilities[]`；不支持的能力返回 `ErrCapabilityUnsupported` 语义而非空成功。
6. 测试覆盖：多消费者并发读、daemon 挂掉降级、幂等重放、token/权限校验、超时与 validity window。
7. `go test -count=1 ./...` 与 `go test -race -count=1 ./...` 全绿，不回归既有 adapter/agentapi 测试。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `internal/agentapi` 现有实现（health/paths/recommend/observe，loopback + Bearer token）。
- 已只读确认 `storage/store.go`、`storage/records.go` 的记录结构，决定 daemon 复用还是新增加锁封装。
- 已确认 `engine/contract.go` 的 `ErrCapabilityUnsupported` 与 `Capabilities` 集合（新增能力位由 owner 统一改）。
- 与 07、09 确认不同时改 `engine/contract.go`。

## 4. 现状与涉及文件

ROADMAP 记载：Core 是嵌入式库；生产 agent 暴露小的 loopback HTTP API，但没有共享多消费者 daemon、UDS 或 Named Pipe。§3 给出未来 daemon 的端点表与 5 条契约要求（fail-open、有界控制面延迟、API 内无凭据、幂等摄取、版本化 surface）。

- `internal/agentapi/`（含 `server_test.go`）——起点与复用对象。
- `engine/contract.go`、`engine/contract_test.go`——能力位与不支持语义。
- `adapters/generic/generic.go`、`adapters/generic/session.go`——host/session 消费推荐与回写反馈。
- `adapters/mihomo`、`adapters/xray`、`cmd/phlogognosis-agent`——现有三个 agent 消费者形态。
- `storage/store.go`、`storage/records.go`、`storage/store_test.go`——观测/推荐/反馈持久化与保留策略。
- `security/guard.go`——目标策略与 DNS rebinding 防护，daemon 不得绕过。
- `config/config.go`——daemon 配置落点。
- `docs/implementation/ROADMAP.md` §2/§3、`README.md`、`docs/implementation/TEST-STRATEGY.md`——收尾更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version            # 期望 go1.26.x
gofmt -l .            # 期望无输出
go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
mkdir -p docs/evidence/01
git switch -c plan/01-local-daemon-ipc
```

- 判读：`git status --porcelain=v1` 须为空或仅含本计划允许文件；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/01/phase0-baseline.txt`（完整命令输出）。
- do-not-do：本阶段禁止改既有源码；禁止 `git push`；禁止动 `archive` 分支。

### Phase 1 — 契约冻结（先写文档与类型）

**目的**：把 §3 的 5 个端点与 5 条契约固化成可评审接口，避免实现阶段反复改口径。

```bash
ls internal/agentapi
grep -rn "ErrCapabilityUnsupported" --include=*.go . | head -40
grep -rn "api_version\|capabilities" --include=*.go internal/ | head -40
```

- 新建 `docs/architecture/DAEMON-CONTRACT.md`，逐条抄录 §3 端点表与契约要求，补齐：请求/响应字段、错误码、超时默认值、`DecisionValidUntil` 语义、幂等键定义。
- 定义 `api_version` 取值规则（建议 `phlogognosis-daemon/v1`）与 `capabilities[]` 枚举来源（与 `engine.Capability` 对齐）。
- 明确 **fail-open 的可判定定义**：daemon 不可用时 host 保持当前选择，且不产生任何数据面等待；写成可测试断言。
- 明确 `POST /v1/paths` 在当前 agent 模式下不适用（ROADMAP 原文），daemon 阶段标注“未实现/不适用”，不得假装支持。
- 预期输出与判读：契约评审通过；`grep` 输出确认现有字段命名与错误返回方式，据此决定复用还是新增。
- 产出物：`docs/architecture/DAEMON-CONTRACT.md`、`docs/evidence/01/phase1.md`。

### Phase 2 — 把 agentapi 抽成可复用 server 包

**目的**：agent 内嵌 API 与独立 daemon 共用同一套 handler，避免两套实现漂移。

```bash
go test -count=1 ./internal/agentapi/...
go build ./...
```

- 把路由与 handler 抽到可被两个进程复用的位置（保持包名，新增 `NewServer(deps)` 形式的构造函数，依赖接口注入）。
- 把状态（paths/recommend/observe 的存储）抽象成接口：agent 用内存实现，daemon 用带文件锁的持久实现。
- 保持既有 `server_test.go` 全绿；签名变化要写进偏差台账并说明等价性。
- 禁止改行为：只做结构抽取，不改端点语义与字段名。
- 判读：`go test ./internal/agentapi/...` 全绿；`git diff --stat` 只动该包。
- 产出物：重构提交（本地）、`docs/evidence/01/phase2.md`。

### Phase 3 — daemon 进程与生命周期

**目的**：做出可独立启动/停止的进程，保证并发安全与可观测。

```bash
go run ./cmd/phlogognosis-daemon -h
go test -count=1 ./cmd/phlogognosis-daemon/... ./internal/...
```

- 新增 `cmd/phlogognosis-daemon`，参数至少含：监听地址/传输类型、token 来源（环境变量或文件，**不要**命令行明文）、存储目录、日志级别、优雅退出超时。
- 单实例保护：pidfile 或文件锁；重复启动明确报错退出，不静默覆盖。
- 优雅退出：收到 SIGTERM/SIGINT 后停止接受新请求、排空在途请求、落盘后退出；超时强制退出并记录。
- 所有 handler 加请求超时（建议默认 2s，可配），超时返回明确错误而不是挂起。
- 日志不得打印 token、订阅 URL、节点凭据；沿用 `observability/redact` 脱敏。
- 判读：`-h` 打印用法；五个端点行为符合契约；`kill` 后超时内退出且无 goroutine 泄漏。
- 产出物：`cmd/phlogognosis-daemon`、新增测试、`docs/evidence/01/phase3.md`。

### Phase 4 — IPC 传输层（UDS / Named Pipe / loopback HTTP）

**目的**：提供非 TCP 的本机 IPC，同时保留 loopback HTTP 兜底。

```bash
go test -count=1 ./internal/ipc/...
go build ./...
```

- 新增 `internal/ipc`，抽象 `Listener`/`Dialer`，实现 UDS（Linux）与 Named Pipe（Windows）；不支持的平台返回 `ErrCapabilityUnsupported` 语义。
- UDS 路径权限设为仅属主可读写（0600）；Named Pipe 设置仅当前用户可访问的 ACL。
- loopback HTTP 保留为 fallback，并在 `/v1/health` 的 `capabilities[]` 中区分传输类型。
- **依赖引入前**做许可审查（go-winio、x/sys），结论写入 `docs/THIRD_PARTY.md` 与偏差台账。
- 为每种传输写最小往返测试（启动 server → client 调 health → 关闭）。
- 判读：两种传输各自通过往返测试；权限检查生效；`go.mod` 变更可解释。
- 产出物：`internal/ipc` + 测试、go.mod/go.sum 变更、`docs/THIRD_PARTY.md` 更新。

### Phase 5 — 客户端 SDK 与 fail-open

**目的**：daemon 不可用时 agent 完全不受影响，这是硬约束。

```bash
go test -count=1 -race ./adapters/... ./internal/...
go test -count=1 -run 'Daemon|FailOpen|Idempot' ./...
```

- 新增客户端（建议 `internal/daemonclient`）：所有调用带 context 超时；失败一律降级为“保持当前选择”并记录一次可观测事件。
- 实现 validity window：推荐携带 `DecisionValidUntil`，过期视为 stale，不得当新鲜使用。
- 实现幂等摄取：观测/反馈 append-only，重试返回原始错误/状态，不重复写入、不伪造成功。
- 拒绝无 path ID 的端到端样本（ROADMAP §3 要求）。
- 三类测试：daemon 未启动、daemon 中途被杀、daemon 返回错误/超时；断言 host 选择与连通性不变且无数据面阻塞。
- 判读：降级测试全绿；`-race` 无竞争；关闭 daemon 后 agent 仍按原选择工作。
- 产出物：客户端包 + 降级测试、`docs/evidence/01/phase5.md`。

### Phase 6 — 多消费者验证与文档

**目的**：证明“共享选择”真的成立。

```bash
go test -count=1 ./...
go test -race -count=1 ./...
```

- 双消费者测试：两个 client 同时读同一份 paths/recommend，断言读到一致快照且互不破坏状态。
- 并发写测试：两个 client 同时 `POST /v1/observe`，断言记录数正确、无丢失、无重复（幂等键生效）。
- 补 `docs/architecture/DAEMON-CONTRACT.md` 的实际字段与示例；更新 ROADMAP §2 第 1 行与 §3 现状描述。
- 更新 README「Status and scope」中 “no shared daemon” 那句。
- 判读：全量测试通过；文档与实现一致。
- 产出物：测试、文档更新、最终报告。

## 6. 闸门与回退分支

| 阶段 | 进入下一阶段的条件（闸门） | 失败回退 |
|---|---|---|
| Phase 0→1 | 基线全绿且工作区干净 | 停机报告，不清理工作区 |
| Phase 1→2 | 契约文档评审通过，字段/错误码/超时/幂等键齐全 | 回到 Phase 1 补齐 |
| Phase 2→3 | agentapi 重构后既有测试全绿且行为未变 | 用备份还原该包，缩小重构范围 |
| Phase 3→4 | daemon 可启停、五个端点可用、超时生效 | 回退 daemon 提交，保留 Phase 2 |
| Phase 4→5 | IPC 往返测试通过、权限生效、许可已审查 | 只保留 loopback HTTP，IPC 记 ENV-BLOCKED |
| Phase 5→6 | 三类 fail-open 与幂等测试全绿 | 回退客户端接入，daemon 仅作只读服务 |
| Phase 6→收尾 | 全量 `go test` + `-race` 全绿，多消费者测试通过 | 按偏差台账降级交付并如实报告 |

## 7. 偏差处理（以执行中实际为准）

现场可复核证据优先于本计划。禁止为让计划“看起来对”而改计划、伪造输出、隐藏失败或跳过闸门。台账路径 `docs/evidence/01/deviations.md`（字段：编号 / 阶段 / 计划原文 / 实际情况 / 处置 / 影响 / 证据）。

预设处置分支（按序匹配，未命中停机问人）：

1. **路径或符号不存在**：先 `git ls-files | grep -i <关键字>`、`grep -rn "<符号>" --include=*.go .`；按真实路径继续并记 `PATH-DIFF`；确实不存在记 `MISSING-MODULE` 并停机，禁止凭空创建。
2. **环境/工具版本不符**：记 `ENV-BLOCKED`，降级为契约 + 文档 + 单测，报告写明“未在真实环境验证”，禁止 mock 冒充真实环境。
3. **依赖不可用或许可冲突**：记 `DEP-BLOCKED`，改用可替代方案或停机；不得绕过许可审查直接 `go get`。
4. **测试失败**：Phase 0 已记录的记 `PRE-EXISTING-FAILURE`；基线绿而现在红记 `REGRESSION` 并回退本阶段改动。
5. **需改范围外文件**：记 `SCOPE-EXPAND` 并停机确认。
6. **ROADMAP/README 与代码不一致**：以代码为准，记 `DOC-CONFLICT`，收尾报告列出差异，由人决定是否改文档。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`，已有他人未提交改动即停机。
- 备份要改的既有文件到 `docs/evidence/01/backup/<原路径>`，回退用 `cp`，不要用 `git checkout` 覆盖他人工作。
- 新文件先写 `<name>.tmp`，`gofmt -l` 与 `go build` 通过后 `mv` 原子替换。
- 分波次：先看剩余性能（`nproc`、`free -g`），波次划分见 `00-未完项清单与总则.md`；本项属波次 2，需与 07 协调。

## 9. do-not-do 清单

- 禁止 `git push`、改远端、force push、删远端分支；只做本地提交与证据归档。
- 禁止修改或删除 `archive` 分支；对照旧实现只用 `git show archive:<path>`。
- 禁止把 daemon 做成数据面依赖：包转发、DNS、拨号都不得等待控制面。
- 禁止在 API 中传递引擎凭据、订阅链接、节点密码；凭据只留在 host adapter。
- 禁止用“返回空列表/空成功”表示不支持，必须是 `ErrCapabilityUnsupported` 语义。
- 禁止把 loopback HTTP 的 token 硬编码进仓库或写进明文日志。
- 禁止在未做许可审查前引入新的 IPC 第三方依赖。
- 禁止把 `unknown` 当 `zero`；禁止改既有 golden 与断言来让测试变绿。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -count=1 -v ./internal/agentapi/... ./internal/ipc/... ./cmd/phlogognosis-daemon/...
go test -count=1 -race ./internal/... ./adapters/...
go test -count=1 -run 'TestDaemon|TestFailOpen|TestIdempotent|TestMultiConsumer' ./...
```

## 11. 完成后的收尾

1. 证据归档到 `docs/evidence/01/`，偏差台账收口。
2. 文档更新（只改相关段落）：ROADMAP §2 第 1 行与 §3（写明真实状态与证据路径）、TEST-STRATEGY、README「Status and scope」。
3. ROADMAP 勾选方式：§2 是表格，**不要**自行加勾选符号；采用“状态列写明进展 + 指向证据文件”。
4. 提交建议：`git add -A && git commit -m "feat(01): <一句话说明>"`，一阶段一提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板输出。

**本项收尾补充**：务必在 ROADMAP §3 明确标注哪些端点已实现、哪些仍 deferred（尤其 `POST /v1/paths`）。若只完成 loopback HTTP 而未做 UDS/Named Pipe，§2 该行必须如实保留 “no UDS or Named Pipe”。

## 附 A. 每个 commit 同步文档（总则 §9 强制）

提交前必须执行：

```bash
git status --short
git diff --name-only
git diff --cached --name-only
```

- 改动涉及 `docs/`、`docs/implementation/ROADMAP.md`、`docs/refactor/` 八份文档、`README.md`、CI 配置、Docker / 部署文件、示例代码、配置样例时，必须**同 commit 或紧邻 commit** 更新文档。
- 删除 / 改名路径后用 `rg -n --hidden -g '!.git' '<old>'` 检索残留引用，命中项修正或显式标注为历史归档。
- commit message 必须写明是否含文档同步（`docs:` 前缀或正文 `docs synced`）；无法同步时记入 `docs/evidence/<编号>/deviations.md`（原因 + 涉及文档 + 补做计划）。
- 存在未同步的文档引用时**不得进入下一阶段**；发现失效引用**优先修文档**，不删代码证据。
- 阶段收尾：全仓库旧路径 / 旧名称命中数为 0 或均有归档说明。

## 附 B. 依赖与许可证审查（总则 §10 强制）

引入任何依赖（含间接依赖）前必须登记到 `docs/evidence/<编号>/deps-licenses.md`，字段：模块、版本、许可证、上游 LICENSE/NOTICE URL、用途、是否可被宿主已有依赖替代、与宿主 `go.mod` 的版本冲突评估、结论、证据、审查日期。

```bash
go list -m all
go mod why -m <module>
go mod graph
go list -json -deps ./... | jq -r 'select(.Licenses != null) | "\(.Path) \(.Licenses)"' | sort -u
```

建议再用 `go-licenses` / `syft` 类工具全量核对并存档。

- 禁止 GPL / AGPL / LGPL 等传染性或强约束许可证；宽松许可（MIT / BSD-3-Clause / Apache-2.0 等）必须保留原始 LICENSE 与 NOTICE，并登记 `docs/THIRD_PARTY.md`。
- 许可证不明确、来源可疑、包名与仓库不一致、疑似被劫持的模块：一律不引入。
- 与宿主版本冲突不可解时，改接口注入或可选 build tag（默认关闭），**不得强行升级宿主**。
- 许可证结论无法从上游 LICENSE 原文确认时**停下问人**，不得凭印象填写；本文件不预设任何依赖的许可证结论。

## 附 C. 本项依赖审查要点（本项已移入暂缓）

- 若未来重启，候选依赖可能包括命名管道 / UDS 相关库（如 go-winio 类）与 HTTP/IPC 库，**引入前必须实测上游 LICENSE 原文与间接依赖**。
- 与嵌入式定位冲突的部分（独立常驻进程、IPC 对外形态）不得进入产品路径；仅可作为仓库内部工具。
- 与宿主 `go.mod` 冲突不可解时改走接口注入或可选 build tag，不得强行升级宿主。
> **定稿声明**：本目录所有范围与取舍已于 2026-12-11 由用户拍板定稿，不再保留未决选项；具体决议与理由见主文件夹 `00-未完项清单与总则.md` §11。