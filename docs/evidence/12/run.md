# 12 真实瓶颈验证（102，user namespace）

- 执行机：102（Debian 13，`debian-h61`），普通用户 `user`；无 sudo 密码。
- 方法：`unshare -Urn --map-root-user` 创建独立网络命名空间；veth pair 两端分别位于父/子 namespace；父端 MTU 设为 **1300**；子 namespace 内 Python UDP echo server 监听 `10.201.1.2:19999`；在父 namespace 运行 Actions 构建的 `pmtu-linux.test`（提交 `4b5fa8b`）。
- 命令（测试机临时目录，已清理）：`./run-pmtu-102.sh ./pmtu-linux.test 1300`

## 结果

```text
=== RUN   TestPMTURealBottleneck
    pmtu_test.go:102: estimate={PayloadBytes:1272 MTUBytes:1300 AtLeastMax:false Rounds:9 UnknownReason:}
    --- PASS: TestPMTURealBottleneck (0.00s)
PASS
```

- 估算 `MTUBytes=1300` 与瓶颈 MTU 一致，`PayloadBytes=1272`（IPv4 + UDP 开销 28）。
- 搜索 9 轮；`UnknownReason` 为空；没有把过滤/静默误报为 measured。
- 清理：`unshare` 退出后 veth/namespace 自动销毁；`/tmp/phlogo-user` 与 `/tmp/phlogo-e2e-user` 已移入回收站。

## 限制

- 校机 Windows 未做等价 netns 验证；真实互联网路径的 PMTU 受代理/TUN 影响，未作为本项证据。
- ICMP raw socket 部分按决议不实现，本测试只覆盖 UDP 填充搜索。
