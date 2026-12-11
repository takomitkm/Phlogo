# 02 场景定义（netem，仓库内部工具）

`testing/netem`（build tag `netem && linux`）在 loopback 上施加 `tc netem`，用 UDP echo 测量丢包/时延，断言如下：

| 场景 | qdisc | 断言 |
|---|---|---|
| `steady` | 无 | 丢包 0%，p50 ≤ 50ms |
| `loss-10` | `loss 10%` | 观测丢包 >0 且 ≥2%（超过 `online_game` 的 2% 约束）；≤60% |
| `delay-30ms` | `delay 30ms 5ms` | 丢包 0%，p50 ≥ 20ms |
| `correlated-loss` | `loss 20% 50%` | 观测丢包 >0 且 ≤85% |
| `rate-2mbit`（optional） | `rate 2mbit` | 丢包 ≤50%，约 384KB 往返耗时 ≥300ms；qdisc 不支持时 skip |

- 能力检测：`euid==0`、`tc` 存在、并可添加/删除 `loss 0%` qdisc；任一不满足 → **SKIP**，不伪造内核验证。
- 清理：每个场景 `t.Cleanup` 删除 qdisc；全部结束后断言 `tc qdisc show dev lo` 不含 `netem`。
- 非产品能力：仅 `-tags netem` 编译；默认 `go test ./...` 不编译、不需要 root。
