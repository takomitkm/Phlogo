> **已移入原因（2026-12-11 用户裁决：产品定位变更为「作为 Go 代码直接嵌入 mihomo / sing-box 等宿主使用」）**
>
> netns / tc / netem 属于**特权测试环境**（需 root），嵌入式库不得把特权环境作为产品能力，也不得要求宿主具备该能力。
> **是否仍可保留为仓库内部工具**：可以，且建议保留——作为仓库内部测试工具（build tag `netem` 隔离，默认 `go test ./...` 不需要 root），不构成产品能力、不写入产品文档。
> **未来恢复条件**：仅当产品本身需要交付网络损伤能力（极不可能）时再评估。
> 以下原计划内容完整保留，仅作参考；其中「唯一 owner / 单写者」类表述已被 00 总则的冲突裁决规则取代。

# 02 自动化 netem 场景（Automated netem scenarios）

> 本文件是**执行计划**，不是实现报告。除明确标注「ROADMAP 原文」的引用外，不含“已实现/已执行”的结论。以执行中的可复核证据为准；不符按第 7 节记录，不得隐藏差异。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 02 |
| 标题 | 自动化 netem 场景 |
| 来源 | ROADMAP.md §2 DEFER 表第 2 行；TEST-STRATEGY.md §4「Runtime evidence and netem」 |
| ROADMAP 记载状态 | 原文：运行环境是 WSL2 非 root、无 `tc`，不存在内核级 impairment 脚本；触发条件：CI runner 有 root 与 `tc`（或等价 impairment 工具） |
| 优先级建议 | 中高（直接提升决策层可信度；触发条件在 CI 上容易满足） |
| 依赖 | 无；与 08/12 争用 root/netns，波次上错开 |

## 1. 所需设备与环境

本项的核心是**能否在内核层制造损伤**（丢包、延迟、抖动、重复、限速），不需要真实硬件。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 一台能跑 Linux netns 的机器；云主机或本机 Linux 均可 | 必需 |
| 操作系统 | Linux 内核带 `sch_netem` 模块（主流发行版均有）；WSL2 可跑 netns，但**非 root 无 `tc` 权限**，需 `sudo` | 必需 |
| 权限 | root 或 `CAP_NET_ADMIN`（`tc qdisc add`、netns 创建） | 必需（真实场景） |
| 工具 | `iproute2`（`ip`、`tc`）、`ping`/`curl`（验证）、可选 `iperf3` | 必需 / 可选 |
| 拓扑 | `netns` + `veth` 对 + 简单 NAT 或纯路由；不需要真实网卡 | 必需 |
| Go 工具链 | go1.26.x；`go test -race` 需 gcc | 必需 |
| 真实代理/节点 | 不需要；用 `phlogognosis-demo -local` 或 loopback 目标即可 | 可选 |
| 网络与代理 | 仅拉依赖需网络；netns 场景完全离线 | 必需（仅依赖拉取） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要 | — |
| CI | 自托管 runner 或带 root 的容器（GitHub Actions `ubuntu-latest` 默认可 `sudo`） | 可选（按需加 job） |

**能否离线完成**：netns 场景可离线；CI job 需要能装 `iproute2` 的镜像。

**无 root 时的可替代方案（降级，不是冒充）**：只交付「场景定义 + 断言契约 + 单元测试」，并明确记 `ENV-BLOCKED`，不把模拟结果写成内核级验证。

## 2. 目标与验收标准

1. 存在可复用的场景脚本/Go harness：能在 netns 中一键造出指定损伤并**可重复、可清理**。
2. 覆盖至少四类场景：① 稳态无损；② 固定丢包率；③ 延迟 + 抖动；④ 带宽限速；⑤ 突发丢包/相关性（correlated loss）。
3. 每个场景都有**可判定断言**：例如“X% 丢包下路径状态为 `failed`/`degraded`，且切换后新路径恢复 `measured`”。
4. 场景默认不进入 `go test ./...`：用 build tag（如 `netem`）隔离；默认套件无需 root、无需 `tc`。
5. 清理可靠：任何场景结束后无残留 qdisc、netns、veth（提供 `cleanup` 并在 `t.Cleanup` 中调用）。
6. CI：新增可选 job（不进默认 required checks，除非人批准），失败时能定位到场景名与断言。
7. 不改 `scoring` 的 `ewma-v1` golden（`0.967722`）与 `TestEWMAProfileDoesNotAffectRanking`。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `docs/implementation/TEST-STRATEGY.md` §4 的原文描述与既有证据类别。
- 已确认 `measurement/` 的探测宏与四态映射（`measured`/`failed`/`unknown`/`unsupported`）。
- 已确认 `selection/decision.go` 的切换与 hysteresis 行为，以及 `Scheduler.now` 注入时钟方式（场景测试要确定性）。
- 确认 CI 是否有 root（决定 Phase 5 是否落地）。

## 4. 现状与涉及文件

ROADMAP 记载：运行环境为 WSL2 非 root、无 `tc`，不存在内核级 impairment 脚本；计划是把场景脚本与断言留到 CI 有 root 时启用。TEST-STRATEGY §4 已描述 runtime evidence 的定位。

- `docs/implementation/TEST-STRATEGY.md` §4、§5——测试分层与本次要补的类别。
- `measurement/`（含 `budget.go`、`netmacro/`）——探测与字节预算。
- `selection/decision.go`、`selection/policy.go`、`selection/decision_test.go`——决策与切换断言。
- `scoring/`——golden，**不可改期望值**。
- `scheduler/`——注入时钟与并发边界，场景测试依赖它保证确定性。
- `cmd/phlogognosis-demo`、`cmd/phlogognosis-e2e`——场景驱动的入口。
- `.github/workflows/go-verify.yml`、`.github/workflows/e2e-build.yml`——CI 落点。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
mkdir -p docs/evidence/02
git switch -c plan/02-netem-scenarios
```

- 判读：工作区干净、测试全绿（4 个 `[no test files]` 属正常）；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/02/phase0-baseline.txt`。

### Phase 1 — 环境探测与可行性裁决

**目的**：先确认能不能做内核级损伤，再决定交付形态。

```bash
id -u
which tc ip iperf3 || true
sudo -n true && echo SUDO_OK || echo SUDO_BLOCKED
uname -r
sudo ip netns add phlogo-probe && sudo ip netns del phlogo-probe && echo NETNS_OK || echo NETNS_BLOCKED
sudo tc qdisc add dev lo root netem delay 10ms && sudo tc qdisc del dev lo root && echo TC_OK || echo TC_BLOCKED
```

- 逐条记录结果到 `docs/evidence/02/env.md`（含内核版本、是否有 `sch_netem`、sudo 是否免密）。
- 判读：四项全 OK → 进入真实场景；任一 BLOCKED → 记 `ENV-BLOCKED`，走降级交付（Phase 2 仍要做，Phase 3/4 标记未验证）。
- 产出物：`docs/evidence/02/env.md`、裁决结论。

### Phase 2 — 场景定义与断言契约（不依赖 root）

**目的**：把“要验证什么”固定下来，这部分无论环境如何都要做。

- 新建 `testing/netem/scenarios.go`（或 `tests/netem`），以数据定义场景：`name`、`impairment`（loss/latency/jitter/duplicate/rate）、`duration`、`expected`（期望的路径状态、切换次数上界、字节预算上界）。
- 为每个场景写清**可判定断言**，例如：
  - `steady`：无损伤 → 路径保持 `measured`，切换次数 = 0。
  - `loss-10`：10% 丢包 → 路径降级为 `degraded`/`failed`，且 `unknown` 不得当成功。
  - `loss-30`：30% 丢包 → 触发切换，切换后新路径恢复 `measured`。
  - `delay-jitter`：延迟+抖动 → 评分变化方向可解释，不产生探测风暴。
  - `rate-limit`：限速 → 字节预算与窗口重置行为符合 `measurement/budget.go`。
  - `correlated-loss`：突发丢包 → hysteresis 抑制抖动，切换次数有上界。
- 用注入时钟（`DecisionConfig.Now` / `Scheduler.now`）保证断言确定性，不依赖真实时间。
- 判读：场景表可被评审，每个 `expected` 都能写成断言；无“看起来变差了”这类不可判定描述。
- 产出物：场景定义 + 契约文档 `docs/evidence/02/scenarios.md`。

### Phase 3 — netns/tc harness（需 root）

**目的**：把场景真正施加到内核，并保证可清理。

```bash
sudo ip netns add phlogo-a && sudo ip netns add phlogo-b
sudo ip link add veth-a type veth peer name veth-b
sudo ip link set veth-a netns phlogo-a && sudo ip link set veth-b netns phlogo-b
sudo ip netns exec phlogo-a ip addr add 10.200.1.1/24 dev veth-a
sudo ip netns exec phlogo-b ip addr add 10.200.1.2/24 dev veth-b
sudo ip netns exec phlogo-a ip link set veth-a up
sudo ip netns exec phlogo-b ip link set veth-b up
sudo ip netns exec phlogo-a tc qdisc add dev veth-a root netem loss 10%
sudo ip netns exec phlogo-a ping -c 3 10.200.1.2
sudo ip netns exec phlogo-a tc qdisc del dev veth-a root
sudo ip netns del phlogo-a && sudo ip netns del phlogo-b
```

- 封装成脚本或 Go helper，提供 `setup` / `apply(impairment)` / `cleanup`；`t.Cleanup` 必须调用 cleanup。
- 验证清理：脚本结束后 `ip netns list` 与 `tc qdisc show` 无残留。
- 判读：`ping` 在施加丢包后出现丢包、撤销后恢复；清理后无残留。
- 产出物：harness + 清理验证日志 `docs/evidence/02/harness.md`。

### Phase 4 — 场景测试（build tag 隔离）

**目的**：把断言跑起来，且不影响默认套件。

```bash
sudo -E go test -count=1 -tags netem -v ./testing/netem/...
go test -count=1 ./...          # 必须仍然不需要 root
```

- 所有 netem 测试加 `//go:build netem`，默认 `go test ./...` 不编译、不需要 root。
- 每个场景一个 `TestNetem<Name>`，失败信息要带场景名、施加的 impairment、实际观测。
- 断言必须覆盖四态：不得把 `unknown` 当成功；不得把 `unsupported` 当 `measured`。
- 判读：带 tag 全绿；不带 tag 的默认套件结果与基线完全一致。
- 产出物：测试 + 运行输出 `docs/evidence/02/phase4-run.txt`。

### Phase 5 — CI 接入（需人批准）

**目的**：让场景在有 root 的环境里自动跑。

- 新增 `.github/workflows/netem.yml`（或扩展现有 workflow）：安装 `iproute2`，以 `sudo -E go test -count=1 -tags netem ./testing/netem/...` 运行。
- 明确标注该 job 是否为 required（**需人决定**，默认不设为 required，避免阻塞普通 PR）。
- 上传 `docs/evidence/02/` 产物作为 artifact。
- 判读：workflow 在 runner 上跑通或明确失败原因；不改动现有 required checks 的行为。
- 产出物：workflow 文件 + 一次运行记录。

### Phase 6 — 文档与收尾

- 更新 ROADMAP §2 第 2 行：写明已实现哪些场景、是否在真实内核环境验证、CI 状态。
- 更新 TEST-STRATEGY §4：新增 netem 类别、build tag、运行命令与前置条件（root/`tc`）。
- 若 Phase 1 为 ENV-BLOCKED，ROADMAP 必须写明“未在内核级环境验证”。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿、工作区干净 | 停机报告 |
| Phase 1→2 | 环境探测有结论（OK 或 BLOCKED 明确） | 补探测，不猜 |
| Phase 2→3 | 场景表与断言全部可判定 | 回到 Phase 2 补断言 |
| Phase 3→4 | harness 可施加损伤且清理无残留 | 修 harness；清理失败则禁用该场景 |
| Phase 4→5 | 带 tag 测试全绿且默认套件不受影响 | 回退测试接入 |
| Phase 5→6 | CI job 跑通或明确未接入原因 | 只保留本地运行说明 |
| Phase 6→收尾 | 文档如实区分“内核级验证 / 仅契约” | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/02/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：用 `git ls-files | grep -i`、`grep -rn` 定位真实路径；确实不存在则停机，禁止凭空创建。
2. `ENV-BLOCKED`（无 root、无 `tc`、无 netns）：降级为“场景定义 + 断言 + 单测”，报告写明未做内核级验证，禁止用 mock 冒充。
3. `DEP-BLOCKED`：不引入新依赖或走许可审查。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分基线已有失败与本阶段回归，回归则回退本阶段。
5. `SCOPE-EXPAND`：需改范围外文件时停机确认。
6. `DOC-CONFLICT`：以代码/实测为准，收尾报告列出差异。

禁止：伪造测试通过、隐藏失败、把模拟当内核级验证、改 golden 让测试变绿。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/02/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，`gofmt -l` 与 `go build` 通过后 `mv`。
- netns/qdisc 是**机器级状态**：本项与 08/12 不得同时在同一台机器上跑（波次错开），并在 owner 文件里声明占用的 netns 名称。

## 9. do-not-do 清单

- 禁止 `git push`、改远端、force push；禁止动 `archive` 分支。
- 禁止让默认 `go test ./...` 依赖 root、`tc` 或 netns。
- 禁止在无 root 时用模拟结果冒充内核级 impairment 验证。
- 禁止改 `scoring` 的 `ewma-v1` golden（`0.967722`）或 `TestEWMAProfileDoesNotAffectRanking`。
- 禁止把 `unknown` 当成功；禁止为了让断言通过而放松四态语义。
- 禁止留下残留 netns/veth/qdisc。
- 禁止顺手重构既有测试或改文档口径。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...                              # 无需 root，必须全绿
go test -race -count=1 ./...
sudo -E go test -count=1 -tags netem -v ./testing/netem/...
ip netns list && tc qdisc show                     # 期望无本项残留
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/02/`，偏差台账收口。
2. 文档更新：ROADMAP §2 第 2 行、TEST-STRATEGY §4、README（如涉及）。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：`git add -A && git commit -m "test(02): <说明>"`，本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明是否做过内核级验证。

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