# docs/archive — 历史资料归档

本目录保存 **PhlogoGnosis 裁剪前旧产品** 的文档、审计记录与部署说明，仅作历史参考，不是当前工作区的有效文档。

归档日期：2026-12-10。裁剪基线：`archive` 分支（初始 HEAD `24dcf50`）。

当前架构参见 [`docs/architecture/`](../architecture/README.md)。

## 目录

| 路径 | 来源 | 归档原因 | 是否仍可参考 |
|---|---|---|---|
| `rebuild-legacy/` | 原 `docs/rebuild/`（19 个阶段页 + 审计/等价性/协议覆盖记录） | 旧订阅产品重构全过程记录；裁剪后不再描述当前代码 | 是（历史背景、旧行为对照） |
| `legacy-product/source-management.md` | 原 `docs/source-management.md` | 旧订阅源管理文档 | 是（旧功能说明） |
| `legacy-product/node-pool.md` | 原 `docs/node-pool.md` | 旧节点池文档 | 是（旧功能说明） |
| `legacy-product/scoring.md` | 原 `docs/scoring.md` | 旧 EWMA 评分文档 | 是（算法背景；当前纯核心见 `crates/scoring`） |
| `legacy-product/distribution.md` | 原 `docs/distribution.md` | 旧订阅分发文档 | 是（旧功能说明） |
| `legacy-product/templates.md` | 原 `docs/templates.md` | 旧订阅模板文档 | 是（旧功能说明） |
| `legacy-product/configuration-and-api.md` | 原 `docs/configuration-and-api.md` | 旧配置与 API 文档 | 是（旧 API 说明） |
| `legacy-product/deploy-README.md` | `archive` 分支 `deploy/README.md` | 旧部署/备份/恢复文档；`deploy/` 已从新 main 删除 | 是（旧部署说明） |
| `legacy-product/openapi/` | `archive` 分支 `api/openapi/` | 旧 API 契约导出物；`api/` 已从新 main 删除 | 是（旧 API 契约） |

## 恢复完整旧代码

旧产品完整代码保留在只读 `archive` 分支（`git ls-remote --heads origin archive` 可查）。只读查看示例：

```bash
git show archive:apps/curse/src/router.rs
git diff main...archive
git log --oneline archive -- crates/distribution
```

不要向 `archive` 提交、force push、删除或重命名；需要恢复某文件时使用 `git checkout archive -- <path>`（只读来源）。
