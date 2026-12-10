# 03 QUIC 握手探测（QUIC handshake probing）

> 执行计划，不是实现报告；除标注「ROADMAP 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 03 |
| 标题 | QUIC 握手探测 |
| 来源 | ROADMAP.md §2 DEFER 表第 3 行；README「Status and scope」 |
| ROADMAP 记载状态 | 原文：无 QUIC 握手、0-RTT 或迁移探测；触发条件：host 暴露 QUIC 拨号与握手元数据 |
| 优先级建议 | 中低（需引入依赖与许可审查；09 强依赖本项） |
| 依赖 | 无前置；**是 09 的前置**；与 09 共享 `engine/contract.go` |

## 1. 所需设备与环境

本项需要**一个能完成 QUIC 握手的对端**与**一个支持 QUIC 的 Go 库**；不需要特殊硬件。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机即可 | 必需 |
| 操作系统 | Linux（推荐）或 Windows 11；WSL2 可用 | 必需 |
| Go 工具链 | go1.26.x | 必需 |
| QUIC 库 | 候选 `github.com/quic-go/quic-go`（**引入前必须做许可审查**并登记 `docs/THIRD_PARTY.md`；若与 AGPL-3.0 不兼容则换方案或只交付契约） | 必需 |
| 本地 QUIC 服务端 | 自建最小服务端（同一库），仅用于测试；证书自签，**私钥不入库** | 必需 |
| 真实 QUIC 目标 | 可选：公网支持 QUIC 的站点（需网络，且结果不可控） | 可选 |
| 抓包 | Wireshark / tcpdump（验证 Initial/Handshake 报文与 0-RTT） | 可选（建议） |
| 权限 | 普通用户即可；UDP 端口 > 1024 即可 | 必需 |
| 网络与代理 | 拉依赖与公网验证需网络；本地服务端测试可离线。**注意**：经代理/TUN 时 UDP 可能被阻断或改写，必须记录 | 必需（依赖拉取） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要；测试证书自签生成 | — |

**能否离线完成**：本地服务端测试可离线（依赖拉取后）。

**可替代方案**：host 不暴露 QUIC 拨号或库不可用时，交付“能力位 + 契约 + `unsupported` 路径 + 文档”，明确未实现探测。

## 1.1 嵌入式约束与宿主兼容性（2026-12-11 用户裁决）

**定位**：PhlogoGnosis 作为 Go 代码被 mihomo / sing-box 等宿主**直接 import 使用**，不是独立部署的服务或守护进程。

- **被哪些宿主 import**：mihomo、sing-box 等 Go 项目；对外只暴露 Go 包接口（函数 / interface + `context`），**不得**是 HTTP / IPC / 守护进程形态。
- **依赖冲突（本项最高风险）**：宿主自身可能已依赖 `github.com/quic-go/quic-go`。**禁止本库直接新增 quic-go 依赖**；QUIC 拨号与握手探测必须通过**宿主注入**的 `PathQUICDialer` 能力完成，宿主未提供时返回 `engine.ErrCapabilityUnsupported`，不得降级为“假装支持”。
- **是否需要 root / 特权**：不需要。QUIC 走普通 UDP 套接字，不得要求 `CAP_NET_RAW`、不得修改内核参数。
- **对宿主连接管理的影响**：不得抢占宿主的拨号与连接生命周期；本库只做**探测与观测**，不建立、不接管业务连接。
- **范围收敛（相对原计划）**：仅保留「握手元数据探测 + 能力位 + 四态映射」；原计划中任何需要自建 QUIC 栈、引入 QUIC 依赖的子步骤一律 **deferred**，并在证据中写明原因。

## 2. 目标与验收标准

1. `engine` 出现 QUIC 探测能力位（建议 `CapQUICProbe`），不支持时返回 `ErrCapabilityUnsupported`。
2. 存在 `PathQUICDialer` 风格的接口抽象：host 提供拨号与握手元数据，Core 只消费。
3. 探测输出可判定：握手是否成功、握手耗时、是否 0-RTT、版本、是否发生重传/阻断。
4. 结果以四态 Observation 表达：`measured` / `failed` / `unknown` / `unsupported`，不得把“UDP 被阻断”写成成功。
5. 探测受 `security/guard.go` 约束（禁止探测私网/链路本地/metadata 地址）。
6. 新增测试：成功握手、握手失败、UDP 被阻断、host 不支持、0-RTT 与否、目标被 guard 拒绝。
7. `go test -count=1 ./...` 与 `-race` 全绿；默认套件不需要网络。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已确认 `engine/contract.go` 的能力位机制与 `ErrCapabilityUnsupported` 用法。
- 已确认 `measurement/` 的宏注册方式与四态映射。
- 已完成候选 QUIC 库的许可审查（结论写入 `docs/THIRD_PARTY.md`）。
- 已确认 `security/guard.go` 的目标策略与 DNS rebinding 校验。

## 4. 现状与涉及文件

ROADMAP 记载：Core 无 QUIC 握手、0-RTT 或迁移探测；触发条件是 host 暴露 QUIC 拨号与握手元数据。README 同样列为 deferred。

- `engine/contract.go`、`engine/contract_test.go`——能力位与不支持语义。
- `measurement/`（`netmacro/`、宏注册与四态映射）——新探测的落点。
- `domain/observation.go`、`domain/path.go`——观测与 provenance。
- `security/guard.go`、`security/guard_test.go`——目标策略。
- `scheduler/`——探测的调度与预算。
- `docs/architecture/MEASUREMENT-ENGINE.md`、`docs/implementation/TEST-STRATEGY.md`、`docs/THIRD_PARTY.md`——文档更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/03
git switch -c plan/03-quic-handshake-probing
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/03/phase0-baseline.txt`。

### Phase 1 — 依赖与许可裁决

```bash
go list -m all | head -40
grep -n "require\|replace" go.mod
```

- 评估候选库的许可证、维护状态、是否需要 cgo、对 Go 1.26 的支持。
- 结论写入 `docs/evidence/03/dep-decision.md` 与 `docs/THIRD_PARTY.md`。
- 判读：有明确“可用/不可用”结论与理由；不可用则本项降级为契约交付。
- 产出物：决策记录。

### Phase 2 — 契约与能力位

- 在 `engine` 增加 `CapQUICProbe` 与 `PathQUICDialer` 接口（只定义，不实现 host）。
- 未实现时所有路径返回 `ErrCapabilityUnsupported`，不得返回空成功。
- 定义握手观测字段：success、handshake duration、0-RTT used、version、retry/timeout 类别。
- 新增契约测试：能力位缺失 → `unsupported`；接口存在但 host 未实现 → `unsupported`。
- 判读：契约测试通过；既有断言不变。
- 产出物：契约 + 测试。

### Phase 3 — 实现探测

```bash
go build ./...
go test -count=1 ./measurement/... ./engine/...
```

- 在 `measurement/`（或新包 `measurement/quicprobe`）实现：经 guard 校验目标 → 拨号 → 采集握手元数据 → 映射四态。
- 超时、字节预算、最大并发受 `measurement/budget.go` 与调度器约束。
- 明确失败分类：UDP 被阻断、握手超时、证书/参数错误、版本不协商；每类映射到 `failed` 或 `unknown`，不猜。
- provenance 标注协议（QUIC）与 scope。
- 判读：单测覆盖各失败分类；`-race` 无竞争。
- 产出物：实现 + 单测。

### Phase 4 — 本地服务端与集成测试

```bash
go test -count=1 -tags quic -v ./testing/quic/... || true
go test -count=1 ./...            # 默认套件必须不受影响
```

- 写最小 QUIC 服务端（测试专用，证书自签生成，不入库）。
- 断言：握手成功、耗时被记录、0-RTT 与否可判定、版本可读。
- 断言：关闭 UDP/施加阻断时为 `failed`；目标为私网地址时 guard 拒绝。
- 测试加 build tag `quic`，默认套件不编译、不需网络。
- 判读：带 tag 全绿；默认套件结果与基线一致。
- 产出物：测试 + `docs/evidence/03/phase4-run.txt`。

### Phase 5 — 公网验证（可选）

- 对公网 QUIC 站点跑一次，记录目标、时间、是否经代理/TUN、结果与波动。
- 无网络或被阻断 → 记 `ENV-BLOCKED`，不得把本地结果写成公网验证。
- 产出物：`docs/evidence/03/public-run.md`。

### Phase 6 — 文档与收尾

- 更新 ROADMAP §2 第 3 行（真实状态 + 证据路径）、README deferred 表述、TEST-STRATEGY、MEASUREMENT-ENGINE 文档。
- 若引入依赖，`docs/THIRD_PARTY.md` 必须已更新。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 许可与可用性有明确结论 | 降级为契约交付 |
| Phase 2→3 | 契约测试通过、不支持路径正确 | 回退契约 |
| Phase 3→4 | 单测覆盖失败分类、`-race` 通过 | 修实现 |
| Phase 4→5 | 带 tag 集成测试全绿、默认套件不受影响 | 回退集成测试 |
| Phase 5→6 | 公网证据或 ENV-BLOCKED 记录 | 如实报告 |
| Phase 6→收尾 | 文档与实现一致、依赖已登记 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/03/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：用 `git ls-files | grep -i`、`grep -rn` 定位；不存在则停机，禁止凭空创建。
2. `ENV-BLOCKED`（UDP 被阻断、无网络、库不可用）：降级为契约 + `unsupported` + 文档，报告写明未做真实握手验证。
3. `DEP-BLOCKED`（许可冲突）：不引入依赖，记台账并交付契约方案。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分基线失败与回归，回归则回退本阶段。
5. `SCOPE-EXPAND`：停机确认。
6. `DOC-CONFLICT`：以代码为准，收尾列出差异。

禁止：伪造握手成功、把 UDP 阻断写成 `measured`、绕过 guard、隐藏依赖许可问题。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/03/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，校验后 `mv`。
- 本项与 09 串行（09 依赖本项）；与 01/07 协调 `engine/contract.go` 的 owner。

## 9. do-not-do 清单

- 禁止 `git push`、改远端、force push；禁止动 `archive` 分支。
- 禁止未做许可审查就 `go get` 引入 QUIC 库。
- 禁止把测试证书私钥、真实节点凭据写进仓库。
- 禁止绕过 `security/guard.go` 探测私网/链路本地/metadata 地址。
- 禁止把 `unsupported` / `unknown` 写成 `measured`；禁止改既有 golden 让测试变绿。
- 禁止让默认 `go test ./...` 需要网络或 QUIC 服务端。
- 禁止在本项里实现连接迁移（那是 09）。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -count=1 -v ./engine/... ./measurement/... ./security/...
go test -count=1 -tags quic -v ./testing/quic/...
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/03/`，偏差台账收口。
2. 文档更新：ROADMAP §2 第 3 行、README、TEST-STRATEGY、MEASUREMENT-ENGINE、`docs/THIRD_PARTY.md`。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明是否完成真实握手验证（本地 / 公网 / 仅契约）。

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

## 附 C. 本项依赖审查要点

- 候选依赖：`github.com/quic-go/quic-go`（仅在启用可选 build tag `quicprobe` 时才可能引入）。**必须实测其上游 LICENSE 原文与全部间接依赖**，不得凭印象记录。
- 默认路径依赖宿主注入的 `PathQUICDialer`，**不新增依赖**；宿主未提供时返回 `unsupported`。
- 若开启可选构建：必须评估与宿主 `go.mod` 中 quic-go 版本的冲突；冲突不可解则保持默认关闭，并在 `docs/evidence/03/deps-licenses.md` 记录结论与证据。
- 可选构建必须在 CI 中做**双构建验证**（默认构建 + 带 tag 构建），两者均不得引入特权要求。
> **定稿声明**：本目录所有范围与取舍已于 2026-12-11 由用户拍板定稿，不再保留未决选项；具体决议与理由见主文件夹 `00-未完项清单与总则.md` §11。