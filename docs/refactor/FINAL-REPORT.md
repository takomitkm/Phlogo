# PhlogoGnosis 裁剪任务最终报告

## 基线

- 起始 branch / HEAD：`main` / `24dcf507caceb79bea0ce548a8afde778a73aa68`
- 结束 branch / HEAD：`main` / `3368c0ad426edacdd408bcb28feb72c82476cd53`（最终代码 + Cargo.lock 验证提交；之后的文档提交只改文档，以 `git log -1 main` 为准）
- 工作区初始状态：干净（`git status --porcelain=v1 -uall` 无输出）
- 远端地址（`git remote -v` 实测，更新前后）：`https://github.com/takomitkm/Phlogo.git`（未更新；用户本次提供的 URL 与 remote 一致）
- 仓库更名核对清单：`docs/refactor/_evidence/rename-checklist.md`

## 分支与远端

- `archive` 分支最终指向提交（本地 SHA / 远端 SHA）：`24dcf507caceb79bea0ce548a8afde778a73aa68` / `24dcf507caceb79bea0ce548a8afde778a73aa68`
- 远端 `archive` 是否已确认存在：`git ls-remote --heads origin archive` → `24dcf507... refs/heads/archive`（已确认）
- 新的 `main` 分支最终指向提交（本地 SHA / 远端 SHA）：`0909a5c...`（本地 = 远端；本报告提交后新增一个 docs commit）
- 两者关系：`archive` 是 `main` 的祖先；`git rev-list --count archive..main` = **17**；`git rev-list --count main..archive` = **0**；`git merge-base main archive` = `24dcf50`。`git diff main...archive` 为空（archive 没有 main 之外的内容）。
- 远端 `main` 与默认分支设置是否仍需用户在托管平台处理：**是/建议核对**——本任务未修改远端默认分支设置；当前远端默认分支仍为 `main`，若托管平台仍把旧名称/旧分支作为默认，请用户自行确认。
- 是否有任何提交落到 `archive`：**无**。

## 1. 删除了什么？

按批次列出（完整记录见 `docs/refactor/REMOVED-FEATURES.md`）：

| 批次 | 对象 | commit | 理由 |
|---|---|---|---|
| batch-1 | `apps/curse`（旧管理/订阅 API） | `e3b69a0` | 32 条旧管理/订阅路由，全部旧产品 |
| batch-2 | `apps/worker`（旧抓取/测活 worker） | `e471b4c` | Apalis/PostgreSQL 旧编排 |
| batch-3 | `crates/config`（`app-config`）、`crates/api-contract` | `bf4008f` | 旧配置面/旧 OpenAPI 契约 |
| batch-4 | `crates/distribution` | `06d0fcb` | Clash/sing-box/Base64 订阅分发 |
| batch-5 | `crates/registry`、`crates/lifecycle` | `15c97a9` | 旧节点池/来源管理/生命周期 |
| batch-6 | `crates/database`；`scoring` 的 `params.rs`/`persist.rs` | `195ad21` | 旧 PostgreSQL 数据层；保留纯 `ewma-v1` |
| batch-7 | `web/` | `3d8f1da` | 旧 Vue3 管理面板 |
| batch-8 | `deploy/`、`scripts/` | `492341a` | 旧部署/备份/CI 闭环脚本 |
| batch-9 | `migrations/` | `d2b03e4` | 旧 18 组 PostgreSQL 迁移 |
| batch-10 | vproxy 两条 builder-roundtrip 测试 | `bfc8421` | 测试对象 `distribution::uri` 已删除 |
| batch-11 | `api/openapi`、根 `.env.example` | `38b88d9` | 旧 API 契约导出物/旧 env 模板 |
| chore-ci | 旧 `.github/workflows/ci.yml` | `98fb2b3` | 替换为 `trim-verify.yml` |
| chore-workspace | 旧 workspace 依赖 | `c11f174` | 去掉 sqlx/apalis/axum/figment/utoipa 等 |

证据：上述每个 commit 的 diff；`docs/refactor/REMOVED-FEATURES.md` 有逐项文件/行号与风险。

## 2. 保留了什么？

按分类（完整说明见 `docs/refactor/PRESERVED-COMPONENTS.md`）：

- **KEEP**：`crates/fetch`（SSRF + HTTP 策略）、`crates/filter`（Filter-AST）、`crates/observability`（日志/脱敏）、`crates/payload-crypto`（XChaCha20-Poly1305 对称 AEAD 静态存储）、`crates/scoring`（纯 `ewma-v1`）。
- **KEEP AND DECOUPLE**：`crates/scoring`（已去掉 `params.rs`/`persist.rs` 的 SQLx I/O，只留纯算法）。
- **OPTIONAL ADAPTER**：`crates/checker-miaospeed`（MiaoSpeed WS 协议适配）、`crates/vproxy-adapter`（Clash/sing-box/Base64/URI 解析）、`crates/domain`（代理节点模型）。
- **归档而非删除**：`docs/archive/rebuild-legacy/`、`docs/archive/legacy-product/`（旧领域文档、旧部署 README、旧 OpenAPI 契约）。
- **测试依据**：当前 8 个 crate 共 86 个测试属性；各保留组件的测试数量见 `PRESERVED-COMPONENTS.md`。

## 3. 哪些东西被拆分了？

- **`crates/scoring`**：原 `engine.rs`（纯 EWMA）+ `params.rs`/`persist.rs`（SQLx I/O）拆开；保留 `engine.rs` + `p4_tests.rs` 的纯算法测试（A/B/C/E），删除 DB 测试 D 与 `params.rs`/`persist.rs`。结果：`scoring` 变成零外部依赖的纯库（`crates/scoring/Cargo.toml` 无 `[dependencies]`）。
- **`crates/payload-crypto`**：原本已是独立 crate（无 workspace 内部依赖）；本轮保持其“存储层加密组件”边界，不并入优选引擎。
- **没有**新增 Path Selector / Measurement Engine / Host Adapter；没有把 `Node` 改名为 `Path`；没有把多个模块塞进单文件。

## 4. 哪些代码最值得进入下一阶段？

1. **`crates/checker-miaospeed`**：MiaoSpeed 协议 golden 签名、WS 适配、结果归一化；是唯一与上游逐字节对齐的测量适配器。
2. **`crates/scoring/src/engine.rs`**：纯 `ewma-v1` 算法 + 黄金夹具，可作为评分/质量基线。
3. **`crates/fetch` 的 SSRF + HTTP 策略**：通用安全底座（DNS 钉扎、私网/metadata 拒绝、重定向/大小/超时限制）。
4. **`crates/payload-crypto`**：若新产品保存节点/路径凭据，可直接作为静态存储加密组件复用。
5. **`crates/vproxy-adapter` + `crates/domain`**：代理配置兼容导入工具/适配器模型。
6. **`crates/filter`**：类型化 Filter-AST 与白名单机制，可作为通用过滤原语。

## 5. 当前 workspace 还剩多少 crate？

- 数字：**8**
- 生成命令：`cargo metadata --no-deps --format-version 1 | jq '.packages | length'`（本机实测 8）
- 剩余 crate 清单：`checker-miaospeed`、`domain`、`fetch`、`filter`、`observability`、`payload-crypto`、`scoring`、`vproxy-adapter`
- 无 `apps/`、无 `web/`、无 `migrations/`、无 `deploy/`。

## 6. 删除了哪些外部服务依赖？

| 依赖 | 原用途 | 移除后影响 | 是否仍有可选替代 |
|---|---|---|---|
| PostgreSQL（`phlogo`） | 旧业务数据/历史/评分/加密 payload | 新 workspace 无数据库依赖；旧数据不受影响 | 未来可用本地轻量存储，本阶段未选型 |
| PostgreSQL（`phlogo_jobs`）+ Apalis | 旧跨进程任务队列/重试/孤儿恢复 | 无队列/worker；测活由调用方调度 | 未来可库内 tokio task 或独立边缘进程 |
| MiaoSpeed 服务 | 旧 worker 真实测活 | 无默认部署；`checker-miaospeed` 仍可作可选 adapter | 可选外部服务 |
| Caddy / PROXY protocol | 旧唯一入口/真实 IP 透传 | 新 workspace 无 HTTP 服务 | archive 保留配置 |
| Docker/Podman/Compose | 旧镜像与部署 | 无部署资产 | archive 保留 |
| Web 构建 pnpm/vite | 旧管理面板构建 | 无前端 | archive 保留 |

## 7. 是否真正摆脱了旧产品的核心架构？

**结论：是（代码层面），但有两点保留的边界需要明确。**

支撑证据：
- `cargo metadata --no-deps` 只有 8 个 library package；`rg -n 'sqlx|apalis' Cargo.toml crates/*/Cargo.toml` 无命中。
- 无 `apps/`/`web/`/`migrations/`/`deploy/`/`scripts/`；新 `trim-verify` 只编译库与测试。
- 旧管理 API 32 条路由、旧订阅分发、旧 PostgreSQL schema 全部删除；archive 只读保留。

残留痕迹：
- `checker-miaospeed` 仍绑定 MiaoSpeed 协议（可选 adapter，非核心依赖）。
- `domain`/`vproxy-adapter` 仍保留代理节点模型与解析器（可选兼容工具，**未改名为 Path**）。
- `filter::sql.rs` 仍含旧表列名（`s.health`/`n.region`/`sc.score`），作为旧过滤原语保留，尚未按新 schema 重写。
- `README`/docs 中涉及旧产品历史的内容已归档到 `docs/archive`。

## 8. 目前还有什么技术债？

| 条目 | 影响 | 建议处理时机 |
|---|---|---|
| `checker-miaospeed::debug_frame` 无 `PHLOGO_DEBUG_FRAMES` 门控、每帧 `eprintln!` | 使用 adapter 时日志噪声/性能 | 接入前修 |
| `wss://` 未启用（无 TLS feature） | 无法连接 TLS MiaoSpeed 端点 | 需要 TLS 时加 feature + 测试 |
| `scoring::min_samples` 未执行 | 少量记录也评分 | 新引擎接线时显式化 |
| `scoring::clamp01` NaN 穿透 | 直接构造 NaN 参数时 score NaN | 新引擎入口加 `is_finite` 守卫 |
| `vproxy-adapter` sing-box `tls.reality` 恒 None | sing-box reality 身份字段缺失 | 使用前修 |
| `domain::source_context` write-only / `identity_material` 双实现 | 冗余/漂移风险 | 抽 Host Adapter 时统一 |
| `filter::sql.rs` 旧 schema 列名 | 不能直接用于新 schema | 新引擎按新字段重写 |
| `payload-crypto` `key_version` 只写不读、无 zeroize、env 非 UTF-8 视为缺失 | 密钥轮换/硬化 | 启用凭据存储前评估 |
| `scoring` 无调用方 | 算法未接线 | 下一阶段设计 Measurement Engine 时接入 |
| `cargo deny` 基线 advisory 失败（RUSTSEC-2026-0649/0650/0659 in `serde_json`） | 旧 `ci.yml` deny job 红；新 `trim-verify` 不含 deny | 升级 `serde_json`/评估 advisory 后恢复 deny gate |

## 9. 下一阶段应该如何改造？

方向性建议（**未实现**，不包含任何已写代码）：

1. 设计 **Measurement Engine** 的纯 Rust trait：输入测量目标和策略，输出测量结果；不引入数据库/队列默认依赖。
2. 把 `checker-miaospeed` 作为第一个 Measurement Adapter，按“提交并等待终态”抽象；保留其 golden 测试。
3. 把 `scoring::engine` 作为 baseline 质量评分，后续再设计路径选择（Path Selector）的硬约束过滤与多指标策略；不要把 EWMA 直接当作实时路径选择。
4. 若需要持久化，先选本地轻量存储（SQLite/sled/redb 等）并作为可选适配层；核心库保持无 DB。
5. 重新引入 HTTP/daemon 时，先复用 `fetch` 的 SSRF/HTTP 策略与 `observability` 脱敏；不要在核心中重新实现。
6. `domain`/`vproxy-adapter` 仅作为 Host Adapter/兼容导入层，不进入核心 Path 模型；`Node` 保持原名，不做语义改名。

## 仓库更名（PhlogoGnosis）处理结果

- 待改清单条数与处理状态：**0 条待改**（README 已使用 PhlogoGnosis；无项目名残留表述）。
- 保留为代码事实的条目：`PHLOGO_PAYLOAD_KEY`、`PHLOGO_FETCH_ALLOW_LOOPBACK`、`PHLOGO_DEBUG_FRAMES`、测试 DSN 中的 `phlogo`、旧实现对照注释、示例 ID、`assets/phlogo.png` 文件名。
- 需用户确认的条目：workspace `package.name` 是否随仓库更名（本阶段未改）；`repository`/`homepage` 未设置。

## 验收结果

| # | 验收项 | 结果 | 证据 |
|---|---|---|---|
| 1 | workspace 可解析 | ✅ 通过 | `cargo metadata --no-deps`（本地，8 packages） |
| 2 | 全 workspace 编译 | ✅ 通过 | GitHub Actions run `48519016395`（commit `3368c0a`，`cargo check --workspace`） |
| 3 | 全 workspace 测试 | ✅ 通过 | 同上 `cargo test --workspace`（86 个测试属性） |
| 4 | Lint 干净 | ✅ 通过 | 同上 `cargo clippy --workspace --all-targets -- -D warnings` |
| 5 | CI 无失效路径 | ✅ 通过 | `rg -n 'apps/curse|apps/worker|crates/(distribution|registry|lifecycle|database)|web/|migrations/' .github/` → no matches |
| 6 | Docker/部署无失效引用 | ✅ 通过 | 新 main 无 Dockerfile/deploy 文件 |
| 7 | README/docs 无大面积失效引用 | ✅ 通过（历史文档在 `docs/archive` 说明） | active docs 仅历史说明；archive 保留旧路径 |
| 8 | 无旧产品依赖链 | ✅ 通过 | `rg -n 'sqlx|apalis' Cargo.toml crates/*/Cargo.toml` → none |
| 9 | 保留代码有用途与测试依据 | ✅ 通过 | `PRESERVED-COMPONENTS.md` 每项有用途/测试/风险 |
| 10 | 无空 crate / 无空壳兼容层 | ✅ 通过 | 8 个 crate，`src` 文件数 1–9；无 0 文件 crate |
| 11 | 历史与贡献者信息保留 | ✅ 通过 | `git log --format='%an <%ae>'` 仍含 OPaimon/OpenPailyProject/takomitkm/tkm；LICENSE 保留 |
| 12 | 未触碰用户数据库 | ✅ 通过 | 全程未执行 psql/pg_dump/DB 连接/写入/迁移 |
| 13 | archive 分支未被改动 | ✅ 通过 | 本地/远端 `archive` 均 `24dcf50`；`archive` 仍是 `main` 祖先 |
| 14 | 所有裁剪提交都在新的 main 上 | ✅ 通过 | `git log --oneline main ^archive` 17 个提交（含 docs） |
| 15 | remote 指向正确仓库 | ✅ 通过 | `git remote -v` = `https://github.com/takomitkm/Phlogo.git` |

## 未运行或失败的检查

- **本地未运行** `cargo check` / `cargo test` / `cargo clippy`：按用户本次明确指令“重量级验证在 GitHub Actions，本机只做语言检查”；本机只跑 `cargo metadata --no-deps` 与 `cargo fmt --all -- --check`。
- **CI 中间失败**：
  - `batch-4`、`batch-5`、`batch-6` 的 `trim-verify` 运行失败（`48514139161`、`48514261853`、`48514879954`）：`crates/vproxy-adapter/src/uri.rs:778,830` 仍 `use distribution::uri::uri_from_clash`，而 `distribution` 已在 batch-4 删除。
  - 修复：batch-10 `bfc8421` 删除这两条 builder-roundtrip 测试（其对象已不存在），并在文件内注释说明；之后 `48516309063`（batch-10）、`48516783326`（c11f174）、`48517835993`（0909a5c）均成功，最终 `48519016395`（3368c0a）成功。
- **旧 CI 基线失败**（archive 保留，不在新 main gate）：`cargo deny` 因 `serde_json` 的 RUSTSEC-2026-0649/0650/0659 失败；`24dcf50` 的 `two-db backup -> isolated restore proof` 也失败。新 `trim-verify` 未包含 cargo-deny；如需恢复 advisory gate，应先升级 `serde_json` 并确认 advisory。
- **未运行**：`cargo deny`、旧 docker/web/subscription-loop/backup-restore 等旧产品 job（已随旧 CI 删除，archive 可查）。

## 声明

- 未开始下一阶段完整优选引擎的实现。
- 未提交 issue / PR，未发布，未打 tag。
- 未执行 force push，未改写历史。
- 未删除、迁移或改写任何用户数据库。
- 未向 archive 分支提交任何内容，未删除或重命名 archive。
- 未修改远端仓库设置（默认分支、仓库名、分支保护）。
- 保留了原始历史与贡献者信息。
- XChaCha20-Poly1305 是 256-bit 对称 AEAD，不是 ML-KEM/ML-DSA 等后量子公钥算法；本仓库没有 PQC 实现或依赖。
