> **已移入原因（2026-12-11 用户裁决：产品定位变更为「作为 Go 代码直接嵌入 mihomo / sing-box 等宿主使用」）**
>
> WASM 运行时与脚本沙箱属于重型隔离设施，会与宿主产生依赖与体积冲突；用户明确点名「根本没必要」；且触发条件（必须执行不可信脚本）在嵌入式定位下不成立。
> **是否仍可保留为仓库内部工具**：不建议；若未来确有不可信脚本需求，应在宿主侧解决，而非本库。
> **未来恢复条件**：定位不变但产品明确要求执行不可信脚本，且宿主不提供隔离能力时，再重开评估（届时优先考虑复用宿主设施）。
> 以下原计划内容完整保留，仅作参考；其中「唯一 owner / 单写者」类表述已被 00 总则的冲突裁决规则取代。

# 05 脚本沙箱与 WASM（Script sandbox / WASM）

> 执行计划，不是实现报告；除标注「ROADMAP 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 05 |
| 标题 | 脚本沙箱与 WASM |
| 来源 | ROADMAP.md §2 DEFER 表第 5 行；README「Status and scope」 |
| ROADMAP 记载状态 | 原文：`measurement/scriptmacro` 是受限算术 DSL，不是通用脚本沙箱；触发条件：产品必须执行不可信脚本 |
| 优先级建议 | 中（安全敏感，必须先定隔离模型再动手） |
| 依赖 | 无 |

## 1. 所需设备与环境

纯软件工作，不需要硬件；重点是**隔离与资源上界**，以及依赖的许可与 cgo 约束。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机即可 | 必需 |
| 操作系统 | Linux / Windows 11 / WSL2 均可 | 必需 |
| Go 工具链 | go1.26.x；`go test -race` 需 gcc | 必需 |
| WASM 运行时 | 候选 `github.com/tetratelabs/wazero`（纯 Go、无 cgo、便于交叉编译）；**引入前做许可审查**并登记 `docs/THIRD_PARTY.md` | 必需（若走 WASM） |
| 脚本语言 | 由沙箱方案决定（建议 WASM 目标，不引入 JS 引擎） | 可选 |
| 资源限制 | 内存上限、指令/时间上限、禁用网络与文件系统访问、禁用随机/时间非确定性 | 必需 |
| 权限 | 普通用户即可；**不要**依赖容器或 root 来实现隔离 | 必需 |
| 网络与代理 | 仅拉依赖需网络；沙箱内必须**无网络** | 必需（依赖拉取） |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 4 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要 | — |

**能否离线完成**：依赖拉取后可完全离线。

**可替代方案**：不引入 WASM 运行时时，交付“隔离模型文档 + 现有 DSL 的能力边界说明 + 明确不做通用沙箱”的裁决（这本身是合格交付）。

## 2. 目标与验收标准

1. 明确隔离模型：不可信脚本能做什么、不能做什么（无网络、无文件、无系统调用、无环境变量、无凭据）。
2. 资源上界可判定：内存上限、执行时间/指令上限、输出大小上限，超限必须**明确失败**而不是截断或挂起。
3. 沙箱执行是确定性的：同样输入同样输出（时间/随机需注入或禁用）。
4. 沙箱失败不影响宿主：panic、超时、OOM 都不能拖垮测量或数据面。
5. 现有 `measurement/scriptmacro` 的行为与测试**不回归**；新沙箱是新包（建议 `measurement/scriptwasm`），不覆盖旧 DSL。
6. 能力位：新增（建议 `CapScriptSandbox`），未实现时 `ErrCapabilityUnsupported`。
7. 测试覆盖：正常执行、超时、内存超限、尝试访问网络/文件被拒、恶意构造输入（fuzz）。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `measurement/scriptmacro` 的 DSL 能力与边界。
- 已确认 `measurement/budget.go` 的预算模型与 `domain/observation.go` 的四态。
- 已完成候选运行时许可审查。

## 4. 现状与涉及文件

ROADMAP 记载：`measurement/scriptmacro` 是受限算术 DSL，不是通用脚本沙箱；只有当产品必须执行不可信脚本时才需要通用沙箱。README 同样列为 deferred。

- `measurement/scriptmacro/`——现有 DSL，**不得被覆盖或弱化**。
- `measurement/`（宏注册、预算、四态映射）——新沙箱的接入点。
- `engine/contract.go`——能力位。
- `domain/observation.go`——观测与 provenance。
- `security/guard.go`、`security/guard_test.go`——安全约束参考。
- `docs/architecture/SECURITY.md`、`docs/architecture/MEASUREMENT-ENGINE.md`、`docs/implementation/TEST-STRATEGY.md`、`docs/THIRD_PARTY.md`——文档更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/05
git switch -c plan/05-script-sandbox-wasm
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/05/phase0-baseline.txt`。

### Phase 1 — 需求与隔离模型裁决

```bash
ls measurement/scriptmacro && grep -rn "func \|type " measurement/scriptmacro/*.go | head -60
```

- 明确“不可信脚本”的来源与信任级别；谁提供脚本、如何分发、如何审计。
- 写清隔离模型文档：允许的输入/输出、禁用的能力（网络、文件、系统调用、环境变量、时钟、随机）、资源上界。
- 决策：WASM 运行时 / 不做（保留 DSL）。若触发条件（必须执行不可信脚本）不成立，**本项到此结束**，交付裁决文档并保持 deferred。
- 判读：有明确 go/no-go；no-go 也要写清下次触发条件。
- 产出物：`docs/evidence/05/decision.md`、必要时 `docs/architecture/SCRIPT-SANDBOX.md`。

### Phase 2 — 契约与能力位

- 在 `engine` 增加 `CapScriptSandbox`；未实现返回 `ErrCapabilityUnsupported`。
- 定义沙箱接口：输入（脚本/模块 + 参数）、输出（结构化结果 + 诊断）、上界（内存/时间/输出大小）。
- 定义失败类别：超时、内存超限、非法指令、能力越权、输出超限；每类映射到四态（多为 `failed`，能力缺失为 `unsupported`）。
- 新增契约测试。
- 判读：契约测试通过；既有断言不变。
- 产出物：契约 + 测试。

### Phase 3 — 实现沙箱

```bash
go build ./...
go test -count=1 ./measurement/...
```

- 新包 `measurement/scriptwasm`：加载模块 → 注入受限 host 函数（仅必要最小集）→ 施加内存/时间上界 → 收集输出。
- **禁止**向沙箱暴露网络、文件系统、环境变量、进程、时钟（除非注入固定值）、随机源。
- 超时用 context + 运行时中断机制；内存上限用运行时配置，超限必须返回明确错误。
- 宿主侧 recover：任何 panic 转成 `failed` 并记录，绝不影响测量与数据面。
- 输出大小上限 + 结构化校验，拒绝超大或畸形输出。
- 判读：单测覆盖各失败类别；`-race` 无竞争。
- 产出物：实现 + 单测。

### Phase 4 — 安全测试与 fuzz

```bash
go test -count=1 -v ./measurement/scriptwasm/...
go test -run '^$' -fuzz=FuzzSandbox -fuzztime=30s ./measurement/scriptwasm
```

- 越权测试：脚本尝试访问网络/文件/环境变量/时钟 → 必须被拒绝且不产生副作用。
- 上界测试：死循环 → 超时失败；大量分配 → 内存超限失败；超大输出 → 被拒。
- 恶意输入 fuzz：畸形模块/参数不导致宿主崩溃或泄漏。
- 回归测试：`measurement/scriptmacro` 全部测试保持通过。
- 判读：全部通过；无 goroutine/内存泄漏（`-race` 与重复运行验证）。
- 产出物：测试 + `docs/evidence/05/security-run.txt`。

### Phase 5 — 接入与文档

- 决定沙箱是否接入现有测量流程（默认**不**自动启用，需显式配置）。
- 更新 ROADMAP §2 第 5 行、README deferred 表述、TEST-STRATEGY、SECURITY.md、MEASUREMENT-ENGINE、`docs/THIRD_PARTY.md`。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 隔离模型成文且 go/no-go 明确 | no-go 则本项结束（合格交付） |
| Phase 2→3 | 契约与失败类别可测 | 回退契约 |
| Phase 3→4 | 上界与越权拒绝全部生效 | 回退实现 |
| Phase 4→5 | 安全测试与 fuzz 通过、DSL 不回归 | 禁用沙箱接入 |
| Phase 5→收尾 | 文档与实现一致、依赖已登记 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/05/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：用 `git ls-files | grep -i`、`grep -rn` 定位；不存在则停机。
2. `ENV-BLOCKED`（运行时不可用/不支持平台）：降级为契约 + 文档，报告写明未实现沙箱。
3. `DEP-BLOCKED`（许可冲突或需要 cgo）：换方案或 no-go，禁止绕过审查。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分并回退。
5. `SCOPE-EXPAND`：停机确认。
6. `DOC-CONFLICT`：以代码为准，收尾列出差异。

禁止：弱化隔离换性能、伪造越权被拒的测试、隐藏资源上界缺失。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/05/backup/<原路径>`，回退用 `cp`。
- 新文件先写 `<name>.tmp`，校验后 `mv`。
- 与 03 同属“会改 go.mod”的项，需与共享文件 owner 协调，避免并发改依赖。

## 9. do-not-do 清单

- 禁止 `git push`、改远端；禁止动 `archive` 分支。
- 禁止向沙箱暴露网络、文件系统、环境变量、进程、凭据。
- 禁止用“截断输出”代替“超限失败”。
- 禁止让沙箱 panic/超时影响测量或数据面。
- 禁止覆盖或弱化 `measurement/scriptmacro` 的既有行为。
- 禁止未做许可审查引入运行时依赖。
- 禁止把 DSL 描述成“沙箱”，也禁止把沙箱未实现写成已支持。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -count=1 -v ./measurement/... ./measurement/scriptmacro/... ./measurement/scriptwasm/...
go test -run '^$' -fuzz=FuzzSandbox -fuzztime=30s ./measurement/scriptwasm
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/05/`，偏差台账收口。
2. 文档更新：ROADMAP §2 第 5 行、README、TEST-STRATEGY、SECURITY.md、MEASUREMENT-ENGINE、`docs/THIRD_PARTY.md`。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须写明隔离模型与实际可执行范围。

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

- 若未来重启，候选 WASM 运行时（如 wazero、wasmtime-go 等）属于**重型依赖**，必须先做许可证与体积审查，并评估与宿主的依赖冲突。
- **不得凭印象填写许可证结论**：必须打开上游 LICENSE 原文确认，并核对全部间接依赖。
- 许可证不明确或与宿主冲突不可解时：不引入，改为复用宿主设施或保持 deferred。
> **定稿声明**：本目录所有范围与取舍已于 2026-12-11 由用户拍板定稿，不再保留未决选项；具体决议与理由见主文件夹 `00-未完项清单与总则.md` §11。