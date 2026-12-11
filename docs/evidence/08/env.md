# 08 环境探测（MPTCP）

- 执行机：102（Debian 13，`debian-h61`，kernel `6.12.111+deb13-amd64`）。
- `cat /proc/sys/net/mptcp/enabled` → `1`。
- `python3 socket(AF_INET, SOCK_STREAM, 262)` → `MPTCP SOCKET OK`。
- `ss` 可用（`/usr/bin/ss`）；`ss -M -n -t` 能列出 MPTCP socket。
- 结论：MPTCP 内核能力可用；内部测试 `testing/mptcp`（`-tags mptcp`）可运行。普通 TCP 不会被报告为 MPTCP：测试要求 `ss -M` 同时出现 client/server 端口且有 `mptcp` 行。

## 未做

- 未实现 MPTCP 调度器/聚合；未做真实双路径（双网卡）验证。
- 校机 Windows 不支持 MPTCP，未运行。
