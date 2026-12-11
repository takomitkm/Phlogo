# 用户级真实代理测试（校机 + 102，2026-12-11）

## 构建来源

- 全部测试二进制来自 GitHub Actions `E2E build` run `48670576469`（提交 `4b5fa8b`），未在本机编译。
- Artifact：`phlogo-e2e-bundle`（163,569,463 bytes）；二进制 `tool_version=4b5fa8bf387b7aecd93b8022b1ea6719db2df552`。
- 真实代理配置：使用 102 上运行中的 Mihomo 配置（52 个真实代理，3 个组：select / url-test / fallback）的派生块格式副本。配置只存在于测试机临时目录与本地临时目录，**未提交到仓库、未上传 GitHub**；测试后清理。

## 102（Debian 13，`debian-h61`）

| 项目 | 结果 |
|---|---|
| `phlogo-e2e`（Mihomo v1.19.32，52 代理，6 节点） | 成功；`restored=true`；推荐 `node-05`（policy `general-vpn-v1`，初始选择）；node-03/04 `missing metric rtt.p50_ms` 被排除 |
| 直连出口 vs 代理出口 | 直连 `94.177.131.x`；实测代理出口 `95.85.94.x` / `54.46.32.x` / `16.106.80.x`（与直连不同，证明流量经过代理） |
| `multihop-linux.test` | 2/2 PASS（假 dialer，链序与 provenance） |
| `stun-ipv6-linux.test` | SKIP（无 `PHLOGO_STUN_V6`；本机无全局 IPv6） |
| `pmtu-linux.test`（user namespace，veth MTU 1300） | PASS；`PayloadBytes=1272 MTUBytes=1300 Rounds=9` |

## 校机（Windows 11，`WIN11-HV1`）

| 项目 | 结果 |
|---|---|
| `phlogo-e2e`（Mihomo v1.19.34，同一真实配置，6 节点） | 成功；`restored=true`；推荐 `node-02`；node-03/04 `missing metric rtt.p50_ms` 被排除 |
| 直连出口 vs 代理出口 | 直连 `183.11.219.30`；实测代理出口 `85.234.83.x` / `95.85.94.x` / `18.162.94.x` / `16.106.80.x`（与直连不同） |
| `multihop-windows.test.exe` | 2/2 PASS |
| `stun-ipv6-windows.test.exe` | SKIP（无 `PHLOGO_STUN_V6`；本机无全局 IPv6） |

## 未验证 / 环境限制

- **IPv6 STUN 真实部署：ENV-BLOCKED**：校机与 102 均无全局 IPv6 地址/路由，只有 `fe80::` 链路本地与 `::1`；见 `docs/evidence/04/ipv6-run.md`。
- **PMTU 真实瓶颈**：只在 102 的 user namespace + veth 上验证（MTU 1300）；校机 Windows 未做等价验证。
- **QUIC 真实握手**：需要宿主提供 `PathQUICDialer`；本仓库无 QUIC 栈，未做真实握手（`ENV-BLOCKED`，契约与失败分类由单测覆盖）。
- **低功耗真机**：无 Android/iOS 宿主上报，`ENV-BLOCKED`（档位逻辑由注入测试覆盖）。
- **多跳真实链**：按用户决议仅 fake dialer 内部测试，不做真实链级拨号。

## 清理

- 校机：删除 `D:\yzd\phlogo-e2e\config\mihomo-real.yaml` 与 `run\derived.yaml`（进入回收站）；其余测试日志保留但不含凭据。
- 102：删除 `/tmp/phlogo-user/mihomo-block.yaml`、`/tmp/phlogo-e2e-user/`（含派生配置）。
- 本地：删除 `.tmp/phlogo-user-test/mihomo-real-102.yaml`、`mihomo-block-102.yaml` 与整个临时目录（进回收站）。
