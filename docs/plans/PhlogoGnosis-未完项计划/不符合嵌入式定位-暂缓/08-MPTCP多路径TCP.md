> **已移入原因（2026-12-11 用户裁决：产品定位变更为「作为 Go 代码直接嵌入 mihomo / sing-box 等宿主使用」）**
>
> MPTCP 需要内核参数（`net.mptcp.enabled`）与 root / 特权环境；嵌入式库**不得要求宿主修改内核 sysctl**，也不得要求特权。
> **是否仍可保留为仓库内部工具**：可以，仅作为仓库内部验证工具（build tag 隔离、仅在具备条件的环境运行），不构成产品能力。
> **未来恢复条件**：宿主自身已启用并暴露多路径能力、且本库只需感知“该路径是否为 MPTCP”时，重开评估（仅观测，不建连）。
> 以下原计划内容完整保留，仅作参考；其中「唯一 owner / 单写者」类表述已被 00 总则的冲突裁决规则取代。

# 08 MPTCP 多路径 TCP（Multipath TCP）

> 执行计划，不是实现报告；除标注「ROADMAP 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 08 |
| 标题 | MPTCP 多路径 TCP |
| 来源 | ROADMAP.md §2 DEFER 表第 8 行；README「Status and scope」 |
| ROADMAP 记载状态 | 原文：没有 MPTCP socket 选项、调度器或聚合；触发条件：host 拨号器暴露 MPTCP 且平台支持 |
| 优先级建议 | 低（强依赖内核与 host 能力） |
| 依赖 | 无；与 02/12 争用 root/netns，波次上错开 |

## 1. 所需设备与环境

本项是**平台能力驱动**：没有 MPTCP 内核支持与 host 暴露，就只能交付契约与文档。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机；真实验证需要**两条可同时使用的网络路径**（双网卡、双 APN、或 netns 模拟） | 必需 / 可选（真实验证） |
| 操作系统 | Linux 内核 ≥ 5.6（MPTCP v1）；macOS 有 MPTCP 但接口不同；**Windows 不支持** | 必需（真实验证） |
| 内核开关 | `net.mptcp.enabled=1`（需 root 或 sysctl 权限） | 必需（真实验证） |
| 工具 | `iproute2`（`ip`、`ss`）、`ss -M` 查看 MPTCP 连接、`tcpdump`（验证 MPTCP 选项） | 必需（验证） |
| 拓扑 | netns + 两个 veth 模拟双路径；或真实双网卡 | 必需（验证） |
| Go 工具链 | go1.26.x | 必需 |
| host 拨号器 | 必须能设置 MPTCP socket 选项（`IPPROTO_TCP` + `TCP_MULTIPATH_*` 或 `SOL_MPTCP`）；现有 adapter 大概率不支持 | 必需（真实验证） |
| 权限 | root 或 `CAP_NET_ADMIN`；sysctl 修改需 root | 必需（真实验证） |
| 网络与代理 | 仅拉依赖需网络；netns 场景可离线 | 必需（依赖拉取） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要 | — |

**能否离线完成**：契约与单测可离线；真实验证需 Linux + root + 双路径。

**可替代方案**：平台不支持或 host 不暴露时，交付“能力位 + `unsupported` 路径 + 文档”，记 `ENV-BLOCKED`，不得用普通 TCP 冒充 MPTCP。

## 2. 目标与验收标准

1. 能力位（建议 `CapMPTCP`）：host 未暴露时返回 `unsupported`，不得降级为普通 TCP 并声称 MPTCP。
2. 观测能区分：单路径 TCP / MPTCP 已协商 / MPTCP 未协商 / 不支持。
3. 若平台支持：真实双路径下能验证 MPTCP 协商成功（`ss -M` 可见、`tcpdump` 可见 MPTCP 选项）。
4. 调度器/聚合**不在本项范围**：本项只做探测与能力上报；若要调度需 `SCOPE-EXPAND` 确认。
5. 不得影响既有单路径 TCP 行为与测试。
6. 默认 `go test ./...` 不需要 MPTCP 或 root。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `engine/contract.go` 能力位与 `measurement/` 探测接入方式。
- 已确认 host/adapter 是否能设置 MPTCP 选项（查代码，不猜）。
- 已确认目标平台内核版本与 `net.mptcp.enabled`。

## 4. 现状与涉及文件

ROADMAP 记载：没有 MPTCP socket 选项、调度器或聚合；只有当 host 拨号器暴露 MPTCP 且平台支持时才启动。README 同样列为 deferred。

- `engine/contract.go`——能力位。
- `measurement/`（含 `netmacro/`）——探测接入。
- `adapters/`——host 拨号边界。
- `domain/observation.go`——四态与 provenance。
- `docs/architecture/MEASUREMENT-ENGINE.md`、`docs/implementation/TEST-STRATEGY.md`、`docs/implementation/ROADMAP.md` §2 第 8 行——文档更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/08
git switch -c plan/08-mptcp
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/08/phase0-baseline.txt`。

### Phase 1 — 平台与 host 能力探测

```bash
uname -r
sysctl net.mptcp.enabled 2>/dev/null || echo NO_SYSCTL
sudo sysctl -w net.mptcp.enabled=1 2>/dev/null || echo SYSCTL_BLOCKED
ss -M 2>/dev/null | head -5 || echo NO_SS_M
grep -rn "MPTCP\|mptcp\|IPPROTO_TCP" --include=*.go . | head -20
```

- 记录内核版本、sysctl 状态、host 是否已有 MPTCP 代码。
- 判读：任一关键项不可用 → 记 `ENV-BLOCKED`，走契约交付。
- 产出物：`docs/evidence/08/env.md`。

### Phase 2 — 契约与能力位

- 在 `engine` 增加 `CapMPTCP`；未实现 `unsupported`。
- 定义观测字段：是否 MPTCP、协商结果、子流数量（若可得）、失败原因。
- 明确“不支持 ≠ 未协商 ≠ 单路径”，四态映射写清。
- 新增契约测试：host 不支持 → `unsupported`；不把普通 TCP 报成 MPTCP。
- 产出物：契约 + 测试。

### Phase 3 — 双路径环境搭建（需 root）

```bash
sudo ip netns add mp-a && sudo ip netns add mp-b
sudo ip link add veth1 type veth peer name veth1b
sudo ip link add veth2 type veth peer name veth2b
sudo ip link set veth1 netns mp-a && sudo ip link set veth1b netns mp-b
sudo ip link set veth2 netns mp-a && sudo ip link set veth2b netns mp-b
sudo ip netns exec mp-a ip link set veth1 up && sudo ip netns exec mp-a ip link set veth2 up
sudo ip netns exec mp-b ip link set veth1b up && sudo ip netns exec mp-b ip link set veth2b up
sudo ip netns del mp-a && sudo ip netns del mp-b   # 验证清理
```

- 搭建两条路径并验证可用；提供 cleanup 并验证无残留。
- 产出物：`docs/evidence/08/topology.md`。

### Phase 4 — 探测实现与验证

```bash
go test -count=1 -tags mptcp -v ./testing/mptcp/...
go test -count=1 ./...      # 默认套件不受影响
```

- 实现探测：host 设置 MPTCP 选项 → 建立连接 → 读取是否协商为 MPTCP。
- 验证：`ss -M` 可见 MPTCP 连接；`tcpdump` 可见 MPTCP 选项；关闭其中一条路径时子流行为可解释。
- 测试加 build tag `mptcp`。
- 判读：协商结果与观测一致；不支持时 `unsupported`。
- 产出物：实现 + 测试 + `docs/evidence/08/run.txt`。

### Phase 5 — 文档与收尾

- 更新 ROADMAP §2 第 8 行：写明平台/host 前置、已验证到什么程度、调度与聚合仍未实现。
- 更新 MEASUREMENT-ENGINE.md、TEST-STRATEGY、README deferred 表述。
- 若未做真实验证，ROADMAP 必须保留“未在真实 MPTCP 环境验证”。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 平台与 host 能力结论明确 | 补探测 |
| Phase 2→3 | 契约测试通过、不把 TCP 当 MPTCP | 回退契约 |
| Phase 3→4 | 双路径可用且可清理 | 记 ENV-BLOCKED，保留契约 |
| Phase 4→5 | 带 tag 测试全绿、默认套件不受影响 | 回退探测接入 |
| Phase 5→收尾 | 文档如实区分验证程度 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/08/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：定位真实路径；不存在则停机。
2. `ENV-BLOCKED`（内核不支持、sysctl 不可写、host 不暴露、无双路径）：降级为契约 + `unsupported` + 文档，禁止用普通 TCP 冒充。
3. `DEP-BLOCKED`：不引入新依赖。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分并回退。
5. `SCOPE-EXPAND`：想加调度器/聚合时停机确认。
6. `DOC-CONFLICT`：以代码与实测为准。

禁止：伪造 MPTCP 协商结果、隐藏平台限制、把模拟当真实双路径验证。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/08/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，校验后 `mv`。
- netns/sysctl 是**机器级状态**：本项与 02、12 不得同时在同一台机器上跑；owner 文件中声明占用的 netns 名称与 sysctl 改动。

## 9. do-not-do 清单

- 禁止 `git push`、改远端；禁止动 `archive` 分支。
- 禁止把普通 TCP 连接报告为 MPTCP。
- 禁止在不支持的平台上假装支持（必须 `unsupported`）。
- 禁止在本项实现 MPTCP 调度器或聚合。
- 禁止让默认 `go test ./...` 依赖 MPTCP、root 或 netns。
- 禁止遗留 netns、veth 或被改动的 sysctl（收尾必须还原）。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
go test -count=1 -tags mptcp -v ./testing/mptcp/...
sysctl net.mptcp.enabled && ss -M | head -5
ip netns list          # 期望无本项残留
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/08/`，偏差台账收口；**还原 sysctl 与清理 netns**。
2. 文档更新：ROADMAP §2 第 8 行、MEASUREMENT-ENGINE.md、TEST-STRATEGY、README。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明是否在真实 MPTCP 环境验证。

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