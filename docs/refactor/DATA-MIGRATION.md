# DATA-MIGRATION — 旧数据库现状与迁移方案

> 本文件只描述 **旧产品数据库** 与迁移选项。**本阶段不执行任何数据库写入、删除、迁移或备份操作**。
> 旧 schema/迁移文件保留在 `archive` 分支与新 main 的 `docs/archive` 记录中。

## 现状

- 数据库类型：PostgreSQL（旧代码 `sqlx` 0.8 只启用 `postgres` feature；`Cargo.toml` workspace 依赖，旧代码见 `archive`）。
- 两个独立数据库：
  - 业务库 `phlogo`：旧产品全部业务表。
  - 队列库 `phlogo_jobs`：Apalis 官方迁移与队列表；与业务库 `_sqlx_migrations` 隔离（`apps/worker/src/lib.rs:21-22`、`deploy/postgres-init/01-jobs-db.sql`）。
- 迁移：18 组 `*.up.sql` / `*.down.sql`（0001–0018），由 `crates/database/src/lib.rs:31` 的 `sqlx::migrate!` 执行（旧代码）。
- 关键表与关系（`migrations/*.up.sql`，已从新 main 删除，archive 保留）：

| 表 | 迁移 | 关系/用途 |
|---|---|---|
| `sources` | 0001 | 订阅源/节点源（`type`, `content`, `status`, `ignore_dead`, `fetch_policy`） |
| `nodes` | 0001 | 节点身份（`identity_hash` UNIQUE、`fingerprint_version`、protocol/server/port、score） |
| `node_sources` | 0001 | 节点↔来源多对多；`ON DELETE CASCADE` |
| `source_fetch_runs` | 0001 | 每次抓取运行记录 |
| `configs` | 0001 | 动态配置 KV（评分参数/阈值/清理窗口等） |
| `check_runs` | 0004 | 测活运行（幂等键） |
| `node_check_results` | 0005 | 每次测活结果（metrics jsonb） |
| `node_status` | 0005 | 节点健康状态 |
| `node_scores` | 0007 | 每节点每 checker_tag 的 EWMA 分数 |
| `subscription_profiles` | 0009 | 订阅档案（filter/region/quota/template/output_format） |
| `subscription_tokens` | 0009 | 订阅 token 哈希（token 明文不落库） |
| `format_configs` | 0010 | Clash/sing-box/Base64 模板 |
| `sponsors` | 0011 | Sponsor 文案/过滤/优先级 |
| `node_payloads` | 0012 | 加密节点载荷（`nonce` 24 bytes、`ciphertext`、`key_version`） |
| `source_fetch_dispatches` | 0018 | 抓取调度去重 |

## 风险评估

| 数据 | 是否可再生 | 风险 |
|---|---|---|
| `sources` 内容/URL | 可从原始订阅源重新抓取（若源仍可访问） | 死源/删除源不可恢复 |
| `nodes` / `node_sources` | 重新抓取 + 解析 + 去重可再生；旧 `identity_hash` v1/v2 需旧算法 | 若旧源失效则丢失 |
| `node_payloads` 密文 | 需 `PHLOGO_PAYLOAD_KEY` 才能解密；密钥不在数据库/备份中 | 密钥丢失或错误 = 旧凭据不可读；只能重新抓取源 |
| `check_runs` / `node_check_results` | 历史测量记录，重新测活不能还原过去时间点 | 历史分析价值不可再生 |
| `node_scores` | 可由历史 check 结果重算；历史没了就只能重新积累 | 依赖 check 历史 |
| `subscription_profiles` / `subscription_tokens` | 档案配置可手抄；token 哈希不可逆，明文无法从哈希恢复 | token 需重新签发（旧 URL 会失效） |
| `sponsors` / `format_configs` / `configs` | 人工配置，可从 DB 导出/手抄 | 人工内容丢失风险 |
| `phlogo_jobs` 队列 | 未完成任务可重跑；已完成任务无价值 | 低 |

## 迁移策略

**本阶段明确不执行任何数据库写入/删除/迁移。** 仅给出方案，供用户在后续阶段选择：

1. **保留原库只读**：旧库原样保留，新项目不连接；需要旧数据时单独查。成本最低，但旧数据与旧代码版本绑定。
2. **导出归档**：对 `phlogo` 与 `phlogo_jobs` 分别 `pg_dump -Fc`，连同 schema 文档归档；不导入新系统。成本低，保留历史查询能力。
3. **新库从零开始**：新项目使用新的轻量存储/自有 schema；旧库仅作归档。与 trimmed 目标最一致，但旧节点/订阅不可直接使用。
4. **双写过渡**：旧系统继续写入旧库，新系统同步消费；需要双写适配器与一致性校验。成本最高，只有在新旧并行期需要时采用。

## 回滚与备份要求

- 备份对象：业务库 `phlogo`、队列库 `phlogo_jobs` **各自** `pg_dump -Fc`；`PHLOGO_PAYLOAD_KEY` **单独安全保存**（不要与备份同目录、不要提交）。
- 备份验证：`pg_restore -l` 检查归档完整性；在隔离的 Compose project 中恢复并验证「队列 job 可读 + 带节点订阅可用旧 key 渲染」；不得在运行实例上直接恢复。
- 责任人：用户/运维；本 agent 不执行备份、不执行恢复、不修改数据库。
- 回滚：旧库与旧部署保持原样；新 main 不含数据库迁移，回滚不影响旧库。

## 凭据与密钥

- `PHLOGO_PAYLOAD_KEY`：32 字节（64 hex / base64 / base64url），XChaCha20-Poly1305 对称 AEAD 密钥；用于 `node_payloads` 的静态存储加密，AAD=节点 id。
- 旧密文能否解密：只有持有**原始** `PHLOGO_PAYLOAD_KEY` 才能解密；缺失/错误 key 会使 `payload-crypto::open` 失败（订阅返回 503 或 worker 跳过不可读 payload）。
- 密钥丢失的后果：旧凭据不可恢复（数据库/备份不含 key）；唯一修复是重新抓取所有源，用新 key 重新加密。
- 新产品是否仍需凭据：若未来真实拨测代理节点则需要；若只做 URL 级优选则不需要。该决策会影响是否保留 `payload-crypto` 与旧 `node_payloads` 数据。
- **不得**把 XChaCha20-Poly1305 描述为后量子算法；它是对称 AEAD，不提供 KEM/签名。

## 未决问题

1. 旧 `phlogo` / `phlogo_jobs` 实例的归属与保留策略（保留只读 / 导出归档 / 销毁）——需用户决定。
2. `PHLOGO_PAYLOAD_KEY` 是否仍由用户安全保存；若丢失，旧的 `node_payloads` 是否可以丢弃并重新抓取。
3. 旧订阅 token 的存续：token 哈希不可逆，若需保持旧订阅 URL 可用，必须保留原 token 明文或重新签发（需用户决定）。
4. 旧 `subscription_profiles` / `sponsors` / `format_configs` 是否有需要手工迁移的业务配置。
5. 未来新存储选型（SQLite/sled/redb/内存）尚未决定；本阶段不引入。

## 2026-12-11 后续改造更新（路径模型与决策引擎）

本节记录 working tree 2026-12-11（HEAD `b046512`）的当前数据情况；本节以上的内容是历史记录（Rust 旧数据库审计），不代表当前实现。当前 Go Core 没有 PostgreSQL、任务队列或外部数据库；持久化只有 `storage.Store` 的单个 JSON 文档。详见 `docs/implementation/MIGRATION.md`。

### 追加式 JSON 集合

`storage/store.go` 的 `storeData` 当前包含：

| JSON 键 | 类型 | 兼容性 |
|---|---|---|
| `runs` | `[]RunRecord` | 旧键名保留；旧字段名保留 |
| `paths` | `[]PathRecord` | 新增，`omitempty` |
| `recommendations` | `[]RecommendationRecord` | 新增，`omitempty` |
| `feedback` | `[]FeedbackRecord` | 新增，`omitempty` |

旧文件 `{"runs":[...]}` 仍可加载（`TestStoreLoadsLegacyRunsOnlyFile`）。空的新集合在写回时省略，不会把旧文件改写成不兼容结构。

### 旧记录语义

- `RunRecord.State` 从本轮起记录四态结果；**空字符串表示旧写入方（legacy）没有记录状态，不表示 `zero`**。
- 旧 `RunRecord` 字段名（`id`/`task_id`/`node_id`/`matrix_id`/`generation`/`value`/`error`/`timestamp`/`metadata`）不变；新字段（`path_id`/`path_revision`/`state`/`confidence`/`valid_until`/`provenance`）为可选。
- 新 `Save` 接受仅有 `PathID` 的记录；旧 `Save` 要求 `NodeID` 非空。这是写入侧扩展，不改变旧记录读取。

### 保留默认值

- run 记录：默认 90 天 / 50 万条（旧默认 14 天 / 10 万条）。
- 辅助记录（paths/recommendations/feedback）：默认 90 天 / 10 万条。
- 0 表示关闭裁剪；存储不会自动删除用户数据库文件，只在配置了正的保留上限时裁剪文档内记录。
- 旧配置若显式设置 `max_age_minutes`/`max_records`，继续按显式值执行；未设置时采用新默认值（保留更久）。

### 回滚与未决

- 旧二进制读取新文件时忽略未知 JSON 键，但旧二进制回写只保留自己的 `storeData`，会丢掉 `paths`/`recommendations`/`feedback` 及新 `RunRecord` 字段；回滚前应备份 JSON 文件，具体步骤见 `docs/implementation/MIGRATION.md`。
- 本节不把 Rust 阶段的 PostgreSQL 表结构、`PHLOGO_PAYLOAD_KEY` 或旧订阅迁移结论套用到 Go Core；那些内容仅作为历史记录保留。
