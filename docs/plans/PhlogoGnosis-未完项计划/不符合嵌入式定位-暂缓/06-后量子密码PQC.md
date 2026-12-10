> **已移入原因（2026-12-11 用户裁决：产品定位变更为「作为 Go 代码直接嵌入 mihomo / sing-box 等宿主使用」）**
>
> PQC 属于 host / transport 层：宿主负责 TLS / 握手与算法协商，本库不得引入密码学依赖、不得处理密钥。嵌入式定位下该归属更加明确。
> **是否仍可保留为仓库内部工具**：可保留本文件作为「归属裁决」参考，但不建议实现任何 PQC 代码。
> **未来恢复条件**：宿主暴露可用的 PQC 能力且产品要求本库感知“是否 PQC”时，重开评估（仅能力位与观测字段，不含实现）。
> 以下原计划内容完整保留，仅作参考；其中「唯一 owner / 单写者」类表述已被 00 总则的冲突裁决规则取代。

# 06 后量子密码 PQC（Post-quantum cryptography）

> 执行计划，不是实现报告；除标注「ROADMAP 原文」的引用外不含“已实现/已执行”结论。以执行中的可复核证据为准，不符按第 7 节记录。
> 仓库：https://github.com/takomitkm/PhlogoGnosis （只读参考，禁止推送）

| 项 | 内容 |
|---|---|
| 编号 | 06 |
| 标题 | 后量子密码 PQC |
| 来源 | ROADMAP.md §2 DEFER 表第 6 行 |
| ROADMAP 记载状态 | 原文：Core 不实现传输密码学，无 PQC 握手或实现；触发条件：引擎需要 PQC 握手或产品强制；**明确指出这属于 transport/host 层** |
| 优先级建议 | 低（最可能的合格交付是“归属裁决 + 文档”，而非实现） |
| 依赖 | 无 |

## 1. 所需设备与环境

本项**大概率不需要任何新环境**：主要工作是确认 PQC 属于 host/transport 层并写清边界。若真要评估实现可行性，才需要下列环境。

| 类别 | 具体要求 | 级别 |
|---|---|---|
| 机器 | 开发机即可 | 必需 |
| 操作系统 | 任意（Linux / Windows 11 / WSL2） | 必需 |
| Go 工具链 | go1.26.x（评估 Go 标准库/crypto 与 `crypto/tls` 的现状） | 必需 |
| PQC 库 | 仅在评估可行性时需要（如 Go 的 ML-KEM/Kyber 相关实现、liboqs 绑定）；**引入前必须做许可审查** | 可选（评估用，不进 Core） |
| 代理引擎 | Mihomo / sing-box / Xray（它们是否支持 PQC 取决于上游） | 可选（归属裁决依据） |
| 权限 | 普通用户即可 | 必需 |
| 网络与代理 | 仅查资料与拉依赖需网络 | 可选 |
| 磁盘/内存 | 磁盘 < 1 GB；内存 ≥ 2 GB | 必需 |
| GPU | 不需要 | — |
| 账号/密钥 | 不需要；任何测试密钥**不得入库** | — |

**能否离线完成**：裁决与文档可离线；可行性实验需拉依赖。

**可替代方案（推荐）**：只交付“归属裁决 + 边界文档 + 保持 deferred”，并在 ROADMAP 写明下次触发条件。

## 2. 目标与验收标准

1. 有一份明确裁决：PQC 属于 transport/host 层，Core **不得**实现传输密码学（ROADMAP 原文倾向）。
2. 文档写清边界：Core 观察/选择什么、host 负责什么、两者接口在哪里。
3. 若产品强制 PQC：明确它在哪一层落地（host 拨号器/代理引擎/TLS 栈），Core 只通过能力位感知“该路径是否启用 PQC”。
4. 能力位方案：新增（建议 `CapPQC`）仅表示“host 报告该路径使用了 PQC”，未实现时 `unsupported`。
5. **禁止**在 Core 引入密码学依赖或密钥处理。
6. 若做了可行性实验：结论可复现（记录库、版本、实验方式），且实验代码不进 Core（可放 `docs/evidence/06/` 或独立 scratch 分支，**不推送**）。

## 3. 前置条件与依赖

- Phase 0 基线全绿。
- 已只读确认 `engine/contract.go` 的能力位机制。
- 已确认 Core 与 host 的边界描述（`docs/architecture/` 相关文档）。
- 已确认代理引擎是否声明 PQC 支持（查其文档，不猜）。

## 4. 现状与涉及文件

ROADMAP 记载：Core 不实现传输密码学，没有 PQC 握手或实现；并明确这属于 transport/host 层，只有当引擎需要 PQC 握手或产品强制时才启动。

- `engine/contract.go`——能力位与 `ErrCapabilityUnsupported`。
- `adapters/`（mihomo / xray / generic / standalone）——host 边界所在。
- `docs/architecture/SECURITY.md`、`docs/architecture/PATH-MODEL.md`——边界描述与更新对象。
- `docs/implementation/ROADMAP.md` §2 第 6 行、`README.md`、`docs/THIRD_PARTY.md`——收尾更新对象。

## 5. 分阶段执行步骤

### Phase 0 — 只读基线与保护

```bash
git rev-parse --abbrev-ref HEAD && git rev-parse HEAD
git status --porcelain=v1 && git remote -v
go version && gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
mkdir -p docs/evidence/06
git switch -c plan/06-pqc
```

- 判读：工作区干净、测试全绿；意外改动即停机报告，禁止 `git checkout/restore/reset/clean`。
- 产出物：`docs/evidence/06/phase0-baseline.txt`。

### Phase 1 — 归属裁决（核心阶段）

```bash
grep -rn "tls\|crypto\|cipher\|quic" --include=*.go . | grep -v _test.go | head -40
ls docs/architecture
```

- 核对 Core 是否已有任何密码学相关代码（应当没有或极少）。
- 核对 host/transport 层的实际边界：谁建立连接、谁做 TLS、谁选算法。
- 写裁决文档：PQC 应落在哪一层、Core 需要感知什么（仅“是否 PQC + 协商结果”）。
- 判读：裁决有依据（引用代码与文档），不是猜测。
- 产出物：`docs/evidence/06/decision.md`。

### Phase 2 — 需求确认

- 确认触发条件是否成立：产品是否真的强制 PQC？引擎是否需要 PQC 握手元数据？
- 不成立 → 本项交付到此结束：保留 deferred，写清下次触发条件与需要 host 提供什么。
- 成立 → 继续 Phase 3。
- 产出物：需求确认记录。

### Phase 3 — 能力位与观测字段（若 go）

- 在 `engine` 增加 `CapPQC`（仅表示 host 报告能力），未实现 `ErrCapabilityUnsupported`。
- 定义观测字段：是否启用 PQC、算法套件、握手是否成功、协商回退情况；**不含任何密钥或凭据**。
- 新增契约测试：能力缺失 → `unsupported`；不泄露密钥。
- 判读：契约测试通过；Core 无密码学依赖（`go list -deps ./... | grep -i crypto` 变化可解释）。
- 产出物：契约 + 测试。

### Phase 4 — 可行性实验（可选，不进 Core）

- 在 scratch 目录评估候选库（版本、许可、性能开销、是否需要 cgo）。
- 实验代码**不**放进 Core，**不**推送；只保留结论与复现步骤。
- 判读：有可复现结论；明确“不建议/建议”及其理由。
- 产出物：`docs/evidence/06/feasibility.md`。

### Phase 5 — 文档与收尾

- 更新 ROADMAP §2 第 6 行：写明裁决结论、是否实现能力位、仍 deferred 的部分。
- 更新 `docs/architecture/SECURITY.md` 的边界描述；如引入依赖则更新 `docs/THIRD_PARTY.md`（实验依赖不进仓库则不需登记）。
- 产出物：文档更新 + 最终报告。

## 6. 闸门与回退分支

| 阶段 | 闸门 | 回退 |
|---|---|---|
| Phase 0→1 | 基线全绿 | 停机报告 |
| Phase 1→2 | 归属裁决有代码/文档依据 | 补证据 |
| Phase 2→3 | 触发条件确实成立 | 不成立则本项结束（合格交付） |
| Phase 3→4 | 契约测试通过且 Core 无密码学依赖 | 回退能力位 |
| Phase 4→5 | 实验结论可复现 | 只保留裁决 |
| Phase 5→收尾 | 文档与实现一致 | 如实报告 |

## 7. 偏差处理（以执行中实际为准）

台账：`docs/evidence/06/deviations.md`。预设分支：

1. `PATH-DIFF` / `MISSING-MODULE`：定位真实路径；不存在则停机。
2. `ENV-BLOCKED`：无法实验 → 只交付裁决与文档。
3. `DEP-BLOCKED`：许可冲突 → 不引入，记台账。
4. `PRE-EXISTING-FAILURE` / `REGRESSION`：区分并回退。
5. `SCOPE-EXPAND`：停机确认。
6. `DOC-CONFLICT`：以代码为准，收尾列出差异。

禁止：为“看起来有进展”而在 Core 引入密码学；伪造实验结论；把 host 能力说成 Core 实现。

## 8. 并行与文件安全

- `docs/evidence/<编号>/owner.md` 仅作**登记**（谁在动哪个文件），**不是排他锁**；允许多个 agent 触碰同一文件，但必须走「先读最新 → 备份 → 临时文件 → 原子替换 → 冲突检测」：写入前比对 mtime / 哈希，文件自上次读取后已变化就**重新读取并合并**，禁止静默覆盖；检测到冲突即停止并上报主控。
- 共享文件（`go.mod`/`go.sum`、`engine/contract.go`、ROADMAP、README、TEST-STRATEGY、CI workflow、`docs/THIRD_PARTY.md`）**不设唯一 owner**：允许多个 agent 并发触碰；条目冲突时按 **「代码第一，计划取并集」** 裁决（见 `00-未完项清单与总则.md` 冲突裁决规则），不得丢弃任何一方要求。
- 写前 `git status --porcelain=v1 -- <path>`；备份到 `docs/evidence/06/backup/<原路径>`，回退用 `cp`。
- 实验代码放 `docs/evidence/06/scratch/`（或临时目录），**不**提交到 Core 包路径。

## 9. do-not-do 清单

- 禁止在 Core 引入密码学库、密钥生成或密钥存储。
- 禁止把 host/transport 层的 PQC 能力描述成 Core 实现。
- 禁止把测试密钥、证书私钥写入仓库。
- 禁止未做许可审查引入依赖；禁止 `git push`、改远端、动 `archive` 分支。
- 禁止在触发条件不成立时强行实现。
- 禁止改既有 golden 或断言让测试变绿。

## 10. 测试与验证命令

```bash
gofmt -l . && go vet ./... && go build ./...
go test -count=1 ./... && go test -race -count=1 ./...
go test -count=1 -v ./engine/...
go list -deps ./... | grep -i -E 'crypto|tls' || true   # 确认无新增密码学依赖
```

## 11. 完成后的收尾

1. 证据归档 `docs/evidence/06/`，偏差台账收口。
2. 文档更新：ROADMAP §2 第 6 行、SECURITY.md、README（如涉及）、`docs/THIRD_PARTY.md`（若引入依赖）。
3. ROADMAP 勾选方式：不加勾选符号，写明进展 + 证据路径。
4. 提交建议：本地提交，**不推送**。
5. 最终报告按 `00-未完项清单与总则.md` 第 10 节模板；必须明确“是否实现了任何 PQC”（很可能为否）。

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