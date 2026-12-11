# 内部测试工具报告（02 netem / 08 MPTCP）

> 独立任务，基于 `plan/embedded-unfinished`（PR #1）之上的分支 `plan/internal-testtools`（PR #2）。
> 定位：**仓库内部测试工具，不是产品能力**。build tag 隔离；默认 `go test ./...` 不需要 root/tc/MPTCP。

## 1. 02 netem

- `testing/netem`（`netem && linux`）：
  - `tc qdisc add dev lo root netem ...` 施加损伤，UDP echo 测量；
  - 场景：steady / loss-10 / delay-30ms / correlated-loss / rate-2mbit；
  - 能力检测：`euid==0` + `tc` + 可添加 `loss 0%` qdisc；不满足即 `t.Skip`；
  - `t.Cleanup` 删除 qdisc；结束后断言 `tc qdisc show dev lo` 无 `netem` 残留。
- CI：`.github/workflows/netem.yml`，可选、非阻塞；run `48680864159` 五场景全 PASS（见 `docs/evidence/02/run.md`）。
- 102 无 `tc`/无 sudo 密码：本地按设计 skip（`ENV-BLOCKED`，见 `docs/evidence/02/env.md`）。

## 2. 08 MPTCP

- `testing/mptcp`（`mptcp && linux`）：
  - 读取 `/proc/sys/net/mptcp/enabled`，非 `1` 或 `IPPROTO_MPTCP` socket 不可用 → skip；
  - 创建 MPTCP listener/client，验证 loopback 数据路径；
  - 断言 `ss -M -n -t` 同时出现 client/server 端口且含 `mptcp`，防止把普通 TCP 误报为 MPTCP。
- CI：`Go verify` tagged job run `48681107604` 中 `-tags mptcp` 检查 PASS。
- 102：kernel 6.12.111 + `net.mptcp.enabled=1`，用户级二进制运行 PASS（见 `docs/evidence/08/run.md`）。
- 未实现调度/聚合；不是产品能力。

## 3. 文档与约束

- `README.md`：明确“库运行不需要 root/CAP_NET_RAW/netns/tc/kernel sysctl”。
- `ROADMAP.md` 02/08 行：写明内部工具、build tag、CI 可选、不是产品能力。
- `TEST-STRATEGY.md`：新增两类测试的运行前置与 skip 语义。
- 默认套件不受影响：所有文件均在 build tag 下；`go test ./...` 不编译。
