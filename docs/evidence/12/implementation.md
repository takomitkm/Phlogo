# 12 实现说明：ICMP / 路径 MTU（可嵌入部分）

按 `00-未完项清单与总则.md` §1.1、§11.2：ICMP raw socket 特权部分 **deferred，不实现**；只实现 RFC 8899 式 UDP 填充 PMTU 探测；无权限/能力缺失返回 `unsupported`，不猜。

## 变更

1. `engine/contract.go`
   - `CapPMTU` 与 `CapICMP` 分开；
   - `PMTUProbeRequest` / `PMTUProbeResult` / `PMTUProber`（宿主注入 DF 能力的 UDP 探测）。
2. `measurement/pmtu`
   - `Search`：最小/最大 payload 探测 → ICMP next-hop MTU 或二分收敛；`MaxRounds` 有界；超时/静默/黑洞返回 `UnknownReason`，不伪造 MTU；
   - `Macro`（`pmtu_probe`）：目标过 `security.Guard`，预算按每次 payload 预留；输出 `pmtu.estimated_bytes` / `pmtu.payload_bytes` / `pmtu.at_least_max` / `pmtu.rounds` / `pmtu.probe_method` / `pmtu.unknown_reason`；
   - 无 `DialPMTU` → `ErrMetricUnsupported`。
3. `measurement/defaults/registry.go`：注册 `pmtu_probe` 与 PMTU 矩阵，`RequiredCapability="pmtu"`。
4. `scheduler/scheduler.go`：path 能力映射 + `DialPMTU` 注入（路径 ID 由 Core 填入）。
5. `testing/pmtu/pmtu_test.go`（`-tags pmtu`，Linux）：真实 DF 套接字对 `PHLOGO_PMTU_TARGET` 的瓶颈路径做部署验证。

## 测试

`measurement/pmtu/pmtu_test.go`：IPv4/IPv6 开销、ICMP next-hop、max 下界、超时/静默 unknown、轮次上限、macro 成功/缺 prober/guard 拒绝/unknown 状态。
`testing/pmtu`：真实 veth MTU 瓶颈（在校机/102 上运行，见 `run.md`）。

## 未做 / 边界

- ICMP raw socket、`CAP_NET_RAW`、ping 权限、内核参数一律不实现；`CapICMP` 仅保留给宿主自实现，无默认实现。
- 默认 `go test ./...` 不需要 root、ICMP 或网络。
- 真实瓶颈验证依赖宿主/测试机网络环境；没有则记 `ENV-BLOCKED`。
