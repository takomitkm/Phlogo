# 04 IPv6 STUN 与 NAT 分类（IPv6 STUN / NAT classification）

> 执行计划，不是实现报告；除标注「ROADMAP 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 04 |
| 标题 | IPv6 STUN 与 NAT 分类 |
| 来源 | ROADMAP.md §2 DEFER 表第 4 行；README「Status and scope」 |
| ROADMAP 记载状态 | 原文：STUN 解析已支持 IPv6 XOR-MAPPED-ADDRESS，但分类只用 IPv4 loopback 跑过，没有 IPv6 alternate-endpoint 场景或部署验证；无 alternate endpoint 时必须保持 `unknown` |
| 优先级建议 | 中（主要是补场景与部署验证，风险可控） |
| 依赖 | 无 |

## 1. 所需设备与环境

本项需要**真实 IPv6 通路**才能做到“部署验证”；纯 loopback 只能覆盖解析与单测。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机；真实 IPv6 验证需要一条 IPv6 出口（云主机、VPS 或本地 IPv6 网络） | 必需 / 可选（真实验证） |
| 操作系统 | Linux（推荐）或 Windows 11；WSL2 可跑单测 | 必需 |
| IPv6 环境 | 至少一个全局 IPv6 地址（`ip -6 addr`）与可达的 IPv6 路由；`curl -6` 可用 | 必需（部署验证） |
| STUN 服务器 | 支持 IPv6 的 STUN 服务（自建 coturn 或可信公共服务）；**不引入新的运行时依赖**，客户端用现有实现 | 必需（真实验证） |
| alternate endpoint | 能提供 IPv6 alternate endpoint 的 STUN 服务（否则分类只能 `unknown`） | 可选（决定可验证范围） |
| Go 工具链 | go1.26.x | 必需 |
| 抓包 | tcpdump / Wireshark（验证 STUN 报文与 mapped address） | 可选 |
| 权限 | 普通用户即可；自建 STUN 需开 UDP 端口（可能需 root 绑 3478） | 可选 |
| 网络与代理 | 真实验证需 IPv6 网络；**代理/TUN 可能禁用 IPv6 或改写源地址，必须记录** | 必需（真实验证） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 2 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要 | — |

**能否离线完成**：解析与单测可离线；NAT 分类的部署验证必须联网（IPv6）。

**可替代方案**：无 IPv6 出口时，交付“解析覆盖 + IPv6 单测（构造报文）+ 明确标注未做部署验证”，记 `ENV-BLOCKED`。

## 1.1 嵌入式约束与宿主兼容性（2026-12-11 用户裁决）

**定位**：PhlogoGnosis 作为 Go 代码被 mihomo / sing-box 等宿主**直接 import 使用**，不是独立部署的服务或守护进程。

- **被哪些宿主 import**：mihomo、sing-box 等 Go 项目；对外只暴露 Go 包接口 + `context`，不得是 HTTP / IPC / 守护进程形态。
- **依赖冲突**：尽量只用标准库（`net`、`net/netip`）；若需 `golang.org/x/net` 则必须先确认宿主已依赖同一大版本，避免 go.mod 版本冲突。
- **是否需要 root / 特权**：不需要。只允许**出站** UDP 探测，**不得监听端口**、不得创建 raw socket。
- **对宿主连接管理的影响**：不得接管宿主连接；宿主若已自带 STUN / NAT 探测，应优先**消费宿主结果**，宿主未提供时才自探测，否则返回 `unsupported`。
- **硬约束不变**：无 alternate endpoint 时必须 `unknown`，不得推断；四态语义与 `domain/observation.go` 保持一致。

## 2. 目标与验收标准

1. IPv6 STUN 解析在真实 IPv6 环境下被验证：XOR-MAPPED-ADDRESS 正确解码，地址族与端口正确。
2. NAT 分类在 IPv6 场景下有明确行为：有 alternate endpoint 时可判定；**无 alternate endpoint 时必须返回 `unknown`**（ROADMAP 原文硬约束）。
3. 分类输出区分：IPv6 无 NAT / NAT66 / 未知；不得把“IPv6 可用”直接当成“无 NAT”。
4. 所有四态正确：`measured` / `failed` / `unknown` / `unsupported`，不得把不可判定写成成功。
5. 目标仍受 `security/guard.go` 约束；STUN 服务器地址不得绕过策略。
6. 新增测试：IPv6 mapped address 解码、IPv6 成功/超时、无 alternate → `unknown`、IPv4 行为不回归。
7. 默认 `go test ./...` 不需要 IPv6 网络。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `measurement/netmacro` 的 STUN 实现与 `decodeSTUNAddress` 现有行为（含 IPv6 分支）。
- 已确认分类逻辑对“缺失 alternate endpoint”的现有处理。
- 已确认 `domain/observation.go` 的四态与 provenance 字段。

## 4. 现状与涉及文件

ROADMAP 记载：解析已支持 IPv6 XOR-MAPPED-ADDRESS，但分类只用 IPv4 loopback 跑过，没有 IPv6 alternate-endpoint 场景或部署验证；明确要求无 alternate 时保持 `unknown`。README 同样列为 deferred。

- `measurement/netmacro/`（含 `decodeSTUNAddress`）——STUN 解析与分类落点。
- `domain/observation.go`、`domain/path.go`——观测四态与 provenance。
- `security/guard.go`、`security/guard_test.go`——目标策略。
- `measurement/budget.go`——探测预算与超时。
- `docs/architecture/MEASUREMENT-ENGINE.md`、`docs/implementation/TEST-STRATEGY.md`、`docs/implementation/ROADMAP.md` §2 第 4 行——文档更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/04
git switch -c plan/04-ipv6-stun-nat
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/04/phase0-baseline.txt`。

### Phase 1 — 环境探测与现状核对

```bash
ip -6 addr show scope global || true
ip -6 route || true
curl -6 -s -m 5 https://[2606:4700:4700::1111] -o /dev/null -w '%{http_code}\n' || true
grep -rn "decodeSTUNAddress\|XOR-MAPPED\|alternate" --include=*.go measurement/ | head -40
```

- 记录是否有全局 IPv6、是否有 IPv6 出口、是否经代理/TUN。
- 核对现有解析与分类分支，记录“无 alternate 时当前返回什么”。
- 判读：若当前无 alternate 时返回的不是 `unknown`，这是**必须修正的偏差**，记入台账。
- 产出物：`docs/evidence/04/env.md`、现状核对记录。

### Phase 2 — 补齐解析与分类语义

```bash
go test -count=1 ./measurement/...
```

- 明确 IPv6 分类枚举与判定条件；写清“何时 `unknown`”。
- 若存在“无 alternate 却给出判定”的路径，修正为 `unknown`（这是 ROADMAP 硬要求），并补测试锁定。
- provenance 标注协议（STUN）与地址族。
- 判读：新增单测覆盖 IPv6 解码与 `unknown` 分支；既有 IPv4 测试不回归。
- 产出物：实现 + 单测。

### Phase 3 — IPv6 单测（离线可做）

- 构造 IPv6 XOR-MAPPED-ADDRESS 报文做解码测试（固定字节数组，不依赖网络）。
- 构造无 alternate endpoint 的响应 → 断言 `unknown`。
- 构造超时/畸形报文 → 断言 `failed`/`unknown`，不猜。
- 判读：全部离线通过；默认套件不需 IPv6。
- 产出物：测试 + 运行输出。

### Phase 4 — 真实 IPv6 部署验证

```bash
go test -count=1 -tags ipv6 -v ./testing/stun/... || true
```

- 对支持 IPv6 的 STUN 服务跑真实探测：记录 mapped address、是否与本机出口一致、分类结果。
- 有 alternate endpoint 时验证分类可判定；无则验证 `unknown`。
- 记录是否经代理/TUN、目标服务、时间、结果波动（多次运行）。
- 无 IPv6 出口 → 记 `ENV-BLOCKED`，不得把 loopback 结果写成部署验证。
- 判读：结果与预期一致或可解释；不得出现“不可判定却给结论”。
- 产出物：`docs/evidence/04/ipv6-run.md`（含环境、目标、多次结果）。

### Phase 5 — 文档与收尾

- 更新 ROADMAP §2 第 4 行：写明 IPv6 分类已验证到什么程度（解析 / 分类 / 部署），无 alternate 的 `unknown` 约束是否已落实。
- 更新 README deferred 表述、TEST-STRATEGY、MEASUREMENT-ENGINE。
- 若未做部署验证，必须在 ROADMAP 保留“未在真实 IPv6 环境验证”。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 环境与现状核对完成，无 alternate 行为已确认 | 补核对 |
| Phase 2→3 | `unknown` 约束落实、IPv4 不回归 | 回退语义改动 |
| Phase 3→4 | 离线单测全绿 | 补测试 |
| Phase 4→5 | 真实 IPv6 证据或 ENV-BLOCKED 记录 | 如实报告 |
| Phase 5→收尾 | 文档与实现一致 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/04/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：用 `git ls-files | grep -i`、`grep -rn` 定位；不存在则停机。
2. `ENV-BLOCKED`（无 IPv6 出口、STUN 服务不可用、代理禁用 IPv6）：降级为“解析 + 离线单测”，报告写明未做部署验证。
3. `DEP-BLOCKED`：不引入新依赖。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分并回退。
5. `SCOPE-EXPAND`：停机确认。
6. `DOC-CONFLICT`：以代码与实测为准，收尾列出差异。

禁止：伪造 IPv6 验证结果、把 loopback 当部署验证、把不可判定写成结论。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/04/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，校验后 `mv`。
- 本项属波次 1，可与 02、11 并行（不共享文件、不需 root）。

## 9. do-not-do 清单

- 禁止 `git push`、改远端；禁止动 `archive` 分支。
- 禁止在无 alternate endpoint 时给出 NAT 判定（必须 `unknown`）。
- 禁止把“IPv6 可用”等同于“无 NAT”。
- 禁止绕过 `security/guard.go` 探测受限地址。
- 禁止让默认 `go test ./...` 依赖 IPv6 网络或外部 STUN 服务。
- 禁止改既有 golden 让测试变绿；禁止顺手重构。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -count=1 -v ./measurement/... ./security/...
go test -count=1 -tags ipv6 -v ./testing/stun/...
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/04/`，偏差台账收口。
2. 文档更新：ROADMAP §2 第 4 行、README、TEST-STRATEGY、MEASUREMENT-ENGINE。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明是否完成真实 IPv6 部署验证。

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
> **定稿声明**：本目录所有范围与取舍已于 2026-12-11 由用户拍板定稿，不再保留未决选项；具体决议与理由见主文件夹 `00-未完项清单与总则.md` §11。