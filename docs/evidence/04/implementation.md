# 04 实现说明：IPv6 STUN 与 NAT 分类

## 变更

1. `measurement/netmacro/stun.go`
   - `STUNResult` 增加 `Family`（`ipv4`/`ipv6`/`unknown`）与 `IPv6NATClass`（`no_nat`/`nat66`/`unknown`）。
   - `udpSTUNNAT` 输出 `stun.ip_family`；IPv6 时输出 `stun.ipv6_nat_class`。
   - IPv6 分类只在 primary 与 alternate 都成功、且本地源地址已知时计算：
     - 两个 mapped address 都等于本地源地址 → `no_nat`
     - 任一 mapped address 与本地源地址不同 → `nat66`
     - 否则 → `unknown`
   - 无 alternate endpoint 时 `stun.nat_type` 与 `stun.ipv6_nat_class` 都保持 `unknown`（ROADMAP 硬约束）。
   - `classifyMapping` 增加地址族一致性检查，跨族 mapped address 不参与判定。
2. `measurement/defaults/registry.go`
   - 新增矩阵 `STUN_IP_FAMILY`、`STUN_IPV6_NAT_CLASS`。
3. `measurement/netmacro/stun_test.go`
   - `TestDecodeSTUNAddressIPv6`：固定字节 IPv6 XOR-MAPPED-ADDRESS 解码。
   - `TestSTUNIPv6NoNAT` / `TestSTUNIPv6NAT66`：IPv6 loopback 主/备端点，验证两类分类。
   - `TestSTUNIPv6UnknownWithoutAlternateEndpoint`：无 alternate → `nat_type` 与 `ipv6_nat_class` 均 `unknown`。
   - `TestSTUNIPv4FamilyReported`：IPv4 行为不回归，不输出 IPv6 分类。
4. `testing/stun/ipv6_test.go`（`-tags ipv6`）
   - 真实 IPv6 STUN 部署检查，环境变量 `PHLOGO_STUN_V6` / `PHLOGO_STUN_V6_ALT`；无环境时 skip。

## 未做 / 边界

- 本机与 CI 默认套件不依赖真实 IPv6 网络；真实部署结果见 `ipv6-run.md`（若无 IPv6 出口则记 `ENV-BLOCKED`）。
- 本项未引入任何新依赖；IPv6 解析与分类只用标准库。
