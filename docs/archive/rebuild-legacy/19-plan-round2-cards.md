# 19 · 第二轮修复计划（7 张任务卡）

> **来源**：本文件收录的是**外部复核建议**（依据当时 GitHub 仓库现状做的静态复核），
> 原文以「可直接派发给 Agent 的修复计划」形式给出，建议拆成 7 张独立任务卡、并附公共指令。
> 收录于此是为了让**计划本身可追溯**——此前它只存在于对话里，仓库中无任何记录。
>
> 收录约定：
> 1. 任务卡的**证据 / 实施 / 验收**三段按原文保留，不做改写。
> 2. 每张卡的「执行状态」由本轮实际实施结果填写；**未由真实 CI 证明的验收项一律标注为未验证**，
>    不因为代码已合并就记为通过。
> 3. 原文中的外部镜像 / 私有资源不可用等环境约束，按实际观测记录。

复核者当时明确声明：**未修改文件、未运行测试、未创建 issue**（纯静态复核）。

---

## 公共指令（原文）

> 只实施本任务卡，先核对当前工作树和现有测试，保留其他人的改动。每个提交都应可独立验证，
> 不做无关重构。数据库与 Compose 测试只使用一次性环境，不操作现有部署。最后报告改动、
> 实际执行的命令与结果；未运行或因缺少环境被跳过的测试不能记为通过。不自行提交、推送或发布。

**本轮执行方式**：按卡片分别实施 → 由主控（root）统一跑集成门禁（fmt / clippy / 全仓测试）
→ 按卡**分别提交**（保证每提交可独立验证）→ 由 root 统一推送并观察 CI。
被派发的执行者确实未自行提交/推送，与其公共指令一致；提交与推送由主控完成。

## 依赖顺序（原文）

先并行做 01、02、03；**02 合并后再做 04**（两者都改 worker 启动代码）；05 在 03、04 之后作为交付验收；
06 可并行；07 先测量，不承诺改代码。

**本轮实际**：01/02/03 并行完成 → 02 合并后做 04 → 03/04 合并后做 05 → 06、07 与 01/02/03 同期并行完成。

---

## 01 · P0：让备份可恢复，失败不伤线上数据

> **证据**：`scripts/backup.sh` 只 dump `phlogo`，但 `deploy/compose.yaml` 使用独立的 `phlogo_jobs`；`scripts/restore.sh` 在校验输入前执行 `down -v`。
>
> **实施**：明确备份产物覆盖两个库，并记录备份时如何暂停写入，避免把两个独立快照误当成一致快照。两个归档都成功后才发布备份。恢复先校验两个归档，然后恢复到独立 Compose 项目和独立卷；脚本默认不删除、不切换现有实例。更新部署文档，说明应用密钥须独立安全保管、如何恢复同一把密钥，以及何时允许切换实例。
>
> **验收**：缺失、截断或错误归档均非零退出，原实例和卷不变。有效备份在隔离环境恢复后，既能读到预置的队列任务，也能用原密钥和预置 token 下载一份包含节点的订阅。不接受只比较行数。

**执行状态**：已实施，提交 `9b2f445`。
**已验证**：`bash -n`；宿主端自测 37 断言（缺失/截断/错误/非 PGDMP/缺 manifest 均非零退出且**零 compose 调用**、隔离项目生效、源项目零调用、全程无 `down -v`）；校机真机 `pg_dump -Fc` + `pg_restore -l` + 恢复往返（回读 `apalis.jobs` 的 `job_id`/`job_status`）。
**已闭合（卡 08）**：真机 compose 集成与验收级 HTTP `/sub` 下载证明由新增的 `backup-restore` CI job 验证（run `46868231605` success，含隔离恢复后读队列任务 + 原密钥/token 下载含节点订阅）。

## 02 · P0：删除 DSN 日志，验证实际输出

> **证据**：`apps/worker/src/main.rs` 的 `jobs = %jobs_dsn` 打印完整队列 DSN；`crates/observability/src/redact.rs::RedactionLayer` 只告警，不会改写 JSON formatter 收到的原始事件。
>
> **实施**：从启动事件移除 DSN，保留不含连接信息的诊断字段；检查同一路径的连接失败和队列初始化错误是否会带出完整 DSN。以修复真实输出为目标，不以改字段名、降日志级别或告警次数为验收。同步纠正"全局层会自动脱敏"的注释或文档，除非本任务确实实现并验证了该行为。
>
> **验收**：捕获真实 JSON 日志和启动失败输出，确认唯一测试凭据不会出现，正常启动信息和失败类别仍可辨认。不要把生产 DSN 当测试数据。

**执行状态**：已实施，提交 `86f5bd3`。
**已验证**：真实 JSON 日志 4 场景（一次性 PG role，唯一凭据用后即删）——正常启动仅含 `jobs_database`；`database.connect` 失败保留 `stage`；凭据在 stdout+stderr **0 次出现**；`cargo test -p worker --bin worker` 3 passed、`-p observability` 10 passed。
**已闭合（卡 10）**：密码认证失败类已由 CI job `postgres-auth-failure-log` 真机触发（run `46910101753` success，真实日志 `stage=database.connect` + `password authentication failed`，3 passed，无 skip）。**残留**：`jobs.connect`/`jobs.migrate`/`database.migrate` 三个 stage 未各自造场景（共用同一 `startup_failure`）。

## 03 · P1：让订阅模板贯通写入与下载

> **证据**：`apps/curse/src/handlers/format_config.rs` 会保存配置，`template_of` 没接入订阅路径；`crates/distribution/src/subscription.rs` 固定使用内置模板。复核还发现 Base64 管理端接受 `separator`，但订阅端没有消费该设置。
>
> **实施**：让 `.yaml`、`.json` 分别使用 `clash`、`singbox` 已存模板，让 `.base64` 使用已存分隔符、未配置时保留默认行为。将输出格式和对应配置作为明确的渲染输入，保留渲染逻辑与数据库解耦。只在配置不存在时走默认值；数据库故障不能伪装成"无覆盖"。不改档案筛选、配额、token 语义或 `Cache-Control: no-store`。
>
> **验收**：扩展 `apps/curse/tests/subscription_render.rs`，通过管理接口写入配置，再请求 `/sub`：YAML 自定义组、JSON 自定义 selector 均保留且包含选中节点；Base64 解码后可见自定义分隔符；非法更新返回 400 且不覆盖原配置；未配置时仍输出默认结果。

**执行状态**：已实施，提交 `76f7f1b`。
**已验证**：`cargo test -p distribution` 45 passed；`subscription_render` 4 passed（一次性 PG 集群），新增端到端用例覆盖上述四项验收点。
**已闭合（卡 11）**：DB 故障 → 500 的集成测试已写并真机通过（run `4183b76`，6 passed，PG 日志坐实故障命中 `format_configs` 查询），证明未被伪装成「无覆盖」。

## 04 · P1：让 Fetch 派发可恢复、重投不重复对账

> **证据**：`apps/worker/src/fetch_job.rs::enqueue_due_sources` 先更新业务库 `last_fetched_at`，再向 `phlogo_jobs` 推任务；现有 `fetch_schedule.rs` 覆盖显式推送失败，不覆盖进程退出。`handle_fetch` 不返回错误，部分数据库失败只记录日志或被吞掉。
>
> **实施**：按三步交付：① 用新迁移增加持久派发记录和稳定 `run_id`，不要改已发布迁移；② 让周期触发和手动触发共用派发机制，保留手动触发不等待周期的语义；③ 限次重试基础设施失败，并让同一 `run_id` 的业务写入与完成标记原子提交。跨两个数据库不承诺 exactly-once：允许重投，业务结果只生效一次。迁移前先明确 `last_fetched_at` 的现有 API 含义，不静默改义。
>
> **验收**：在一次性双库中分别验证：派发记录提交后、推送前退出；推送成功后、确认前退出；两个调度器同时处理同一到期源；同一任务重复投递；对账写入失败。恢复后不得漏派发、重复产生有效对账结果，或因失败替换而丢掉旧节点关联。复用 `fetch_schedule.rs` 和 `fetch_loop.rs`，参考 Check 已有租约与幂等测试，不照搬其状态机。

**执行状态**：已实施，提交 `c24e551`（新迁移 `0018_fetch_dispatch`，未改动已发布迁移）。
**已验证**：`cargo test --workspace`（全新一次性双库）**235 passed / 0 failed / 55 组**；新增 `apps/worker/tests/fetch_dispatch.rs` 6 例覆盖上述全部五个故障场景。
**已闭合（卡 09）**：真机 compose 下的派发恢复由 `subscription-loop` job 的 kill-recovery step 验证（run `46910101753` success，确定性故障注入：停 worker → 注入已提交未推送的 dispatch → 重启 → 恰好 1 条 finished run）。**残留**：「推送成功但未确认即退出」窗口未在真机 compose 单独复现，仅由一次性双库故障注入测试覆盖。

## 05 · P1：在 CI 验证真实订阅闭环

> **证据**：`.github/workflows/ci.yml` 的 smoke 只启动 `postgres curse caddy`，不运行 worker；`apps/worker/tests/check_wiring.rs` 已有测试用 MiaoSpeed WebSocket 对端。
>
> **实施**：增加一条使用真实 API、worker、PostgreSQL 和 Apalis 的 CI 场景；只替换外部测活对端，不依赖私有镜像、互联网源或真实节点。通过管理接口创建内联源，触发抓取与测活，有界轮询业务状态，再签发、下载并吊销 token。失败输出当前阶段与脱敏日志，不用固定长 sleep 代替状态检查。
>
> **验收**：下载结果包含预期节点，测活结果确实影响档案选取；吊销后同一 URL 返回 401。缺少测试 DSN 或 worker 未消费时，CI 必须失败，不得跳过并报绿。

**执行状态**：已实施，提交 `f7cdbad`（新增 `subscription-loop` job + `scripts/ci/subscription_loop.py` + compose overlay）。
**最终 CI 证据（取代下述首次运行状态）**：run `46644173504`（提交 `4785a5f`）→ **success**，`gh run watch --exit-status` 返回 0，**6 个 job 全绿**，含 `real subscription loop (api + worker + postgres + apalis)` ✅。端到端场景（内联源 → fetch → check → 两档案订阅筛选 → 吊销 401）**已在真实 CI 跑通**，不再是「仅静态验证」。

**首次运行抓到的真实缺陷**：run `46627040634` 上 fetch 成功（`node_count=2`）后列节点返回 `HTTP 500: no column found for name: membership`——`NodeRepository::COLS` 缺了迁移 0003 加的 `membership`/`orphaned_at`，`GET /nodes` 一直是坏的，而 235 个既有测试全绿。已由 `4785a5f` 修复 + 非空回归测试（还原修复形式后测试确实失败并复现原错误）。详见 `18-audit-round2.md` §P0-03。

**首次运行时的状态（保留作过程记录）**：静态验证 PASS（`precheck_workflows.py` 23 块 0 warning、`py_precheck.py` PASS、`ruff` PASS、overlay YAML 可解析、mock WS 往返通过、API 不可达 fail-fast）；**整条端到端链路当时未验证**（本机无 docker 且不能跑 Actions）——该状态现已被上述真实 CI 结果取代。
**环境约束记录**：`ghcr.io/miaokobot/miaospeed:latest` 为私有镜像，CI 拉取返回 403/DENIED，故测活对端必须用本地 mock，不能依赖该镜像。

## 06 · P2：明确管理前端是否属于交付物

> **证据**：`web/vben-admin` 有页面源码但缺可独立构建的工程入口；`deploy/web-dist/index.html` 是占位页，README 却把管理 UI 列为已有能力。
>
> **实施**：默认先修交付说明：明确当前开箱交付 API，管理页源码尚未打包。只有明确将 UI 纳入发布时，才另开实现任务：补齐 Vben 工程、锁文件和可复现构建，把产物纳入部署，接通登录与现有页面。不要用静态占位页替代可用 UI，也不要为掩盖 UI 缺口改后端契约。
>
> **验收**：文档与实际部署一致。若交付 UI，从干净检出构建，在浏览器实际验证登录、来源列表和档案页直达或刷新，不能只看 `/` 返回 200。

**执行状态**：已实施（按默认分支：只修交付说明），提交 `8612116`。
**已验证**：`web/vben-admin` 实际确认缺 `package.json` / `vite.config` / `index.html` / 锁文件；README 两处不实声明已改为「管理 API 开箱即用、管理页源码未打包、`/` 为占位页」。
**未实施**：UI 本身未纳入交付（任务卡允许的默认选项）。

## 07 · P2：先量化订阅热路径，再决定优化

> **证据**：`apps/curse/src/handlers/subscription.rs::load_nodes` 每次读取所有 Linked 节点及密文，先解密，再执行档案筛选。
>
> **实施**：用确定性的合成数据记录查询读行数、解密数、响应 p95，对比高筛选率与宽松档案。若证据显示收益，仅前移不依赖载荷、且与现有评分、地区、健康筛选语义一致的条件；不要在配额抽样前擅自截断候选，不引入共享响应缓存。
>
> **验收**：提供同一数据集的前后读行数、解密数、延迟和筛选结果对比，覆盖空候选及未知地区、健康状态。不以随机输出逐字节相同为准。若没有可复现收益，只提交测量结论。

**执行状态**：已实施**测量**部分，提交 `295192c`（`apps/curse/tests/subscription_hotpath.rs`）。**未改生产查询**。
**实测（n=300，一次性库）**：

| 场景 | 读行数 | 解密数 | 档案命中 | 延迟 |
| --- | ---: | ---: | ---: | ---: |
| 严格档案（前缀约 1/30 命中） | 300 | 300 | 111 | 44.5 ms |
| 宽松档案（全部命中） | 300 | 300 | 300 | 42.1 ms |

解密数恒等于全表 Linked 数，与档案严格程度无关（严格档案多解了 189 个最终被丢弃的载荷），但两种档案延迟仅差约 2.4 ms，**未观察到可复现收益**，故按卡内约定**只提交测量结论**。
**未覆盖（真实残留）**：大规模（>1e3）与并发场景。

---

## 状态汇总

| 卡 | 优先级 | 代码 | 真实 CI 证明 |
| --- | --- | --- | --- |
| 01 备份可恢复 | P0 | ✅ | **success**（compose 级由卡 08 的 `backup-restore` job 证明）|
| 02 删除 DSN 日志 | P0 | ✅ | **success** |
| 03 订阅模板贯通 | P1 | ✅ | **success** |
| 04 Fetch 派发可恢复 | P1 | ✅ | **success** |
| 05 CI 真实订阅闭环 | P1 | ✅ | **success**（含真实 API+worker+apalis 闭环）|
| 06 UI 交付说明 | P2 | ✅ | 文档类，无运行时验收 |
| 07 热路径测量 | P2 | ✅（仅测量） | 测量结论已记录，未改代码 |

> **提交 SHA 说明**：本文件最初记录的提交号（`9b2f445`、`76f7f1b`、`c24e551` 等）在后续多次历史重写后已全部失效。当前真实历史以 `git log` 与 `docs/rebuild/18-audit-round2.md` 的逐卡记录为准；7 张卡的实现集中收录于提交 `43857cf`（原 `db97985`），该提交的 author=OPaimon、co-author=takomitkm。

**最终 CI 状态**：最新 run `46986023509` → **success**，**8 个 job 全部通过**，其中 `real subscription loop` 含 kill-recovery + push-ack-recovery 两个真机场景，`password-auth failure log redaction` 含 `database.connect` + 三个其他 stage 的 probe。集成门禁（校机）：fmt 0 diff、clippy 0 error、全仓测试全绿。

**已闭合（卡 08）**：卡 01 的备份恢复专属验收已由新增的 `backup-restore` CI job 证明——run `46868231605` success，7 个 job 全绿，含 `two-db backup -> isolated restore proof`。该 job 在隔离项目恢复后用原始 `PAYLOAD_KEY` 与预置 token 下载到含预置节点的订阅，并回读按 source UUID 标记的 apalis 队列任务（非行数比较）；三个坏归档负例均非 0 退出且源容器/卷未变。详见 `18-audit-round2.md` §卡 08。

**其余已补测的缺口（卡 09/10/11）全部已闭合并由真实 CI 证明**（run `46910101753` → success，8 job 全绿）：
- **卡 09**：真机 compose kill/recovery 已启用并通过。原实现是竞态（inline 源 0.1 s 抓完，来不及 kill），已改为**确定性故障注入**——停 worker → 建源并标记 not-due → 注入一条已提交未推送的 dispatch 行（已知 run_id）→ 重启 → 断言恰好 1 条 finished run。
- **卡 10**：新增 CI job `postgres-auth-failure-log`，在 job 内建一次性 scram-sha-256 集群；日志出现 `skip:` 即失败。CI 真实输出 `stage=database.connect` + `password authentication failed`，3 passed，无 skip。
- **卡 11**：DB 故障 → 500 非伪装，真机 6 passed。

过程中被 CI 真实抓出的三个问题（podman-first 探测、kill 竞态、socket 目录权限）均已修复，详见 `18-audit-round2.md`。

集成门禁（校机，rust 1.99.1）：`cargo fmt --all --check` 0 diff；`cargo clippy --workspace --all-targets -- -D warnings` 0 error；`cargo test --workspace`（全新一次性双库）**241 passed / 0 failed / 56 组**（含各卡新增回归测试）。


---

## 残留更新（第二轮补测后）

1. ~~卡 09：「推送成功但未确认即退出」窗口~~ **已闭合**：CI 的 `subscription-loop` job 新增 `push-ack-recovery` step，把注入的 `push_state='pushing'`、`attempts=1`、`visible_at` 已过期的 dispatch 行恢复（实测恰好 1 条 finished run，`attempts` 变 2，run_id 不变）。run `46986023509` success，该 step 与 `kill-recovery` 一起全绿。
2. ~~卡 10：另外三个 failure stage~~ **已闭合**：CI 的 `password-auth-failure-log` job 三个 probe（`jobs.connect` / `jobs.migrate` / `database.migrate`）全部 success，各用唯一凭据证明 DSN 不进 stdout/stderr。
3. ~~卡 07：大规模 / 并发~~ **已测、无收益、不改代码**：N=300/1000/3000/5000 实测，strict 与 permissive 延迟差在噪声内（1.4 / -8.3 / 1 / -1.2 ms），并发（4 路）无并行加速。按卡内规则只交付测量结论，生产代码未动。
4. ~~卡 06：管理 UI 本身~~ **已交付并由真后端浏览器验收（2026-12-03）**：
   - `web/vben-admin` 补齐为可独立构建的自研外壳（Vue3 + Element Plus，青龙风格暗色侧栏，复用 8 页源码，零 @vben/* 依赖）；CI `web-build` job + smoke 下载产物起栈。
   - **真后端验收**（本机 podman 起全栈：postgres + curse + caddy + worker，镜像由 CI 导出经 7897 代理拉取）：Firefox 实测登录（真 JWT）→ 仪表盘（3 节点/2 源/协议分布）→ 节点池（真实 identity hash）→ 深链刷新 → 来源/测活/评分/订阅/赞助者页；无 console 错误。
   - **真后端才暴露的缺陷已修**：① Caddy 只有 `file_server` 无 SPA fallback，`/login`、`/phlogo/*` 深链/刷新 404 → 改 `handle` 块 + `try_files`，并加 CI 深链断言（API 前缀不受影响）；② 登录页被套在侧栏里 → `route.meta.public` 分流全屏渲染。
   - 最终 CI run `47082152793` → success，9/9 job 全绿，含 `SPA deep links survive a refresh`。
