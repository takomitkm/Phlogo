# REMOVED-FEATURES — PhlogoGnosis 删除记录

> 本文件记录 Phase 4 实际删除内容。所有删除只发生在 **新的 `main`**；`archive` 分支保留全部旧代码与历史。
> 用户数据库未做任何写/删/迁移操作。

## 删除总览

| 批次 | 对象 | commit |
|---|---|---|
| batch-1 | `apps/curse`（旧管理/订阅 API 应用） | `e3b69a0` |
| batch-2 | `apps/worker`（旧抓取/测活 worker） | `e471b4c` |
| batch-3 | `crates/config`（package `app-config`）、`crates/api-contract` | `bf4008f` |
| batch-4 | `crates/distribution` | `06d0fcb` |
| batch-5 | `crates/registry`、`crates/lifecycle` | `15c97a9` |
| batch-6 | `crates/database`；`crates/scoring/src/params.rs`、`persist.rs`（保留纯 `ewma-v1` core） | `195ad21` |
| batch-7 | `web/`（Vue3 管理面板） | `3d8f1da` |
| batch-8 | `deploy/`、`scripts/`（旧部署/备份/CI 订阅闭环脚本） | `492341a` |
| batch-9 | `migrations/`（18 组、36 个 SQL 文件） | `d2b03e4` |
| batch-10 | `crates/vproxy-adapter/src/uri.rs` 中两条依赖 `distribution::uri::uri_from_clash` 的 builder-roundtrip 测试 | `bfc8421` |
| batch-11 | `api/openapi`（旧 API 契约导出物）、根 `.env.example` | `38b88d9` |
| chore-ci | 旧 `.github/workflows/ci.yml`（9 个旧产品 job）替换为 `trim-verify.yml` | `98fb2b3` |
| chore-workspace | `[workspace.dependencies]` 中旧 DB/API/auth/队列依赖清理 | `c11f174` |

> 注：`trim-verify` 在 batch-4/5/6 的中间提交曾因 vproxy 测试仍引用已删除的 `distribution` 而失败；batch-10 修复（删除这两条 builder-roundtrip 测试）。最终 `c11f174` 及之后的验证运行必须为绿；中间失败记录在最终报告「未运行或失败的检查」中，不隐瞒。

## 逐项删除记录

| 功能 | 涉及 crate 与文件 | 删除理由 | 证据 | 删除成本 / 风险 | 缓解措施 |
|---|---|---|---|---|---|
| 旧管理/订阅 API | `apps/curse`（22 个源文件、3,155 行；`router.rs` 32 条路由；handlers/auth/source/node/search/subscription/sponsor/config/format-config/metrics） | 全部服务旧产品：节点/来源 CRUD、订阅档案与 token、Sponsor、模板、登录 JWT、`/sub/:spec` | `apps/curse/src/router.rs:40-145`；`apps/curse/Cargo.toml:10,22,28` | 失去旧管理面；不影响保留库 | archive 保留；`docs/archive/legacy-product/openapi/` 存旧契约 |
| 旧 worker 编排 | `apps/worker`（6 个源文件、2,015 行；Apalis FetchJob/CheckJob、周期 tick、指纹 v2） | 旧抓取/测活编排依赖 PostgreSQL + Apalis；新核心不做 Daemon | `apps/worker/src/main.rs:1-232`；`check_job.rs:56`；`fetch_job.rs:29` | 旧抓取/测活闭环停止；checker/fetch 作为库保留 | archive 保留；后续可按需重建调度 |
| 配置层 | `crates/config`（package `app-config`，126 行） | 只有 server/database/auth 旧配置面，两个 app 删除后无消费者 | `crates/config/src/lib.rs:10-64` | 低 | 未来按新需求重建 |
| API 契约 | `crates/api-contract`（3 文件、560 行） | 旧 utoipa 路由契约，只有 curse 使用 | `src/lib.rs:208`、`paths2.rs` | 低 | archive + `docs/archive/legacy-product/openapi/` |
| 订阅分发 | `crates/distribution`（7 文件、3,080 行；Clash/sing-box/Base64、模板、配额、token） | 旧产品核心分发功能，不属于测量后端 | `src/output.rs:20-714`、`src/subscription.rs:111-278`、`src/lib.rs:161-367` | 旧订阅导出全消失；45 个测试随 crate 移除 | archive 保留；builder-roundtrip 测试同步移除（batch-10） |
| 注册/来源管理 | `crates/registry`（5 文件、506 行；source/node 服务、对账、Sponsor） | 旧节点池/来源管理与 Sponsor 功能 | `src/reconcile.rs:33-175`、`src/sponsor.rs:34-197` | 旧功能消失；archive 可查 | archive 保留 |
| 生命周期清理 | `crates/lifecycle`（4 文件、361 行；状态机/清理） | 旧节点/来源生命周期；依赖 SQLx | `src/ops.rs:109-176` | 旧清理任务消失 | archive 保留；算法可参考 |
| PostgreSQL 数据层 | `crates/database`（8 文件、731 行；PgPool/迁移/check/payload/repositories） | 新核心为纯库，不需要 PostgreSQL | `src/lib.rs:16,31`、`src/check.rs`、`src/reconcile.rs` | 旧数据访问层消失；用户数据库未触碰 | `DATA-MIGRATION.md` 记录 schema/方案；archive 保留 |
| 评分 DB 适配 | `crates/scoring/src/params.rs`、`persist.rs`（共 ~185 行） | 读 `configs`、写 `node_scores` 的 SQLx 层；database 删除后无用途 | `params.rs:9,14`；`persist.rs:3-4,25,51,68` | 无法再从 DB 读参数/写分数；纯算法保留 | `engine.rs` + `p4_tests` 保留；archive 保留完整原文件 |
| 管理前端 | `web/vben-admin`（17 个 src 文件、8 个业务页；含提交的 dist） | 旧管理面板，随旧 API 删除 | `src/router/routes/modules/phlogo.ts:14-64`、`views/phlogo/*.vue` | 旧 UI 消失 | archive 保留 |
| 部署资产 | `deploy/`（compose、Dockerfile.curse/worker、Caddyfile、web-dist、substore-sidecar） | 旧产品部署拓扑（Postgres/curse/worker/miaospeed/caddy） | `deploy/compose.yaml`、`deploy/Caddyfile`、`substore-sidecar/server.mjs:18` | 旧部署方式消失 | `docs/archive/legacy-product/deploy-README.md` + archive |
| 操作脚本 | `scripts/`（backup/restore/runtime/run-local/supply-chain/ci/subscription_loop.py 等） | 旧备份/部署/订阅闭环 CI 脚本 | `scripts/backup.sh`、`restore.sh`、`ci/subscription_loop.py` | 旧运维脚本消失 | archive 保留 |
| 数据库迁移 | `migrations/`（18 组、36 个 SQL 文件、14 张表） | 旧 schema；新核心无 DB | `migrations/0001_init.up.sql` 等 | 旧迁移历史从新 main 消失；数据库本身不受影响 | `DATA-MIGRATION.md` 记录；archive 保留 |
| 旧 API 契约导出 | `api/openapi`（README/openapi.json/spec.json/spec.yaml） | 旧 API 文档，随旧 API 删除 | `api/openapi/*` | 低 | `docs/archive/legacy-product/openapi/` |
| 根 `.env.example` | `.env.example` | 旧部署环境变量模板 | 文件内容 | 低 | archive 保留 |
| 旧 CI | `.github/workflows/ci.yml`（9 jobs：lint/test/deny/docker/web-build/smoke/subscription-loop/backup-restore/postgres-auth-failure-log） | 旧产品端到端 CI（Docker/DB/订阅闭环/管理面板），新 workspace 无这些组件 | `ci.yml:87-90,122-147,225-380` | 旧 CI 不再运行；历史保留 archive | 新 `trim-verify.yml` 只做 workspace 编译/测试/lint |
| vproxy builder-roundtrip 测试 | `crates/vproxy-adapter/src/uri.rs` 两条测试（约 109 行） | 测试对象 `distribution::uri::uri_from_clash` 已被删除；保留会无法编译 | `uri.rs:778,830`（删除前） | 失去 builder 侧 roundtrip 覆盖；parser 直接测试仍保留 10 条 | 注释说明删除原因；archive 保留完整测试 |

## 被删除的外部服务依赖

| 依赖 | 原用途 | 移除后影响 | 可选替代 |
|---|---|---|---|
| PostgreSQL（业务库 `phlogo`） | sources/nodes/subscriptions/sponsors/format_configs/check 历史/评分/加密 payload | 新 workspace 无数据库依赖；旧数据保留在原实例，不受影响 | 未来需要持久化时选本地轻量化方案（SQLite/sled/redb 等，本阶段未选型） |
| PostgreSQL（队列库 `phlogo_jobs`） + Apalis | FetchJob/CheckJob 跨进程队列、重试、孤儿恢复 | 无队列/worker 进程；测活库调用方自行调度 | 若未来需要调度，库内 `tokio` task 或独立边缘进程 |
| MiaoSpeed 服务（compose 内 `miaospeed`） | 旧 worker 真实测活 | 不再有默认部署；`checker-miaospeed` 保留为可选 adapter，可自行指向 MiaoSpeed | 保留协议适配，作为可选外部服务 |
| Caddy / PROXY protocol 部署 | 唯一入口 + 真实客户端 IP 透传 | 不在新 workspace；旧配置在 archive | 未来若有 HTTP 服务再设计 |
| Docker/Podman 部署（deploy/*） | 旧产品镜像与 compose 拓扑 | 新 workspace 无部署资产 | archive 保留 |
| Web 构建（pnpm/vite） | 管理面板构建 | 新 workspace 无前端 | archive 保留 |

## 被删除的 API 表面

`apps/curse/src/router.rs:40-145` 的 32 条 `.route(` 全部删除，包括：

- 根：`/health`、`/api-docs/openapi.json`、`/metrics`、`/sub/:spec`
- 登录：`/api/v1/auth/login`（含 IP 限流）
- 管理：`/api/v1/fetch/trigger`、`/api/v1/check/trigger`
- 源：`/api/v1/sources`（GET/POST）、`/sources/upload`、`/sources/:id`（GET/PATCH/DELETE）、`/sources/:id/ignore-dead`、`/sources/:id/nodes`
- 节点：`/api/v1/nodes`、`/nodes/search`、`/nodes/:id`（GET/DELETE）、`/nodes/:id/checks/initial`、`/nodes/:id/checks/deep`
- 搜索/预览：`/sources/search`、`/filter/preview`
- 统计/日志：`/stats`、`/checkers`、`/logs/check`、`/logs/fetch`
- 订阅档案：`/subscriptions`（GET/POST）、`/subscriptions/:id`（PUT/DELETE）、`/subscriptions/:id/tokens`（GET/POST）、`/subscriptions/tokens/:id`（DELETE）
- 配置：`/config`（GET/PUT）、`/format-configs`（GET）、`/format-configs/:format`（GET/PUT）
- Sponsor：`/sponsors`（GET/POST）、`/sponsors/:id`（GET/PATCH/DELETE）

影响：旧管理面板、订阅分发端点、登录与 metrics 全部不可用。保留的库 crates 无 HTTP 依赖，未来若需要 API 重新设计。

## 归档而非删除的内容

| 内容 | 归档路径 | 说明 |
|---|---|---|
| 旧重构记录/审计 | `docs/archive/rebuild-legacy/` | 原 `docs/rebuild/`（19 阶段页 + 等价性/协议覆盖/审计记录） |
| 旧领域文档 | `docs/archive/legacy-product/{source-management,node-pool,scoring,distribution,templates,configuration-and-api}.md` | 从 `docs/` 移入，保留内容 |
| 旧部署文档 | `docs/archive/legacy-product/deploy-README.md` | 从 archive 分支 `deploy/README.md` 恢复 |
| 旧 API 契约 | `docs/archive/legacy-product/openapi/` | 从 archive 分支 `api/openapi/` 恢复 |
| 旧完整代码 | `archive` 分支 | 只读基线，包含 apps/crates/migrations/deploy 全部原文件与历史 |

## 可恢复性

- 查看旧文件：`git show archive:<path>`
- 比较新旧：`git diff main...archive -- <path>`
- 恢复单文件到当前工作树：`git checkout archive -- <path>`（会把它作为新改动，不影响 archive）
- 恢复整个提交：`git revert <trim-commit>`（追加反向提交，不改历史）
- 旧提交历史：`git log --oneline archive`
- 旧构建/测试：checkout archive 后按旧 CI 运行；不要在 archive 上提交或 force push

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前状态；本节以上的内容是历史记录（Rust 裁剪阶段的删除记录），不代表当前实现。

- **本轮没有删除任何功能、文件或历史文档。** 路径模型、决策引擎、适配器、调度器扩展、安全守卫、预算与存储记录都是追加实现；既有 Go 文件只做就地扩展。
- **`archive` 分支与 `docs/archive/` 未删除、未改写。** 历史 Rust 资料仍可通过 `git show archive:<path>` 查看。
- **没有删除 `domain.Node`、`selection.Selector`、`engine` 节点时代接口或既有存储的 `runs` 集合。** 节点时代 API 与旧 JSON 记录继续可用。
- **没有删除 CI 工作流步骤。** `.github/workflows/go-verify.yml` 仍包含 gofmt/vet/build/test/race/bench smoke/fuzz smoke。
- **没有对用户数据库执行写、删、迁移或备份操作。** 本仓库当前也没有外部数据库；`storage.Store` 只管理自己的 JSON 文档。
- 本节是 `docs/refactor/` 的追加记录；若未来需要删除路径/决策相关组件，应另起记录并给出可恢复路径，而不是改写本节或历史章节。
