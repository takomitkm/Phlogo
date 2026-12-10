# 12 ICMP 与路径 MTU 发现（ICMP / path-MTU discovery）

> 执行计划，不是实现报告；除标注「README 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 12 |
| 标题 | ICMP 与路径 MTU 发现 |
| 来源 | **用户 2026-12-11 确认立项** + README.md「Status and scope」依据（ROADMAP.md §2 表原无对应行，需补行） |
| 记载状态 | **已立项**（用户 2026-12-11 裁决）。README 原文将 ICMP / path-MTU 能力列为 explicitly deferred；执行时必须在 ROADMAP §2 补上对应行（建议行文见 1.1 节） |
| 优先级建议 | 中（对真实可用性影响大，但依赖权限与环境） |
| 依赖 | 无；与 02/08 争用 root/netns，波次上错开 |

## 1. 所需设备与环境

本项对**权限与网络环境**敏感：无 raw socket 权限时 ICMP 不可用，必须如实返回 `unsupported`。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机；真实验证需要一个能产生“MTU 瓶颈”的路径 | 必需 / 可选（真实验证） |
| 操作系统 | Linux（推荐）；Windows 11 可跑但 raw socket 受限；WSL2 可用 | 必需 |
| 权限 | ICMP 原始套接字需 root 或 `CAP_NET_RAW`；普通用户应走 UDP 探测降级路径 | 必需（ICMP）/ 可选（UDP 探测） |
| 拓扑 | netns + veth + `tc` 限 MTU（或 `ip link set mtu`）构造 PMTU 瓶颈；或真实链路（如隧道/VPN） | 必需（验证） |
| 工具 | `iproute2`（`ip`、`ss`）、`ping`（`-M do -s`）、`tcpdump`（看 ICMP Fragmentation Needed） | 必需（验证） |
| Go 工具链 | go1.26.x | 必需 |
| Go 依赖 | ICMP 可能需 `golang.org/x/net/icmp`（**引入前做许可审查**，登记 `docs/THIRD_PARTY.md`） | 可选（按方案） |
| 网络与代理 | **代理/TUN 会改变 MTU 与 ICMP 行为，必须记录**；真实验证需可控路径 | 必需（验证） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要 | — |

**能否离线完成**：netns 构造的 PMTU 验证可离线（依赖拉取后）。

**可替代方案**：无 raw socket 权限时，仅交付 **UDP 填充探测（RFC 8899 式 DPLPMTUD）**，ICMP 能力返回 `unsupported`，不得假装支持。

## 1.1 立项指令与嵌入式约束（2026-12-11 用户裁决）

### 立项指令（必须执行，不是建议）

**本项已正式立项**（用户 2026-12-11 确认 + README 依据）。原文件中「状态为推断」的表述**作废**，状态改为 **已立项**。

执行 agent **必须**完成以下两处仓库文档修改（只改文档，不自动推送）：

1. 在 `docs/implementation/ROADMAP.md` 的 **§2 未完项（DEFER）列表中新增一行**，建议行文：
   `| ICMP / path-MTU discovery | 无 ICMP 探测与 PMTU 发现；可嵌入部分为 RFC 8899 式 UDP 填充探测 | 当产品需要 PMTU 感知或路径 MTU 诊断时启动；ICMP 原始套接字部分需特权，嵌入式定位下 deferred |`
2. 同步更新 `README.md` 中与 ICMP / PMTU 相关的描述，使其与 ROADMAP 一致。

### 嵌入式约束与宿主兼容性

**定位**：PhlogoGnosis 作为 Go 代码被 mihomo / sing-box 等宿主**直接 import 使用**，不是独立部署的服务或守护进程。

- **被哪些宿主 import**：mihomo、sing-box 等 Go 项目；对外只暴露 Go 包接口 + `context`，不得是 HTTP / IPC / 守护进程形态。
- **本项必须拆成两部分**：
  - **可嵌入部分（做）**：RFC 8899 风格的 **UDP 填充 PMTU 探测**，普通 UDP 套接字、无特权、无 root、无内核参数，作为库能力交付。
  - **需特权部分（deferred）**：ICMP 原始套接字 / `CAP_NET_RAW` / ping 权限。嵌入式定位下**不得要求宿主特权**；无权限时必须返回 `unsupported`，不得降级伪造结果。
- **依赖冲突**：若需 `golang.org/x/net/icmp`，必须先确认宿主依赖版本兼容；否则只实现 UDP 填充探测部分。
- **对宿主连接管理的影响**：不得接管宿主连接；PMTU 结果只作为**观测/建议**提供给宿主，拨号与 MSS/分片策略由宿主决定。

## 2. 目标与验收标准

1. **立项（已完成裁决，无需再问）**：按 1.1 节指令在 ROADMAP §2 补上对应行，并同步 README 描述；该步骤不得跳过。
2. 能力位明确：ICMP 能力（建议 `CapICMP`）与 PMTU 探测能力分开；无权限时 ICMP 返回 `unsupported`。
3. PMTU 探测实现采用 **RFC 8899 式的 UDP 填充探测**（不依赖 ICMP 也能工作），并能给出可判定的 PMTU 估计值或明确的 `unknown`。
4. 若 ICMP 可用：能正确解析 `Fragmentation Needed`（含下一跳 MTU）并用于探测。
5. 四态语义正确：被过滤/无响应 → `unknown`（不是 `failed` 也不是 `measured`）；无权限 → `unsupported`。
6. 探测受 `security/guard.go` 约束，受 `measurement/budget.go` 预算约束。
7. 默认 `go test ./...` 不需要 root、ICMP 或网络。

## 3. 前置条件与依赖

- **立项确认**（否则本项只交付“裁决 + ROADMAP 补行建议”）。
- Phase 0 基线全绿。
- 已只读确认 `measurement/` 的探测宏与四态映射、`security/guard.go`、`measurement/budget.go`。
- 已完成候选依赖许可审查。

## 4. 现状与涉及文件

README「Status and scope」把 ICMP / path-MTU 相关能力列为 explicitly deferred；ROADMAP §2 的 DEFER 表中原本没有对应行。**用户已于 2026-12-11 正式立项**，因此执行时第一步就是补文档行（见 1.1）。

- `measurement/`（含 `netmacro/`）——探测实现与四态。
- `security/guard.go`、`security/guard_test.go`——目标策略。
- `measurement/budget.go`——预算与超时。
- `engine/contract.go`——能力位。
- `domain/observation.go`——观测与 provenance。
- `docs/implementation/ROADMAP.md` §2（**需补行**）、`README.md`、`docs/architecture/MEASUREMENT-ENGINE.md`、`docs/implementation/TEST-STRATEGY.md`、`docs/THIRD_PARTY.md`——文档更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/12
git switch -c plan/12-icmp-path-mtu
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/12/phase0-baseline.txt`。

### Phase 1 — 立项与文档对齐（必须先做）

```bash
grep -n "ICMP\|MTU\|mtu" README.md docs/implementation/ROADMAP.md | head -30
grep -rn "icmp\|ICMP\|mtu" --include=*.go . | head -20
```

- 确认 README 的 deferred 表述与 ROADMAP §2 的差异；确认代码中确实没有相关实现。
- **停机点**：需人确认是否立项并补 ROADMAP 行。未确认 → 交付“裁决 + 建议补行内容”，本项到此结束。
- 产出物：`docs/evidence/12/scope-confirm.md`。

### Phase 2 — 环境与权限探测

```bash
id -u
sudo -n true && echo SUDO_OK || echo SUDO_BLOCKED
sudo ip netns add pmtu-a && sudo ip netns del pmtu-a && echo NETNS_OK || echo NETNS_BLOCKED
ping -M do -s 1472 -c 1 127.0.0.1 2>&1 | head -3
```

- 记录 root/netns/ICMP 可用性；记录是否经代理/TUN。
- 判读：ICMP 不可用 → 记 `ENV-BLOCKED`，只做 UDP 探测并让 ICMP 返回 `unsupported`。
- 产出物：`docs/evidence/12/env.md`。

### Phase 3 — 契约与能力位

- 在 `engine` 增加 `CapICMP` 与 PMTU 探测能力位；未实现/无权限时 `unsupported`。
- 定义观测字段：PMTU 估计值、探测方式（UDP 填充 / ICMP）、是否被过滤、探测轮次。
- 明确语义：无响应/被过滤 → `unknown`；无权限 → `unsupported`；确认更小 MTU → `measured`。
- 新增契约测试（含“无权限 → unsupported”）。
- 产出物：契约 + 测试。

### Phase 4 — PMTU 探测实现

```bash
go build ./... && go test -count=1 ./measurement/... ./security/...
```

- 实现 RFC 8899 式探测：逐步调整 UDP 负载大小并设置不分片（DF），根据丢包与 ICMP 反馈二分/递进收敛。
- 探测并发、次数与字节预算受 `measurement/budget.go` 约束；目标受 `security/guard.go` 约束。
- 超时与重试有上界；探测不得阻塞数据面。
- 判读：单测覆盖收敛、过滤、无权限、超时；`-race` 无竞争。
- 产出物：实现 + 单测。

### Phase 5 — 真实瓶颈验证（build tag）

```bash
sudo ip netns add pmtu-a && sudo ip netns add pmtu-b
sudo ip link add veth-a type veth peer name veth-b
sudo ip link set veth-a netns pmtu-a && sudo ip link set veth-b netns pmtu-b
sudo ip netns exec pmtu-a ip link set veth-a mtu 1280
sudo ip netns exec pmtu-a ip link set veth-a up && sudo ip netns exec pmtu-b ip link set veth-b up
sudo ip netns exec pmtu-a ping -M do -s 1472 -c 1 10.201.1.2 || true
sudo ip netns del pmtu-a && sudo ip netns del pmtu-b
go test -count=1 -tags pmtu -v ./testing/pmtu/...
go test -count=1 ./...     # 默认套件不受影响
```

- 在 netns 中构造 MTU 瓶颈，验证探测收敛到正确的 PMTU 估计。
- 若 ICMP 可用：验证 `Fragmentation Needed` 解析；不可用则验证纯 UDP 路径仍能收敛或明确 `unknown`。
- 断言：被过滤时为 `unknown`（不是 `failed`）；无权限时为 `unsupported`。
- 测试加 build tag `pmtu`，默认套件不需 root。
- 产出物：测试 + `docs/evidence/12/run.txt`。

### Phase 6 — 文档与收尾

- **补 ROADMAP §2 行**（已立项，必须执行）：写明来源、能力位、验证程度；并同步 README。
- 更新 README deferred 表述、MEASUREMENT-ENGINE.md、TEST-STRATEGY、`docs/THIRD_PARTY.md`（若引入依赖）。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 立项已确认并补 ROADMAP 行 | 未确认则本项结束（交付裁决） |
| Phase 2→3 | 权限与环境结论明确 | 补探测 |
| Phase 3→4 | 契约与四态语义测试通过 | 回退契约 |
| Phase 4→5 | 探测收敛与上界测试通过、`-race` 无竞争 | 回退实现 |
| Phase 5→6 | 带 tag 验证全绿、默认套件不受影响 | 记 ENV-BLOCKED |
| Phase 6→收尾 | 文档与实现一致、依赖已登记 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/12/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：定位真实路径；不存在则停机。
2. `ENV-BLOCKED`（无 raw socket、无 netns、代理干扰）：降级为 UDP 探测 + ICMP `unsupported`，报告写明验证程度。
3. `DEP-BLOCKED`：许可冲突则不引入依赖，改用标准库实现或降级。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分并回退。
5. `SCOPE-EXPAND`：停机确认。
6. `DOC-CONFLICT`：README 与 ROADMAP 不一致时，以代码与实测为准，收尾列出差异并由人决定。

禁止：把被过滤当成功、把无权限当支持、伪造 PMTU 值。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/12/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，校验后 `mv`。
- netns/MTU 是**机器级状态**：本项与子文件夹中的 02、08 不得同时在同一台机器上跑；owner 登记文件中声明占用的 netns 名称与改动的 MTU（登记不是排他锁，冲突按总则裁决规则处理）。

## 9. do-not-do 清单

- 禁止 `git push`、改远端；禁止动 `archive` 分支。
- 禁止在未获立项确认前就改 ROADMAP 表或写实现。
- 禁止把 ICMP 无权限/被过滤伪装成 `measured`。
- 禁止绕过 `security/guard.go` 探测受限地址。
- 禁止让默认 `go test ./...` 依赖 root、ICMP 或网络。
- 禁止让 PMTU 探测阻塞数据面或超出字节预算。
- 禁止遗留 netns/veth 或被改动的 MTU（收尾必须还原）。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
go test -count=1 -v ./measurement/... ./security/... ./engine/...
go test -count=1 -tags pmtu -v ./testing/pmtu/...
ip netns list && ip link | grep -i mtu     # 确认无本项残留改动
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/12/`，偏差台账收口；**还原 MTU 与清理 netns**。
2. 文档更新：ROADMAP §2（补行/更新）、README、MEASUREMENT-ENGINE.md、TEST-STRATEGY、`docs/THIRD_PARTY.md`。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明是否获得立项确认、ICMP 是否可用、PMTU 是否真实验证。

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

- 可嵌入部分（RFC 8899 式 UDP 填充 PMTU 探测）应尽量只用标准库（`net`、`net/netip`）。
- 需特权部分（ICMP raw socket）已 deferred；若未来重启，可能涉及 `golang.org/x/net/icmp` 类依赖，**引入前必须**：(a) 实测上游 LICENSE 原文；(b) 评估与宿主 `go.mod` 中 `golang.org/x/net` 版本的冲突；(c) 冲突不可解时改走接口注入或可选 build tag。
- 无权限必须返回 `unsupported`，不得降级伪造结果；本文件不预设任何依赖的许可证结论。
> **定稿声明**：本目录所有范围与取舍已于 2026-12-11 由用户拍板定稿，不再保留未决选项；具体决议与理由见主文件夹 `00-未完项清单与总则.md` §11。