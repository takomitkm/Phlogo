# 04 IPv6 真实部署验证

## 结论：ENV-BLOCKED（两台执行机均无全局 IPv6 出口）

- 执行日期：2026-12-11
- 执行机：
  - 校机 `WIN11-HV1`（Windows 11）：`ipconfig | findstr IPv6` 仅有链路本地 `fe80::…` 地址；`curl -6` 无可用全局出口。
  - 102（Debian 13，`debian-h61`）：`ip -6 addr` 仅有 `::1/128` 与 `fe80::/64`；`ip -6 route` 仅有 `fe80::/64`；无全局 IPv6 路由。
- 因此无法执行“真实 IPv6 STUN 服务器 + alternate endpoint”的部署验证；按计划记 `ENV-BLOCKED`，不把 loopback/单测结果写成部署验证。

## 已完成的替代验证

- 离线 IPv6 XOR-MAPPED-ADDRESS 解码：`TestDecodeSTUNAddressIPv6`。
- IPv6 loopback 分类：`TestSTUNIPv6NoNAT`、`TestSTUNIPv6NAT66`、`TestSTUNIPv6UnknownWithoutAlternateEndpoint`。
- 编译产物：Actions bundle 内的 `stun-ipv6-linux.test` / `stun-ipv6-windows.test.exe` 已在校机与 102 上执行；无 `PHLOGO_STUN_V6` 环境时按设计 skip（见 `docs/evidence/user-tests-2026-12-11.md`）。

## 下次执行条件

一条真实 IPv6 出口（≥1 个全局 IPv6 地址与路由）+ 支持 IPv6 的 STUN 服务器；若有 alternate endpoint，可验证 `no_nat`/`nat66` 分类，否则验证 `unknown` 约束。命令：

```bash
PHLOGO_STUN_V6='[2001:db8::1]:3478' PHLOGO_STUN_V6_ALT='[2001:db8::2]:3478' ./stun-ipv6-linux.test -test.v
```
