# Rename checklist — PhlogoGnosis

日期：2026-12-10
仓库：`takomitkm/Phlogo`（实际 remote，见 `_evidence/phase0-git-state.md`）
执行规则：项目/仓库表述统一为 **PhlogoGnosis**；代码事实（环境变量名、crate 名、路径、历史提交信息、旧实现注释）保持原样；`package.name` 是否随仓库更名属于**需用户确认**项。

## 1. README / 项目名表述

| 文件:行 | 原文 | 处理 |
|---|---|---|
| `README.md:2` | `alt="PhlogoGnosis"` | 已改为新项目名（保留） |
| `README.md:5` | `# PhlogoGnosis` | 已改为新项目名（保留） |
| `README.md:9` | 说明从旧 Phlogo Gnosis 订阅服务裁剪 | 保留（历史说明） |

## 2. CI / workflows

`rg -n -i 'phlogo' .github`：**无命中**（当前只有 `trim-verify.yml`，未引用旧仓库名）。

## 3. Docker / 部署文件

`deploy/` 已从新 main 删除（archive 保留）；当前无 Dockerfile / docker-compose / deploy 文件。无待改项。

## 4. docs/

旧 `docs/rebuild/`、`docs/*.md` 已移动到 `docs/archive/`，其中 “Phlogo/Phlogo Gnosis” 属于**历史文档原文**，保留不改；`docs/refactor/` 中的项目名统一写 `PhlogoGnosis`。
旧数据库名 `phlogo` / `phlogo_jobs`、旧部署服务名等属于**代码/历史事实**，保留。

## 5. Cargo.toml 元数据

`rg -n -i 'phlogo|repository|homepage' --glob 'Cargo.toml' .`：**无命中**。当前 8 个 workspace package 未设置 `repository`/`homepage`；`package.name` 保持原 crate 名（`checker-miaospeed`、`domain`、`fetch`、`filter`、`observability`、`payload-crypto`、`scoring`、`vproxy-adapter`）。

> **需用户确认**：是否要把 `package.name` 随仓库更名（例如 `phlogo-*` 前缀）调整。本阶段不自行改动。

## 6. issue / PR 模板

无 `.github/ISSUE_TEMPLATE` 或 `PULL_REQUEST_TEMPLATE*`；无待改项。

## 7. 全仓兜底扫描（代码/配置）

命令：

```bash
rg -n -i 'phlogo' --glob '!target' --glob '!Cargo.lock' --glob '!docs/**' .
```

共 36 处，按类别：

| 类别 | 示例（文件:行） | 处理 |
|---|---|---|
| **代码事实：环境变量名** | `crates/payload-crypto/src/lib.rs:8,93,157`（`PHLOGO_PAYLOAD_KEY`）；`crates/fetch/src/lib.rs:24,26`（`PHLOGO_FETCH_ALLOW_LOOPBACK`）；`crates/checker-miaospeed/src/adapter.rs:221`（注释 `PHLOGO_DEBUG_FRAMES`） | **保留（代码事实）**，不改 |
| **代码事实：测试数据/DSN** | `crates/observability/src/redact.rs:367,378,380,387,389,402,403,418,419`（测试用 `postgres://phlogo:.../phlogo_jobs`） | **保留（测试数据）**，不改 |
| **代码事实：旧实现对照注释** | `crates/checker-miaospeed/src/health.rs:2,24`；`crates/scoring/src/lib.rs:1`；`crates/filter/src/lib.rs:3`；`crates/fetch/src/lib.rs:2`；`crates/domain/src/fingerprint.rs:1,5,8`；`crates/domain/src/node.rs:5`；`crates/checker-miaospeed/src/result.rs:10,22`；`crates/checker-miaospeed/src/types.rs:44`；`crates/checker-miaospeed/src/protocol.rs:129`；`crates/checker-miaospeed/src/adapter.rs:38,91,145,221` | **保留（历史对照/协议字段）**，不改 |
| **代码事实：示例 ID** | `crates/checker-miaospeed/examples/live_check.rs:33`（`phlogo-live-{i}`） | **保留（示例）** |
| **项目名表述** | `README.md:2,5,9` | 已按 PhlogoGnosis 表述；保留 |

## 8. 结论

- **待改清单**：0 条（README 已更新为新项目名；其余无项目名表述残留）。
- **保留为代码事实**：`PHLOGO_PAYLOAD_KEY`、`PHLOGO_FETCH_ALLOW_LOOPBACK`、`PHLOGO_DEBUG_FRAMES`、测试 DSN 中的 `phlogo`、旧实现对照注释、示例 ID、`assets/phlogo.png` 文件名。
- **需用户确认**：workspace `package.name` 是否随仓库更名（本阶段不改）。
