# Phase 0 — Git 状态与分支冻结证据

日期：2026-12-10（UTC+08:00）
仓库：`S:\apps\llm\agentwork\repos\Phlogo`
执行人：ZCode（执行 agent）

## 1. 初始状态（只读确认）

```text
$ git branch --show-current
main

$ git rev-parse HEAD
24dcf507caceb79bea0ce548a8afde778a73aa68

$ git status --porcelain=v1 -uall
（无输出：工作区与暂存区干净）

$ git status --porcelain=v1 --untracked-files=all | grep '^??' || echo "no untracked"
no untracked
```

初始 HEAD 提交：

```text
commit 24dcf507caceb79bea0ce548a8afde778a73aa68
Author: takomitkm <takomitkm@outlook.com>
Date:   Wed Dec 9 23:02:51 2026 +0800

    test(P2-07): cover empty candidates, unknown region and health states

 apps/curse/tests/subscription_hotpath.rs | 135 +++++++++++++++++++++++++++++++
 1 file changed, 135 insertions(+)
```

## 2. `git remote -v`（更新前 / 更新后）

更新前：

```text
origin	https://github.com/takomitkm/Phlogo.git (fetch)
origin	https://github.com/takomitkm/Phlogo.git (push)
```

更新后（未执行 `git remote set-url`，原因见下）：

```text
origin	https://github.com/takomitkm/Phlogo.git (fetch)
origin	https://github.com/takomitkm/Phlogo.git (push)
```

说明：用户在本次任务指令中明确给出目标仓库 `https://github.com/takomitkm/Phlogo`，与 `git remote -v` 实测一致，因此无需猜测或更改远端地址。计划中提到的 `PhlogoGnosis` 项目名仅用于文档表述；仓库真实 remote 保持实测值。

## 3. 初始远端分支列表

```text
$ git ls-remote --heads origin
24dcf507caceb79bea0ce548a8afde778a73aa68	refs/heads/main
```

## 4. 冻结 main → archive

```text
$ git branch -m main archive
$ git branch -vv
* archive 24dcf50 [origin/main] test(P2-07): cover empty candidates, unknown region and health states

$ git push -u origin archive
remote:
remote: Create a pull request for 'archive' on GitHub by visiting:
remote:      https://github.com/takomitkm/Phlogo/pull/new/archive
remote:
To https://github.com/takomitkm/Phlogo.git
 * [new branch]      archive -> archive
branch 'archive' set up to track 'origin/archive'.

$ git ls-remote --heads origin archive
24dcf507caceb79bea0ce548a8afde778a73aa68	refs/heads/archive
```

结论：远端 `archive` 已确认存在，SHA 与初始 HEAD `24dcf50` 完全一致。

## 5. 从 archive 创建新 main

```text
$ git switch -c main archive
Switched to a new branch 'main'

$ git rev-parse main archive
24dcf507caceb79bea0ce548a8afde778a73aa68
24dcf507caceb79bea0ce548a8afde778a73aa68

$ git push -u origin main
Everything up-to-date
branch 'main' set up to track 'origin/main'.

$ git ls-remote --heads origin main
24dcf507caceb79bea0ce548a8afde778a73aa68	refs/heads/main
```

结论：新 `main` 起点 SHA 与 `archive` 相同；upstream 已设为 `origin/main`。

## 6. 最终远端分支列表

```text
$ git fetch origin --prune
$ git ls-remote --heads origin
24dcf507caceb79bea0ce548a8afde778a73aa68	refs/heads/archive
24dcf507caceb79bea0ce548a8afde778a73aa68	refs/heads/main
```

## 7. 未执行步骤与原因

- `git remote set-url`：未执行。用户明确提供的 URL 与现有 remote 完全一致，不存在旧名需要替换的情况。
- 修改远端默认分支 / 仓库设置：按计划不执行，留给用户在托管平台处理。当前远端默认分支仍为 `main`。
- 未执行任何 force push、未删除任何分支、未改写任何历史。
- 未运行任何数据库操作。

## 8. Gate 核对

- [x] 初始 branch / HEAD / 工作区状态 / remote 地址已记录。
- [x] 冻结时工作区干净（`git status --porcelain` 无输出）。
- [x] 远端 `archive` 分支已确认存在，SHA 与初始 HEAD 一致（`24dcf50`）。
- [x] 新 `main` 已从 `archive` 创建，起点 SHA 一致，upstream 已设置。
- [x] remote 地址已核对（与用户提供 URL 一致）。
- [x] 全程无 force push、无删除分支、无远端仓库设置修改。
