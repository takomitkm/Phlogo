# 08 运行记录

## GitHub Actions（ubuntu-latest）

- 触发：`Go verify` → `build-tag tests` job（run `48680646210`，提交 `5e98f96`；后续 run 同代码）
- 命令：`go test -count=1 -tags mptcp -v ./testing/mptcp/...`

```text
=== RUN   TestMPTCPKernelSocket
--- PASS: TestMPTCPKernelSocket (0.00s)
=== RUN   TestMPTCPNegotiation
--- PASS: TestMPTCPNegotiation (0.03s)
PASS
ok  	github.com/takomitkm/PhlogoGnosis/testing/mptcp	0.029s
```

## 102（Debian 13）

- 环境：kernel 6.12.111，`/proc/sys/net/mptcp/enabled=1`，`IPPROTO_MPTCP` socket 可用，`ss` 可用。
- 运行 Actions 构建的 `mptcp-linux.test`（提交 `dcf73d8`）：`TestMPTCPKernelSocket` PASS，`TestMPTCPNegotiation` PASS（loopback data path + `ss -M` 可见）。

## 结论

- 内核级 MPTCP socket 创建与 loopback 协商已验证；`ss -M` 断言防止把普通 TCP 误报为 MPTCP。
- 未实现 MPTCP 调度/聚合；不是产品能力；默认套件不需要 MPTCP/root。
