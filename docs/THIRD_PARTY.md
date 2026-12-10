# 第三方依赖台账 · Third-Party Inventory

本文件记录裁剪后 workspace 的外部依赖与许可证边界。完整旧产品供应链台账（含 MiaoSpeed/Mihomo/Sub-Store 固定哈希、Apalis/Vben 验证记录）已归档到
[`docs/archive/legacy-product/THIRD_PARTY-ledger.md`](archive/legacy-product/THIRD_PARTY-ledger.md)。

## 保留 workspace 的第三方依赖

| 组件 | 用途 | 许可证 | 是否链接进 workspace |
|---|---|---|---|
| Rust crates（tokio、serde、reqwest、tungstenite、chacha20poly1305、tracing 等） | 各保留 crate 的库依赖，版本见 `Cargo.lock` | 以各 crate 声明为准；`deny.toml` 白名单约束 | 是（Rust 依赖） |

## 可选外部组件（不随 workspace 链接）

| 组件 | 仓库 | 许可证 | 用途 | 是否链接 |
|---|---|---|---|---|
| MiaoSpeed | `AirportR/miaospeed` | AGPL-3.0 | 可选测活服务（WebSocket，进程边界） | 否 |
| Mihomo（MiaoSpeed 依赖） | `MetaCubeX/mihomo`（MiaoSpeed 用 `AirportR/mihomo` fork） | GPL-3.0 | MiaoSpeed 内部代理实现 | 否 |
| VProxy | `mateo-ki/vproxy` | MIT | 解析算法参考/最小移植 | 否（不链接其二进制） |

说明：进程隔离不是许可证豁免；使用 MiaoSpeed/Mihomo 时仍需履行 AGPL/GPL 义务。当前 workspace 默认不启动 MiaoSpeed，也不分发其二进制。
