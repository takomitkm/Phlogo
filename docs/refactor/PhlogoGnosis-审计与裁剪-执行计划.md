# PhlogoGnosis 仓库审计与裁剪执行计划（Task 2）

> 本文档是**执行计划**，不是审计结果。文中不含任何已执行结论。执行 agent 必须按 Phase 0 → Phase 6 机械推进，产出物一律写入仓库 `docs/refactor/`。
>
> 命名约定（执行时必须遵守）：项目/仓库名一律写作 **PhlogoGnosis**。仓库内真实存在的路径、crate 名、文件名、环境变量名（如 `crates/checker-miaospeed`、`apps/worker/src/check_job.rs`、`docs/rebuild/`、`PHLOGO_PAYLOAD_KEY`）以及历史提交信息属于代码事实，一律保持原样，禁止改写。
>
> 远端地址约定：**不要假设任何 URL**。旧地址 `https://github.com/takomitkm/Phlogo` 在 GitHub 上可能已通过更名重定向到新仓库，但**不得据此假定**。agent 必须先用 `git remote -v` 读取实际 remote，以实测输出为准。

---

## 0. 任务目标与边界

### 0.1 目标

把当前 PhlogoGnosis（`openpaily/paily-core` 的 Rust 重构 fork）从一个 **节点收集、测速、评分和订阅分发服务**，裁剪成适合后续改造为

**Universal Network Path Measurement and Optimization Backend**

的**精简代码底座**。

本阶段重点：

- 找出旧产品功能与新产品目标之间的边界。
- 识别真正可复用的底层实现。
- 移除不再需要的旧产品功能。
- 拆除过度绑定旧架构的依赖。
- 保留有价值的测试、工具、协议实现和安全能力。
- 形成适合后续重新设计的精简 workspace。

### 0.2 分支策略（本任务的前提）

- **当前 main 分支冻结为 `archive`**：保留全部现有历史与旧产品代码，作为**只读基线**。
- **新建 main 分支**：所有裁剪改动**只在新的 main 上进行**。
- **顺序闸门**：必须在**确认远端 `archive` 分支已存在**之后，才允许在新的 main 上动第一刀。
- **archive 保护**：`archive` 视为只读基线，后续**不得**向其提交、**不得** force push、**不得**删除、**不得**重命名。需要对照旧实现时，只用只读方式比对：
  - `git show archive:<path>`
  - `git diff main...archive`
  - `git log --oneline archive -- <path>`
- 本任务**不修改远端仓库的默认分支设置**，也不通过任何 API 改仓库设置；这类操作由用户自行在托管平台完成，agent 只在报告中提示。

### 0.3 明确不做（do-not-do）

执行 agent 触碰以下任何一条即视为越界，必须停止并回报：

1. **不实现** Path Selector。
2. **不实现** 新的 Measurement Engine。
3. **不实现** 宿主适配体系（Host Adapter 体系）。
4. **不**把 `Node` 结构整体改名为 `Path` / `Candidate` / `Hop`（不改名、不重构语义）。
5. **不**自动删除、迁移或改写任何用户数据库（PostgreSQL 实例、数据目录、备份）。
6. **不** `git push --force`，**不** `git push --force-with-lease`，**不** 改写历史（rebase/squash/amend 已推送提交）。
7. **不**向 `archive` 分支提交任何内容，**不** force push archive，**不**删除 archive，**不**重命名 archive。
8. **不**覆盖、丢弃或 `git checkout --` 掉用户未提交改动；工作区不干净时必须先 stash 或提交到 archive。
9. **不**删除旧文档、审计证据、重构记录；不适用内容只做**归档 + 标注**。
10. **不**向仓库提交 issue / PR，**不**创建 release，**不**发布 crate，不打 tag。
11. **不**在审计（Phase 1–3）完成前删除任何代码。
12. **不**为了「看起来轻量」把多个模块塞进单个大文件。
13. **不**留下无法编译的空 crate，也不留无意义的兼容层（shim / re-export 空壳）。
14. **不**把 XChaCha20-Poly1305 描述为 ML-KEM、ML-DSA 等后量子公钥算法。
15. **不**自行猜测或臆造新的远端 URL；remote 仍指向旧名时，**先向用户确认新地址**再执行 `git remote set-url`。
16. **不**修改远端仓库设置（默认分支、仓库名、可见性、分支保护规则）。
17. **不**照抄本计划或用户初步建议中的裁剪方向作为最终裁决；最终裁决必须来自源码审计。

---

## 1. 全局规则

### 1.1 证据规则

- 每一条裁决（KEEP / REMOVE / …）必须能回指到**具体文件路径 + 行号**，或**具体命令输出片段**（贴命令与关键行）。格式：`path/to/file.rs:120-148` 或 `cmd: cargo tree -p scoring -i sqlx → 3 edges`。
- 禁止以 crate 名称、目录名称、README 描述作为唯一依据。
- 无法取得证据的项必须标为 **INVESTIGATE**，并写清：缺什么证据 / 用哪条命令或哪次人工确认去补 / 补不到的兜底处理（默认按「暂不动」处理）。
- 任何数字（crate 数量、依赖条数、测试数量）必须附产生它的命令。

### 1.2 分类体系

所有 crate、模块、主要数据结构必须归入下列之一：

| 分类 | 意义 |
|---|---|
| KEEP | 基本不需要修改，继续保留 |
| KEEP AND DECOUPLE | 有价值，但需要解除旧产品耦合 |
| EXTRACT | 有价值，拆成独立组件或模块 |
| OPTIONAL ADAPTER | 不应进入默认核心，但可保留为可选适配 |
| REMOVE | 明确不属于新产品 |
| DEFER | 未来可能有用，现在不需要 |
| INVESTIGATE | 证据不足，不能直接决定 |

每个对象必须给出：**依赖关系 / 代码路径 / 使用场景 / 测试覆盖 / 对未来目标的帮助 / 删除成本与风险**。

### 1.3 文件锁与并行约束

- **同一时间只有一个 agent 写同一个文件。** 任何文件写入前先在执行日志里声明「我正在写 X」，写完声明释放。
- **删除批次与文档更新不得放在同一个 commit**：代码删除批次单独提交，文档（`docs/refactor/*`）单独提交。
- 审计阶段（Phase 1–3）**只读**：允许 `git status` / `cargo metadata` / `cargo tree` / `rg` / 读文件；**禁止**写代码、删代码、改 `Cargo.toml`。
- 若需要并行：仅允许「不同 crate 的只读审计」并行；写操作一律串行。

### 1.4 Git 安全规则

- 开工第一步查工作区；**禁止**覆盖用户未提交改动。
- 分支纪律见 §0.2：**旧 main → `archive`（只读基线）→ 新 main（唯一工作分支）**。工作区干净才可执行 `main → archive` 重命名并新建 main。
- 全程保留原始历史与贡献者信息：不删 `.mailmap` / `AUTHORS` / `CONTRIBUTORS` / `LICENSE` / `NOTICE`，不改动 `git config user.*`，不重写 commit author，不改写既有提交信息。
- 每个批次一个 commit，commit message 前缀固定：`trim(batch-N): …` / `docs(refactor): …` / `chore(ci): …` / `chore(remote): …`。
- 远端操作只允许：推送 `archive`、推送新 `main`、读取远端分支列表。**禁止**任何 force push、禁止删除远端分支、禁止改远端仓库设置。

### 1.5 测试与构建命令口径

- 每一批删除后必须跑：`cargo metadata --no-deps`、`cargo check --workspace`、`cargo test --workspace`（外部依赖测试无法运行时逐条列出原因）。
- 阶段收尾必须跑：`cargo clippy --workspace --all-targets -- -D warnings`。
- 任何失败都**不得**用「先跳过」绕过；要么修，要么在报告里明确列为遗留问题并给出原因。

---

## 2. Phase 0：前置检查、分支冻结与远端核对

**输入**：本地仓库 checkout（本阶段含写操作，但仅限分支与 remote，不改任何源码）。

**动作分四步，顺序不可调换**：状态确认 → 冻结 main 为 archive 并确认远端存在 → 从 archive 新建 main 并设 upstream → 核对 remote 地址（更名后）。

### 2.1 Step 0.1：只读状态确认

```bash
# 用途：确认当前分支。判读：若不是 main，说明用户可能在其它分支工作，禁止切换，先回报。
git branch --show-current

# 用途：确认 HEAD，作为 archive 基线提交。判读：记录完整 SHA。
git rev-parse HEAD

# 用途：确认 HEAD 提交信息与作者（保护历史/贡献者信息）。
git log -1 --stat

# 用途：确认工作区与暂存区是否干净。判读：有任何输出即视为「有未提交改动」。
git status --porcelain=v1 -uall

# 用途：确认是否存在未跟踪文件（避免后续误删用户草稿）。
git status --porcelain=v1 --untracked-files=all | grep '^??' || echo "no untracked"

# 用途：读取实际 remote 地址（唯一权威来源，禁止凭文档或记忆推断）。
git remote -v

# 用途：列出本地分支与上游关系，判断是否有用户工作分支需要保护。
git branch -vv

# 用途：查看本地近期提交。
git log --oneline --decorate -20

# 用途：只读列出远端分支，确认远端 main / archive 现状。
git ls-remote --heads origin
```

**若工作区不干净**（`git status --porcelain` 有输出）：**立即停止所有分支操作**，二选一并由用户确认后执行：

```bash
# 方案 A：暂存（后续必须 pop 或 drop 并记录）
git stash push -u -m "pre-archive-freeze-<yyyymmdd>"
git stash list

# 方案 B：提交到 archive（保留用户改动进只读基线，需用户明确同意）
#   先切到 main，再：
#   git add -A && git commit -m "chore(archive): preserve user work before freeze"
```

**禁止**：`git checkout -- .`、`git restore .`、`git reset --hard`、`git clean -fd` 来「弄干净」工作区。

### 2.2 Step 0.2：冻结 main → archive

前提：Step 0.1 已通过、当前分支为 `main`、工作区干净、已记录 HEAD SHA。

```bash
# 用途：确认仍在 main 且工作区干净（执行前的最后一道检查）。
git branch --show-current && git status --porcelain

# 用途：把本地 main 重命名为 archive（保留全部历史，指向同一提交）。
git branch -m main archive

# 用途：确认本地分支现状。
git branch -vv

# 用途：把 archive 推到远端并设置 upstream。
git push -u origin archive

# 用途：确认远端 archive 已存在（顺序闸门，必须通过）。
git ls-remote --heads origin archive
# 判读：必须出现一行 refs/heads/archive 及其 SHA，且 SHA 等于 Step 0.1 记录的 HEAD（若不等，说明远端 main 领先，见下方回退）。
```

**注意**：本地重命名**不会**改变远端 `main`，远端 `main` 仍然存在。**不要**自行删除或重命名远端 `main`，也**不要**改仓库默认分支设置——这些属于仓库设置操作，交给用户。报告中需明确提示用户：远端 main 与默认分支设置需要用户在托管平台自行处理。

**回退分支**：

- `git push` 被拒绝（远端已有同名 `archive` 且内容不同）→ **不要 force**；停下回报，用 `git ls-remote --heads origin archive` 与 `git log --oneline archive -5` 对比后由用户决定。
- 远端 `main` 领先本地（`git ls-remote --heads origin main` 的 SHA ≠ 本地 HEAD）→ **停下回报**，禁止 force push 覆盖远端 main。
- 网络/鉴权失败 → 记录完整 stderr，停下回报；此时**不进入** Step 0.3（远端 archive 未确认存在，不得动第一刀）。

### 2.3 Step 0.3：从 archive 新建 main

前提：**远端 `archive` 已确认存在**（Step 0.2 闸门通过）。

```bash
# 用途：从 archive 当前提交创建并切换到新的 main（起点与 archive 完全一致）。
git switch -c main archive

# 用途：确认新 main 的起点 SHA 等于 archive。
git rev-parse main archive

# 用途：首次推送新 main 并设置 upstream。
git push -u origin main

# 用途：确认远端 main 指向新 main。
git ls-remote --heads origin main
# 判读：SHA 应等于本地 main 的 HEAD。若被拒绝（non-fast-forward，说明远端 main 有本地没有的提交）→ 停下回报，禁止 force。
```

**回退分支**：`git switch -c main archive` 失败（本地已存在 main）→ 说明 Step 0.2 未完成，回退重做；不得用 `git branch -f main` 强改。

### 2.4 Step 0.4：核对 remote 地址（仓库更名后）

```bash
# 用途：读取实际 remote（唯一权威来源）。
git remote -v

# 用途：验证 remote 可访问且可 fetch（只读）。
git fetch origin --prune

# 用途：再次确认远端分支状态。
git ls-remote --heads origin
```

判读与处理：

- 若 `origin` 已指向 `PhlogoGnosis` 命名的新地址 → 记录该地址，进入下一步。
- 若 `origin` 仍指向旧地址（含旧仓库名）→ **不要自行猜测新 URL**。先在执行日志中记录旧地址，向用户确认新地址，收到确认后再执行：

```bash
# 用途：更新 remote URL（<实测新地址> 必须是用户确认过的值，禁止推测）。
git remote set-url origin <用户确认的新地址>

# 用途：验证更新结果。
git remote -v

# 用途：验证新地址可访问（只读）。
git fetch origin --prune
```

- 若 `git fetch` 因重定向失败或鉴权失败 → 记录完整 stderr，停下回报；**不得**为了「让它能跑」而改成猜测的地址。

**产出物**：`docs/refactor/_evidence/phase0-git-state.md`，至少包含：

- 初始 branch、初始 HEAD SHA、工作区是否干净（贴 `git status --porcelain` 原文）。
- `git remote -v` 原文（更新前后各一份，若有更新）。
- 远端分支列表（`git ls-remote --heads origin` 原文）。
- `archive` 的最终指向提交 SHA、远端 archive 是否已确认存在。
- 新 `main` 的起点 SHA 与 upstream 设置结果。
- 未执行的步骤与原因（如有）。

**Gate（必须全部满足才进入 Phase 1）**：

- 已记录初始 branch / HEAD / 工作区状态 / remote 地址。
- 工作区在冻结时是干净的（或用户改动已 stash / 已提交到 archive，且有记录）。
- **远端 `archive` 分支已确认存在**（`git ls-remote --heads origin archive` 有输出且 SHA 匹配）。
- 新 `main` 已从 `archive` 创建，起点 SHA 一致，upstream 已设置。
- remote 地址已核对；若仍指向旧名，已取得用户确认并更新，或已停下回报。
- 全程没有 force push、没有删除分支、没有改远端仓库设置。

**失败回退**：任一闸门未过 → 停在 Phase 0，输出当前状态与缺失项，**不得**进入 Phase 1，也**不得**在 archive 上做任何改动。

---

## 3. Phase 1：盘点与依赖图

**输入**：Phase 0 的 git 状态与分支基线（工作在**新的 main** 上；本阶段只读）。

**动作**：读全仓库结构、workspace 成员、依赖、迁移、测试、CI、文档。

```bash
# 用途：确认当前在新的 main 上。
git branch --show-current

# 用途：导出 workspace 成员与每个 crate 的依赖（判读依赖图的唯一权威来源）。
cargo metadata --no-deps --format-version 1 > /tmp/meta.json

# 用途：列出 workspace 成员名与路径。
cargo metadata --no-deps --format-version 1 | jq -r '.packages[] | "\(.name)\t\(.manifest_path)"'

# 用途：自底向上看依赖树（先叶子后被依赖者）。
cargo tree --workspace --edges normal,build,dev --depth 3

# 用途：反查某 crate 被谁依赖（判断删除影响面）。
cargo tree --workspace -i <crate-name>

# 用途：找出 workspace 内部依赖边（判断裁剪顺序）。
cargo tree --workspace --prefix depth --no-dedupe | head -200

# 用途：列出根 workspace 清单与 members/排除项。
cat Cargo.toml

# 用途：列出所有 crate 清单。
ls -1 crates/ ; ls -1 apps/

# 用途：读 README 与产品描述。
cat README.md 2>/dev/null; ls -1 *.md

# 用途：盘点数据库迁移。
ls -1 migrations/ 2>/dev/null; find . -name '*.sql' -not -path './target/*' | head -100

# 用途：盘点测试与基准。
find . -path ./target -prune -o -type d -name tests -print
find . -path ./target -prune -o -type f -name '*_test.rs' -print
ls -1 benches/ 2>/dev/null

# 用途：盘点 CI。
ls -1 .github/workflows/ 2>/dev/null && for f in .github/workflows/*; do echo "== $f"; cat "$f"; done

# 用途：盘点 Docker / 部署文件。
ls -1 Dockerfile* docker-compose* *.yml *.yaml 2>/dev/null
find . -maxdepth 3 -name 'Dockerfile*' -o -maxdepth 3 -name 'docker-compose*' | head -50

# 用途：盘点 docs/rebuild/ 及架构记录。
ls -1R docs/ 2>/dev/null | head -200

# 用途：盘点 web/ 管理前端。
ls -1 web/ 2>/dev/null && cat web/package.json 2>/dev/null

# 用途：看 feature flags（判断哪些能力已可选化）。
rg -n '^\[features\]' -A 20 --glob 'Cargo.toml'
```

**产出物**：

- `docs/refactor/CURRENT-ARCHITECTURE.md`（骨架见 §10.1）
- `docs/refactor/CODE-INVENTORY.md`（骨架见 §10.2）
- `docs/refactor/DEPENDENCY-GRAPH.md`（骨架见 §10.3）
- `docs/refactor/_evidence/phase1-metadata.json`（`cargo metadata` 原始输出）

**Gate**：三份文档均已落盘；`cargo metadata --no-deps` 成功；已给出 crate 总数与内部依赖边列表；已明确列出「迁移文件清单」「CI workflow 清单」「Docker/部署清单」「docs/rebuild/ 清单」。

**失败回退**：`cargo metadata` 失败（依赖解析错误 / 缺 lockfile）→ 记录完整 stderr，**不修改** `Cargo.toml`；先跑 `cargo metadata --offline` 判断是否网络问题；仍失败则标为 BLOCKER 回报，等待用户。

---

## 4. Phase 2：六专题审计

**输入**：Phase 1 的清单与依赖图。

**动作**：逐专题只读审计，每条结论必须带路径 + 行号或命令输出。需要对照旧实现时用只读方式：`git show archive:<path>`、`git diff main...archive`。

### 4.1 专题 A：MiaoSpeed Checker

重点文件：

```
crates/checker-miaospeed/
apps/worker/src/check_job.rs
```

必须核对的既有接口事实（以当前代码为准，若已变更则记录差异）：

- `SubmitRequest` 含 `run_id`、`checker_tag`、`vendor`、`presets`、`nodes`
- `CheckResult` 含 Initial latency、Deep average latency、Jitter、Speed、Region、Streaming、Metadata

必答 7 问（写入 `TRIM-DECISIONS.md` 的专题 A 小节，逐问编号作答）：

1. 哪些结果字段是**通用测量数据**？
2. 哪些只是 **MiaoSpeed 专有协议字段**？
3. WebSocket 适配器是否能够**独立存在**（不依赖 worker / Apalis / 数据库）？
4. 是否值得把 Checker 抽象为**通用 Measurement Backend**？
5. 测试执行位置是否必须从**远程测活服务器**迁移到**用户端**？
6. 现有协议适配是否可以保留为**可选 Adapter**？
7. 有没有可以直接保留的**测试、协议序列化或归一化逻辑**？

审计命令：

```bash
# 用途：定位 SubmitRequest / CheckResult 定义与字段。
rg -n 'struct SubmitRequest' -A 40 crates/checker-miaospeed apps/worker
rg -n 'struct CheckResult' -A 60 crates/checker-miaospeed apps/worker

# 用途：找出 checker-miaospeed 的对外依赖（判断能否独立）。
cargo tree -p checker-miaospeed --depth 2
cargo tree --workspace -i checker-miaospeed

# 用途：找出 checker 内部是否直接依赖 sqlx / apalis / axum（独立性判据）。
rg -n 'sqlx|apalis|axum' crates/checker-miaospeed/src

# 用途：定位 WebSocket 传输层实现与序列化（可复用性判据）。
rg -n 'tokio_tungstenite|WebSocket|ws://|wss://|serde_json::(to|from)_' crates/checker-miaospeed/src

# 用途：看归一化/解析逻辑是否与协议字段耦合。
rg -n 'initial_latency|deep|jitter|speed|region|streaming|metadata' crates/checker-miaospeed/src

# 用途：看测试覆盖。
find crates/checker-miaospeed -name '*.rs' | xargs rg -n '#\[cfg\(test\)\]|#\[test\]|#\[tokio::test\]'

# 用途：看 worker 中 check_job 如何驱动 checker（判断执行位置迁移成本）。
rg -n 'checker|SubmitRequest|CheckResult' apps/worker/src/check_job.rs
```

裁决提示（**仅供参考，不得直接采信**）：不要把 MiaoSpeed 本身删得过于草率，也不要因为已有它就把未来架构绑定到它。

### 4.2 专题 B：Scoring

重点文件：`crates/scoring/`

必须核对的既有事实：存在 `ewma-v1`，主要基于 latency、jitter/stability、speed。

必答 6 问：

1. 现有算法是否有**可复用价值**？
2. 是否与 `Node`、UUID、SQLx、PostgreSQL **强耦合**？
3. 是否应把**纯算法部分**提取为无数据库依赖的核心？
4. EWMA 是否只适合**历史质量统计**、不适合**实时路径选择**？
5. 是否存在**评分算法错误**或**对未知指标处理不当**（如除零、缺字段、NaN、权重为 0）？
6. 是否值得保留现有**评分版本与测试作为 baseline**？

审计命令：

```bash
# 用途：列出 scoring 全部源文件。
find crates/scoring -name '*.rs' | sort

# 用途：找 ewma-v1 定义与版本常量。
rg -n 'ewma|ewma-v1|EWMA' crates/scoring

# 用途：判断与数据库/Node/UUID 的耦合（关键判据）。
rg -n 'sqlx|FromRow|QueryAs|postgres|Uuid|uuid' crates/scoring/src
cargo tree -p scoring --depth 2

# 用途：定位纯算法函数与持久化函数的边界（EXTRACT 候选）。
rg -n 'fn ' crates/scoring/src | head -80

# 用途：检查未知指标/边界处理（算法正确性判据）。
rg -n 'unwrap\(\)|expect\(|/ 0|as f64|NaN|is_nan|Option<|default' crates/scoring/src

# 用途：看测试与基准。
rg -n '#\[test\]|#\[cfg\(test\)\]' crates/scoring
ls -1 crates/scoring/benches 2>/dev/null
```

裁决提示：不要简单地把现有 Node Score 改名为 Path Score。未来路径选择可能需要先做**硬约束过滤**，再按业务策略比较不同指标。

### 4.3 专题 C：Node Domain

重点文件：`crates/domain/`、`crates/vproxy-adapter/`

必须核对的既有事实：`NormalizedNode` 含 `protocol`、`server`、`port`、`credentials`、`transport`、`tls`、`network_options`、`source_context`、`raw_config_reference`、`identity_hash`。

必答问题：

- 当前节点模型是否仍有**复用价值**？
- 哪些字段只是**旧订阅产品**需要？
- 哪些可以作为**某一种 Host Adapter 的专属数据**？
- 是否应**移出核心领域层**？
- 是否需要保留旧**节点解析器**作为独立插件或兼容工具？

审计命令：

```bash
# 用途：定位 NormalizedNode 及全部字段定义。
rg -n 'struct NormalizedNode' -A 80 crates/domain

# 用途：定位领域层所有类型。
rg -n '^\s*(pub )?(struct|enum|trait) ' crates/domain/src

# 用途：判断 domain 是否被旧产品模块依赖（删除影响面）。
cargo tree --workspace -i domain

# 用途：看 vproxy-adapter 解析哪些协议、输出什么。
rg -n 'fn parse|match .*protocol|"vmess"|"vless"|"trojan"|"ss"|"hysteria"|"tuic"' crates/vproxy-adapter/src
find crates/vproxy-adapter -name '*.rs' | sort

# 用途：检查 domain 是否反向依赖 adapter / database / registry（分层污染）。
rg -n 'use (crate|sqlx|apalis|axum|registry|distribution|fetch)' crates/domain/src

# 用途：找出 source_context / raw_config_reference / identity_hash 的使用点（判断是否只服务订阅产品）。
rg -n 'source_context|raw_config_reference|identity_hash' --glob '!target' .

# 用途：看解析器测试覆盖。
rg -n '#\[test\]|#\[cfg\(test\)\]' crates/vproxy-adapter crates/domain
```

裁决提示：本阶段**不要**未经论证就把 `Node` 整体改成 `Path`。

### 4.4 专题 D：payload-crypto 与「后量子」能力

重点文件：`crates/payload-crypto/`

必须核对的既有事实：

- 使用 XChaCha20-Poly1305。
- 随机 nonce。
- 环境变量 `PHLOGO_PAYLOAD_KEY`。
- 节点 ID 作为 AAD。
- 对数据库中保存的节点原始配置加密。

**红线**：不得把 XChaCha20-Poly1305 描述为 ML-KEM、ML-DSA 等后量子公钥算法。它是对称 AEAD。

必答问题：

- 当前代码中**是否还有其他 PQC 实现**？
- 是否存在**后量子密钥协商、KEM、签名**或相关依赖？
- 这一能力究竟属于**哪一个安全边界**（静态存储加密 vs 传输 vs 密钥协商）？
- 新产品**是否还需要保存节点凭据**？
- 若不保存凭据，是否还有**保留该模块的意义**？
- 是否应拆成**独立的安全存储组件**，而非优选引擎的一部分？

审计命令：

```bash
# 用途：列出全部源文件。
find crates/payload-crypto -name '*.rs' | sort

# 用途：确认 AEAD 算法与 nonce 生成方式。
rg -n 'XChaCha20|chacha20poly1305|aead|nonce|Aad|aad' crates/payload-crypto/src

# 用途：确认密钥来源与 AAD 绑定。
rg -n 'PHLOGO_PAYLOAD_KEY|env::var|from_env' crates/payload-crypto/src

# 用途：全仓搜 PQC / KEM / 签名相关依赖与实现（判读：若无命中即为「无 PQC 实现」）。
rg -ni 'ml-kem|mlkem|kyber|ml-dsa|mldsa|dilithium|sphincs|falcon|ntru|classic-mceliece|pqcrypto|oqs|liboqs|hybrid.*kem|key.?encapsulation' --glob '!target' .

# 用途：在依赖清单里确认是否引入 PQC crate。
rg -ni 'pqcrypto|kyber|dilithium|oqs|sphincs|ntru' --glob 'Cargo.toml' --glob 'Cargo.lock' .

# 用途：确认该模块被谁使用（是否只服务节点凭据存储）。
cargo tree --workspace -i payload-crypto
rg -n 'payload_crypto|payload-crypto' --glob '!target' --glob '!Cargo.lock' .

# 用途：看测试覆盖与密钥缺失时的行为。
rg -n '#\[test\]|#\[cfg\(test\)\]|unwrap\(\)|expect\(' crates/payload-crypto/src
```

裁决提示：不要因为它被称作「后量子加密」就默认保留，也不要未经检查就删除。

### 4.5 专题 E：PostgreSQL / Apalis / Axum / SQLx

必答问题：

- 通用优选引擎**是否需要数据库**？
- 测量历史**是否需要持久化**？
- 是否**只需要本地轻量存储**？
- 是否需要**独立的本地 Daemon**？
- 是否有必要**保留 Apalis**？
- 是否有必要**保留原有 API 服务**？
- 是否应把引擎核心变成**纯 Rust library**？

审计命令：

```bash
# 用途：统计各 crate 对 sqlx / apalis / axum 的依赖边。
for c in $(cargo metadata --no-deps --format-version 1 | jq -r '.packages[].name'); do echo "== $c"; cargo tree -p "$c" --depth 1 2>/dev/null | rg 'sqlx|apalis|axum' || echo '  (none)'; done

# 用途：定位数据库访问代码分布（判断剥离成本）。
rg -ln 'sqlx::|PgPool|FromRow|query_as|migrate!' --glob '!target' .

# 用途：定位 Apalis 任务定义与 worker 入口。
rg -n 'apalis|Job|Monitor|Worker|schedule|Scheduler' apps/worker/src | head -80
find apps/worker/src -name '*.rs' | sort

# 用途：定位 Axum 路由与管理 API 表面。
rg -n 'Router::new|\.route\(|axum::' apps/curse/src | head -120
find apps/curse/src -name '*.rs' | sort

# 用途：确认数据库迁移内容与规模。
ls -1 migrations/ 2>/dev/null | head -50

# 用途：看是否有本地轻量存储可选方案已在依赖中（sqlite / sled / redb）。
rg -n 'sqlite|sled|redb|rocksdb|rusqlite' --glob 'Cargo.toml' --glob 'Cargo.lock' .
```

裁决提示：不要因为旧项目使用 PostgreSQL 就让新引擎也必须部署 PostgreSQL。

### 4.6 专题 F：Fetch / Subscription / Distribution / Admin UI

重点范围：

```
crates/fetch/
crates/vproxy-adapter/
crates/distribution/
crates/filter/
crates/registry/
apps/curse/
apps/worker/
web/
migrations/
```

必须识别**只服务以下旧产品功能**的代码：

- 订阅源抓取
- 节点导入和解析
- 节点去重与订阅来源关联
- Sponsor 管理
- 地区分组和配额
- 订阅模板
- Clash、sing-box、Base64 订阅导出
- 用户认证和管理面板
- 老产品管理接口

同时必须检查**是否存在可抽取的通用实现**（例如 SSRF 防护、HTTP 客户端策略、表达式解析器、脱敏、限流）。

审计命令：

```bash
# 用途：逐 crate 文件清单。
for d in fetch distribution filter registry vproxy-adapter; do echo "== crates/$d"; find "crates/$d" -name '*.rs' | sort; done

# 用途：定位订阅/来源/Sponsor/配额相关类型与函数。
rg -n 'sponsor|Sponsor|subscription|Subscription|profile|Profile|quota|Quota|region_group|template' --glob '!target' --glob '!Cargo.lock' -l .

# 用途：定位导出格式（判断是否只服务订阅分发）。
rg -n 'clash|sing-box|singbox|base64|Base64|yaml|subscribe' crates/distribution/src

# 用途：定位抓取与 SSRF 防护（判断可抽取的通用实现）。
rg -n 'ssrf|SSRF|is_private|loopback|169\.254|resolve|dns|reqwest|redirect' crates/fetch/src

# 用途：定位筛选表达式实现（判断是否可作通用过滤原语）。
find crates/filter -name '*.rs' | sort
rg -n 'fn parse|enum|Expr|evaluate|matches' crates/filter/src | head -60

# 用途：定位认证与授权（判断是否只服务老管理面板）。
rg -n 'jwt|JWT|auth|Auth|password|bcrypt|argon2|session|cookie|Bearer' apps/curse/src | head -80

# 用途：盘点 web/ 前端依赖与页面（判断删除范围）。
ls -1 web/ 2>/dev/null; cat web/package.json 2>/dev/null
rg -n 'routes|page' web/src 2>/dev/null | head -60

# 用途：找出旧产品关键词在文档/配置/CI 中的引用（清理清单）。
rg -ni 'subscription|sponsor|clash|sing-box|admin' --glob '!target' --glob '!Cargo.lock' -l . | head -60
```

**产出物**：`docs/refactor/_evidence/phase2-audit.md`，六专题逐问作答，每条带路径+行号或命令输出。

**Gate**：六专题的所有必答问题**全部有答案**（INVESTIGATE 也算答案，但必须写清缺什么证据、怎么补）；没有一条结论只靠 crate 名推断。

**失败回退**：某专题证据不足 → 标 INVESTIGATE，写入「缺失证据 / 补证命令 / 兜底处理」，**不得**据此删除代码。

---

## 5. Phase 3：分类裁决

**输入**：Phase 2 六专题审计笔记。

**动作**：对**每一个 crate、每一个模块、每一个主要数据结构**给出分类与依据，写入 `docs/refactor/TRIM-DECISIONS.md`。

必须覆盖的对象清单（至少）：

- apps：`apps/curse`、`apps/worker`
- crates：`api-contract`、`checker-miaospeed`、`config`、`database`、`domain`、`distribution`、`fetch`、`filter`、`lifecycle`、`observability`、`payload-crypto`、`registry`、`scoring`、`vproxy-adapter`
- 其它：`web/`、`migrations/`、CI workflows、Docker/部署文件、README 与 docs
- 主要数据结构：`NormalizedNode`、`SubmitRequest`、`CheckResult`、`ewma-v1` 及评分相关类型、订阅/来源/Sponsor 类型、数据库行模型

若实际仓库成员与上述不同，**以 `cargo metadata` 实测为准**，并在文档中记录差异。

裁决表列（`TRIM-DECISIONS.md` 必含）：

| 对象 | 分类 | 依据（路径:行号 / 命令输出） | 依赖关系 | 使用场景 | 测试覆盖 | 对未来目标的帮助 | 删除成本与风险 | 后续动作 |
|---|---|---|---|---|---|---|---|---|

**闸门 Gate**：

- 每一个对象都有分类，无遗漏。
- 每条 REMOVE / EXTRACT 都有可回指证据。
- 所有 INVESTIGATE 项都写了补证方式与兜底。
- 用户初步建议中与源码证据冲突之处，已在文档里**明确写出冲突点与以证据为准的结论**（不得照抄建议）。

**失败回退**：出现无法裁决的冲突（例如 A 专题认为保留、B 专题认为删除）→ 写入 `TRIM-DECISIONS.md` 的「冲突待决」小节，列出双方证据，**默认按保守处理（不删）**，并在最终报告里显式列出。

---

## 6. Phase 4：分批裁剪

> 本阶段所有提交**只在新的 main 上进行**。`archive` 分支不得有任何提交。

### 6.1 批次顺序规则

1. **自底向上**：按 `DEPENDENCY-GRAPH.md` 从**叶子（无 workspace 内部依赖）**开始，先删不被任何人依赖的 crate，再删被依赖者。
2. 每批只处理**一组语义相关**的对象（例如「订阅分发链路」一批），禁止一次性大删。
3. 每批 **≤ 1 个 crate 或 ≤ 1 组紧耦合模块**；单批 diff 过大（> ~1500 行）必须再拆。
4. 审计未完成（Phase 3 gate 未过）**禁止**进入本阶段。
5. 每批顺序固定为：改 workspace `members` → 删/改源码 → 删引用 → 跑验证 → 提交（提交到 main）。

### 6.2 每批的标准动作

```bash
# 0) 确认在新的 main 上，且工作区干净
git branch --show-current          # 判读：必须是 main
git status --porcelain             # 判读：必须为空

# 1) 建批次起点标记（回滚锚点）
git rev-parse HEAD > /tmp/batch-N-anchor.txt

# 2) 修改 workspace members / 依赖（按裁决）
#    编辑 Cargo.toml：移除被删 crate 的 members 项与依赖项

# 3) 删除源码（走工作区删除，保留历史）
git rm -r crates/<removed-crate>
#   或对「部分删除」的模块：逐文件 git rm

# 4) 清理引用
rg -n '<removed-crate>|<removed-module>' --glob '!target' .   # 判读：应无残留命中

# 5) 验证
cargo metadata --no-deps
cargo check --workspace
cargo test --workspace
#   判读：metadata 与 check 必须通过；test 失败必须修或明确列为外部依赖测试并写原因

# 6) 提交（删除批次单独提交，不含文档；提交在 main 上）
git add -A
git commit -m "trim(batch-N): <本批删除/解耦内容一句话>"
```

### 6.3 批次失败回滚

```bash
# 情况一：本批已开始改但验证失败，且尚未 commit
git restore --staged --worktree .        # 撤销本批全部改动
git clean -nd                            # 先 dry-run 看会删什么，确认后再 clean
git clean -fd                            # 仅在确认无用户未跟踪文件时执行

# 情况二：本批已 commit 但发现裁决错误
git revert --no-edit <batch-N-commit-sha>   # 追加反向提交，保留历史，不 reset

# 情况三：需要暂存手头半成品再处理别的批次
git stash push -u -m "trim-wip-batch-N"   # 用完必须 git stash pop

# 情况四：本批起点锚点丢失
git reset --hard "$(cat /tmp/batch-N-anchor.txt)"   # 仅在确认本批无未提交用户改动时使用

# 情况五：需要对照裁剪前的旧实现（只读，禁止改动 archive）
git show archive:<path>
git diff main...archive -- <path>
git log --oneline archive -- <path>
```

**禁止**：`git push --force`、`git reset --hard` 到已推送提交、`git filter-branch` / `git filter-repo`、删除 `.git` 内任何内容、**向 archive 提交或推送任何内容**、删除 archive 分支。

### 6.4 建议批次划分（按依赖图调整，顺序以实测为准）

| 批次 | 目标 | 典型对象 |
|---|---|---|
| B1 | 叶子旧产品 crate（无人依赖） | 如 `distribution`、`filter`（若为叶子） |
| B2 | 订阅抓取链路 | `fetch` 及其 SSRF 防护（若判定 EXTRACT 则先抽出再删原位） |
| B3 | 节点池/来源管理 | `registry`、Sponsor 相关 |
| B4 | 旧管理 API 与认证 | `apps/curse` 相关模块、`api-contract` 中旧契约 |
| B5 | worker 与任务队列 | `apps/worker`、Apalis 相关 |
| B6 | 数据库与迁移 | `database`、部分 `migrations/` |
| B7 | 核心解耦 | `domain`、`scoring`、`checker-miaospeed` 的耦合解除 |
| B8 | 前端与部署 | `web/`、Docker、CI、部署文件 |

> 若裁决与上表不同（例如某 crate 判定 KEEP），则跳过该批，并在 `TRIM-DECISIONS.md` 标注「未执行，原因：KEEP」。

### 6.5 EXTRACT 的执行要求

对每个 EXTRACT 项：

- 抽出到独立 crate 或独立模块，**保持原 crate 名称不冲突**；不得把多个模块塞进单文件。
- 抽出的部分必须**无数据库依赖**（除非裁决明确保留）且能独立 `cargo check`。
- 抽出后原位**不留空壳 re-export**，除非 `TRIM-DECISIONS.md` 明确要求保留兼容层并写明理由。
- 抽出必须带**对应测试**（沿用或迁移原测试）。

**Gate（每批）**：`cargo metadata --no-deps` + `cargo check --workspace` 通过；`cargo test --workspace` 通过或失败项已明确归因为外部依赖（贴命令输出）；无残留引用命中；提交已完成且不含文档改动；提交落在 main 上，archive 无变化。

**失败回退**：见 §6.3。任何一批无法通过验证 → 回滚该批 → 回到 Phase 3 重新裁决该对象（必要时降级为 INVESTIGATE），不带着失败继续下一批。

---

## 7. Phase 5：清理与文档

**输入**：Phase 4 全部批次完成且验证通过。

**动作 A：清理 workspace / CI / Docker / 文档引用**

```bash
# 用途：清理 workspace 清单与遗留依赖。
cat Cargo.toml
rg -n '<已删除 crate 名>' --glob 'Cargo.toml' --glob '!target' .   # 判读：应无命中

# 用途：清理 CI 中对已删路径的引用。
for f in .github/workflows/*; do echo "== $f"; cat "$f"; done
rg -n 'apps/curse|apps/worker|crates/(fetch|distribution|filter|registry)|web/' .github/ 2>/dev/null

# 用途：清理 Docker / 部署文件引用。
rg -n 'apps/curse|apps/worker|crates/|web/|migrations' Dockerfile* docker-compose* 2>/dev/null

# 用途：清理 README 与文档中的失效引用。
rg -n 'apps/curse|apps/worker|crates/(fetch|distribution|filter|registry)|web/' README.md docs/ 2>/dev/null

# 用途：确认无空 crate / 无空壳兼容层。
find crates apps -name Cargo.toml | while read f; do d=$(dirname "$f"); n=$(find "$d/src" -name '*.rs' 2>/dev/null | wc -l); echo "$n  $d"; done
# 判读：src 下 0 个 .rs 的 crate 必须消除（删除或补实内容）

# 用途：归档不再适用的旧文档（不删除，只移动 + 标注）。
mkdir -p docs/archive
# git mv docs/rebuild/<不适用的文件> docs/archive/rebuild-legacy/   （逐个确认后执行）
# 并在 docs/archive/README.md 中写明：来源、归档原因、日期、是否仍可作参考

# 用途：确认未改动历史与贡献者信息。
git log --format='%an <%ae>' | sort -u | head -50
ls -1 .mailmap AUTHORS CONTRIBUTORS LICENSE NOTICE 2>/dev/null
```

**动作 B：仓库更名引用核对（PhlogoGnosis）**

仓库已更名为 `PhlogoGnosis`。本阶段必须**统一核对并列出待改清单**（只列清单与命令；不在此处断言已改）。核对范围：

| 检查项 | 命令 | 待改清单记录位置 |
|---|---|---|
| README 中的仓库名、clone 命令、徽章 | `rg -n -i 'phlogo' README.md *.md 2>/dev/null` | `docs/refactor/_evidence/rename-checklist.md` |
| CI 徽章与 workflow 中的仓库引用 | `rg -n -i 'phlogo' .github/ 2>/dev/null` | 同上 |
| Docker / 部署文件中的镜像名、仓库链接 | `rg -n -i 'phlogo' Dockerfile* docker-compose* deploy* 2>/dev/null` | 同上 |
| 文档内的仓库链接与 clone 命令 | `rg -n -i 'phlogo' docs/ 2>/dev/null` | 同上 |
| `Cargo.toml` 的 `package.name` / `repository` / `homepage` / `documentation` 元数据 | `rg -n -i 'phlogo\|repository\|homepage' --glob 'Cargo.toml' .` | 同上 |
| issue / PR 模板中的旧仓库名引用 | `ls -1 .github/ISSUE_TEMPLATE .github/PULL_REQUEST_TEMPLATE* 2>/dev/null; rg -n -i 'phlogo' .github/ISSUE_TEMPLATE .github/*.md 2>/dev/null` | 同上 |
| 全仓兜底扫描（含脚本、配置） | `rg -n -i 'phlogo' --glob '!target' --glob '!Cargo.lock' --glob '!docs/refactor/**' .` | 同上 |

判读规则：

- 命中项中，**属于代码事实的**（`PHLOGO_PAYLOAD_KEY` 等环境变量名、crate 名、既有路径、既有文件名、历史提交信息）**一律不改**，在清单里标为「保留（代码事实）」并注明原因。
- 命中项中，**属于项目/仓库名表述的**，列入「待改清单」，写明文件路径、行号、建议改法。
- **crate 名 / package name 是否随仓库更名而改，属于需要用户确认的决策**，不在本阶段自行改动；只在清单中标注「需用户确认」。
- 改与不改都必须在清单中留痕，最终报告里说明处理结果。

**产出物**（全部 8 份，骨架见 §10）：

```
docs/refactor/
├── CURRENT-ARCHITECTURE.md
├── CODE-INVENTORY.md
├── DEPENDENCY-GRAPH.md
├── TRIM-DECISIONS.md
├── REMOVED-FEATURES.md
├── PRESERVED-COMPONENTS.md
├── DATA-MIGRATION.md
└── POST-TRIM-ARCHITECTURE.md
```

文档提交单独进行（提交在 main 上）：

```bash
git add docs/refactor docs/archive
git commit -m "docs(refactor): add trim audit deliverables"
```

**Gate**：8 份文档齐备且各自必填小节非空；`POST-TRIM-ARCHITECTURE.md` 只描述**裁剪后真实存在的结构**（每条都必须能在仓库里指到文件）；CI / Docker / 部署 / README / docs 无大面积失效引用（残留项逐条列明并给理由）；更名核对清单已产出且区分「待改 / 保留（代码事实）/ 需用户确认」。

**失败回退**：某文档必填项缺证据 → 回到 Phase 2 补证，不靠推测填空。

---

## 8. Phase 6：验收与报告

**输入**：Phase 5 完成。

**动作**：跑完整验收矩阵，写最终报告。

### 8.1 验收矩阵

| # | 验收项 | 命令 | 通过标准 | 不通过时的处理 |
|---|---|---|---|---|
| 1 | workspace 可解析 | `cargo metadata --no-deps` | 退出码 0，输出完整 JSON | 修 `Cargo.toml`；无法修则回滚最近一批 |
| 2 | 全 workspace 编译 | `cargo check --workspace` | 退出码 0，无 error | 修；不可修则回滚该批并在报告列遗留 |
| 3 | 全 workspace 测试 | `cargo test --workspace` | 全部通过；或失败项**逐条**证明是外部依赖（贴输出与原因） | 内部测试失败必须修，不得标记为「外部依赖」 |
| 4 | Lint 干净 | `cargo clippy --workspace --all-targets -- -D warnings` | 退出码 0 | 修；确需保留的 lint 例外用 `#[allow]` 并在报告列明理由 |
| 5 | CI 无失效路径 | `rg -n '<已删路径>' .github/` | 无命中，或命中项已逐一说明 | 修 workflow |
| 6 | Docker/部署无失效引用 | `rg -n '<已删路径>' Dockerfile* docker-compose* deploy* 2>/dev/null` | 无命中或已说明 | 修部署文件 |
| 7 | README/docs 无大面积失效引用 | `rg -n '<已删路径>' README.md docs/` | 无命中或已归档标注 | 修文档或归档并标注 |
| 8 | 无旧产品依赖链 | `cargo tree --workspace` + `rg` 旧产品关键词 | 旧产品专属依赖链已断开；若保留为可选适配，必须在 `TRIM-DECISIONS.md` 说明且默认不启用 | 重新裁决该链路 |
| 9 | 保留代码有用途与测试依据 | 人工核对 `PRESERVED-COMPONENTS.md` | 每项都有用途说明 + 测试/证据引用 | 补证据或降级为 INVESTIGATE |
| 10 | 无空 crate / 无空壳兼容层 | 遍历 `crates/*/src` 与 `apps/*/src` | 无 0 文件 crate，无纯 re-export 空壳 | 删除或补实 |
| 11 | 历史与贡献者信息保留 | `git log --format='%an <%ae>' \| sort -u`；`ls .mailmap AUTHORS CONTRIBUTORS LICENSE NOTICE` | 作者集合未减少；署名文件未被删除 | 从 git 历史恢复该文件 |
| 12 | 未触碰用户数据库 | 核对 Phase 4 全程命令记录 | 没有任何针对外部数据库的写/删命令 | 若误触，立即停止并回报 |
| 13 | archive 分支未被改动 | `git rev-parse archive`；`git ls-remote --heads origin archive`；`git log --oneline archive -1` | archive 仍指向 Phase 0 记录的基线提交；远端 archive 存在且 SHA 一致 | 立即停止并回报（属越界） |
| 14 | 所有裁剪提交都在新的 main 上 | `git log --oneline main ^archive` | 裁剪 commit 全部出现在该区间 | 查明是否有提交落到 archive，越界须回报 |
| 15 | remote 指向正确仓库 | `git remote -v` | 指向用户确认的 PhlogoGnosis 地址；若未更新，必须在报告列明并说明原因 | 向用户确认新地址后 `git remote set-url` |

### 8.2 最终报告（9 问 + 分支与更名说明，逐条作答）

报告模板见 §11。必须回答：

1. 删除了什么？
2. 保留了什么？
3. 哪些东西被拆分了？
4. 哪些代码最值得进入下一阶段？
5. 当前 workspace 还剩多少 crate？（必须附 `cargo metadata` 命令与数字）
6. 删除了哪些外部服务依赖？
7. 是否真正摆脱了旧产品的核心架构？
8. 目前还有什么技术债？
9. 下一阶段应该如何改造？

另需补充说明：archive 分支的最终指向提交、新的 main 指向提交，以及两者关系（见 §11 模板「分支与远端」小节）。

**报告末尾必须显式声明**：本次未开始下一阶段完整优选引擎的实现；未提交 PR、未发布、未 force push、未删除用户数据库；未向 archive 提交任何内容；未修改远端仓库设置。

**Gate（最终）**：验收矩阵 15 项全部通过或已按「不通过时的处理」列明；8 份文档齐备；最终报告 9 问全部作答 + 分支与更名说明齐全。

**失败回退**：任一验收项无法通过且无法修复 → 在报告中标记为 BLOCKER，附完整命令输出，**不得**声称通过。

---

## 9. 命名与更名处理速查

| 出现位置 | 处理 |
|---|---|
| 项目 / 仓库 / 产品名 | 一律写作 `PhlogoGnosis` |
| 真实远端地址 | 以 `git remote -v` 实测为准；旧地址仅作「可能已重定向、不得假设」的说明 |
| `crates/checker-miaospeed`、`apps/worker/src/check_job.rs`、`docs/rebuild/` | 代码事实，原样保留 |
| `PHLOGO_PAYLOAD_KEY` | 代码事实（环境变量名），原样保留 |
| 既有 crate 名、路径、文件名 | 代码事实，原样保留 |
| 历史提交信息 | 代码事实，原样保留，不改写 |
| crate 的 `package.name` 是否随更名调整 | 需用户确认，不自行改动 |
| 本计划文档建议文件名 | `PhlogoGnosis-审计与裁剪-执行计划.md` |

---

## 10. 文档模板骨架

### 10.1 `docs/refactor/CURRENT-ARCHITECTURE.md`

必填小节：

1. `## 基线` —— branch、HEAD SHA、日期、`git status` 结论、remote 地址（贴 `git remote -v`）、archive 基线 SHA。
2. `## 产品定位（旧）` —— 旧产品是什么，不做什么。
3. `## 进程与入口` —— 每个 app 的入口文件路径、启动方式。
4. `## 核心数据流` —— 订阅源 → Fetch/Parse → Node Registry → MiaoSpeed Checker → Check Result History → EWMA Node Scoring → Filter/Distribution → Clash / sing-box / Base64 Subscription（以实测代码路径核对，标注每段对应文件）。
5. `## crate 职责表` —— crate / 职责 / 入口文件 / 主要类型 / 证据行号。
6. `## 存储与迁移` —— 数据库类型、迁移文件清单、关键表。
7. `## 外部服务依赖` —— PostgreSQL、Apalis、MiaoSpeed 测活服务器、HTTP 抓取目标等。
8. `## 配置面` —— 环境变量清单（含 `PHLOGO_PAYLOAD_KEY`）、配置文件。
9. `## 测试与 CI 现状` —— 测试数量与分布、CI workflow 列表。
10. `## 与用户先前描述的差异` —— 用户给出的结构与实测不一致之处，逐条列出。

### 10.2 `docs/refactor/CODE-INVENTORY.md`

必填小节：

1. `## 统计口径` —— 生成命令（`cargo metadata`、`find`、`rg`）。
2. `## crate 清单` —— 表格：crate / 路径 / 类型（app/lib）/ 源文件数 / 依赖数 / 内部依赖 / 外部依赖 / 行数。
3. `## 模块清单` —— 每个 crate 下主要模块：路径 / 职责 / 主要类型 / 是否被外部引用。
4. `## 主要数据结构` —— 名称 / 文件:行号 / 字段清单 / 用途 / 被引用处。
5. `## 测试与基准清单` —— 路径 / 类型 / 覆盖对象。
6. `## 非 Rust 资产` —— `web/`、`migrations/`、Docker、CI、脚本、文档。
7. `## 待补证据` —— 未能盘点到的部分与原因。

### 10.3 `docs/refactor/DEPENDENCY-GRAPH.md`

必填小节：

1. `## 生成方式` —— `cargo metadata` / `cargo tree` 命令原文。
2. `## 内部依赖图` —— 文本树或 mermaid，标注方向（依赖者 → 被依赖者）。
3. `## 外部依赖分组` —— 按用途分组：数据库 / 队列 / Web / 加密 / 序列化 / 网络 / 可观测性。
4. `## 叶子与根` —— 叶子 crate（无内部依赖）、被依赖最多的 crate。
5. `## 裁剪顺序建议` —— 自底向上批次顺序（供 Phase 4 使用）。
6. `## 关键耦合点` —— 需要解耦的具体边（附证据）。

### 10.4 `docs/refactor/TRIM-DECISIONS.md`

必填小节：

1. `## 裁决口径` —— 分类定义、证据要求。
2. `## 逐 crate 裁决表` —— 列：对象 / 分类 / 依据（路径:行号或命令输出） / 依赖关系 / 使用场景 / 测试覆盖 / 对未来目标的帮助 / 删除成本与风险 / 后续动作。
3. `## 逐模块裁决表` —— 同列。
4. `## 主要数据结构裁决表` —— 同列（含 `NormalizedNode`、`SubmitRequest`、`CheckResult`、`ewma-v1` 相关类型）。
5. `## 非代码资产裁决表` —— `web/`、`migrations/`、CI、Docker、文档。
6. `## 六专题问答` —— A/B/C/D/E/F 各小节，逐问编号作答。
7. `## INVESTIGATE 清单` —— 缺失证据 / 补证方式 / 兜底处理。
8. `## 与用户初步建议的冲突` —— 冲突点 / 源码证据 / 最终结论。
9. `## 冲突待决` —— 未决项与保守处理方式。

### 10.5 `docs/refactor/REMOVED-FEATURES.md`

必填小节：

1. `## 删除总览` —— 批次 / 对象 / commit SHA。
2. `## 逐项删除记录` —— 表格：功能 / 涉及 crate 与文件 / 删除理由 / 证据 / 删除成本 / 风险 / 缓解措施。
3. `## 被删除的外部服务依赖` —— 依赖名 / 原用途 / 移除后影响。
4. `## 被删除的 API 表面` —— 路由 / 契约 / 影响。
5. `## 归档而非删除的内容` —— 文档/记录 → 归档路径 + 标注。
6. `## 可恢复性` —— 如何从历史恢复（`git revert` / `git checkout <sha> -- path` / `git show archive:<path>`）。

### 10.6 `docs/refactor/PRESERVED-COMPONENTS.md`

必填小节：

1. `## 保留总览` —— KEEP / KEEP AND DECOUPLE / EXTRACT / OPTIONAL ADAPTER 分组。
2. `## 逐项保留记录` —— 表格：组件 / 分类 / 路径 / 具体用途 / 现有测试 / 未来需要做的适配 / 风险。
3. `## 可选适配器清单` —— 名称 / 如何启用（feature flag 或独立 crate） / 默认是否启用。
4. `## 测试与基准基础设施` —— 保留了什么、如何运行。
5. `## 安全相关保留项` —— `payload-crypto` 等的安全边界说明（明确区分对称 AEAD 与后量子公钥算法）。
6. `## 下一阶段候选` —— 最值得进入下一阶段的代码及理由。

### 10.7 `docs/refactor/DATA-MIGRATION.md`

必填小节：

1. `## 现状` —— 旧数据库类型、迁移文件清单、关键表与关系（附证据）。
2. `## 风险评估` —— 哪些数据不可再生、哪些可重建。
3. `## 迁移策略` —— 明确写「本阶段**不执行**任何数据库写入/删除」；仅给出方案。
4. `## 方案选项` —— 保留原库只读 / 导出归档 / 新库从零开始 / 双写过渡，各列前提与代价。
5. `## 回滚与备份要求` —— 备份方式、验证方式、责任人。
6. `## 凭据与密钥` —— `PHLOGO_PAYLOAD_KEY` 的处理（是否仍需、旧密文是否可解密、密钥丢失的后果）。
7. `## 未决问题` —— 需要用户确认的事项。

### 10.8 `docs/refactor/POST-TRIM-ARCHITECTURE.md`

必填小节（**只写裁剪后真实存在的结构，不写尚未实现的功能**）：

1. `## 基线` —— 裁剪完成时的 branch 与 HEAD SHA；archive 基线 SHA。
2. `## workspace 结构` —— 实际剩余 crate 清单与目录树。
3. `## crate 职责表（裁剪后）` —— 每项必须能在仓库里指到文件。
4. `## 依赖图（裁剪后）` —— 由 `cargo tree --workspace` 生成。
5. `## 剩余外部服务依赖` —— 若为「无」，明确写「无」并附证据。
6. `## 编译与测试状态` —— 验收命令与结果摘要。
7. `## 已知缺口` —— 明确列出「本阶段刻意不做」的能力（不是 TODO 实现，而是范围外）。
8. `## 遗留技术债` —— 具体条目 + 影响 + 建议处理时机。

---

## 11. 最终报告模板

```markdown
# PhlogoGnosis 裁剪任务最终报告

## 基线
- 起始 branch / HEAD：
- 结束 branch / HEAD：
- 工作区初始状态：
- 远端地址（git remote -v 实测，更新前后）：
- 仓库更名核对清单：docs/refactor/_evidence/rename-checklist.md

## 分支与远端
- archive 分支最终指向提交（本地 SHA / 远端 SHA）：
- 远端 archive 是否已确认存在（git ls-remote --heads origin archive 输出）：
- 新的 main 分支最终指向提交（本地 SHA / 远端 SHA）：
- 两者关系（main 从 archive 的哪个提交分出、main 领先多少提交、git diff main...archive 摘要）：
- 远端 main 与默认分支设置是否仍需用户在托管平台处理：
- 是否有任何提交落到 archive（应为「无」）：

## 1. 删除了什么？
（按批次列出：对象 / 路径 / commit SHA / 理由 / 证据）

## 2. 保留了什么？
（按分类列出：KEEP / KEEP AND DECOUPLE / OPTIONAL ADAPTER，含用途与测试依据）

## 3. 哪些东西被拆分了？
（EXTRACT 项：原位置 → 新位置 / 解耦了什么依赖 / 迁移了哪些测试）

## 4. 哪些代码最值得进入下一阶段？
（条目 + 理由 + 需要的适配）

## 5. 当前 workspace 还剩多少 crate？
- 数字：
- 生成命令：cargo metadata --no-deps --format-version 1 | jq '.packages | length'
- 剩余 crate 清单：

## 6. 删除了哪些外部服务依赖？
（依赖名 / 原用途 / 移除后影响 / 是否仍有可选替代）

## 7. 是否真正摆脱了旧产品的核心架构？
（结论 + 支撑证据 + 仍然残留的旧架构痕迹）

## 8. 目前还有什么技术债？
（条目 / 影响 / 建议处理时机）

## 9. 下一阶段应该如何改造？
（方向性建议；不得包含已实现内容）

## 仓库更名（PhlogoGnosis）处理结果
- 待改清单条数与处理状态：
- 保留为代码事实的条目（PHLOGO_PAYLOAD_KEY、crate 名、路径等）：
- 需用户确认的条目（如 package.name 是否随更名调整）：

## 验收结果
（验收矩阵 15 项逐项：通过 / 未通过 + 命令输出摘要）

## 未运行或失败的检查
（逐条列出：命令 / 失败原因 / 是否属于外部依赖）

## 声明
- 未开始下一阶段完整优选引擎的实现。
- 未提交 issue / PR，未发布，未打 tag。
- 未执行 force push，未改写历史。
- 未删除、迁移或改写任何用户数据库。
- 未向 archive 分支提交任何内容，未删除或重命名 archive。
- 未修改远端仓库设置（默认分支、仓库名、分支保护）。
- 保留了原始历史与贡献者信息。
```

---

## 12. 执行 agent 的自检清单（每阶段结束前过一遍）

- [ ] 本阶段所有命令都跑了，且输出已保存到 `docs/refactor/_evidence/`。
- [ ] 每条裁决都能回指到路径+行号或命令输出。
- [ ] 没有任何删除发生在审计完成之前。
- [ ] 没有任何删除批次与文档更新混在同一 commit。
- [ ] 没有 force push、没有改写历史、没有删除署名文件。
- [ ] archive 分支自冻结后没有任何提交；远端 archive 存在且 SHA 未变。
- [ ] 所有裁剪提交都在新的 main 上（`git log --oneline main ^archive` 可核对）。
- [ ] 没有触碰用户数据库。
- [ ] 没有把 `Node` 改名为 `Path`，没有实现 Path Selector / 新 Measurement Engine。
- [ ] 没有把 XChaCha20-Poly1305 描述为后量子公钥算法。
- [ ] 文档中项目/仓库名一律写作 `PhlogoGnosis`；代码事实（`PHLOGO_PAYLOAD_KEY`、crate 名、路径、历史提交信息）保持原样。
- [ ] remote 地址来自 `git remote -v` 实测；未自行猜测新 URL。
- [ ] 所有 INVESTIGATE 项都写了缺什么证据、怎么补、兜底怎么处理。
