# 第三方依赖台账 · Third-Party Inventory

本文件记录当前 Go workspace 的第三方依赖与许可证边界。旧产品供应链台账（MiaoSpeed/Mihomo/Sub-Store 固定哈希等）已归档到
[`docs/archive/legacy-product/THIRD_PARTY-ledger.md`](archive/legacy-product/THIRD_PARTY-ledger.md)。

## Go module dependencies

| 模块 | 用途 | 许可证 |
|---|---|---|
| `github.com/google/uuid` | UUID 类型/生成 | BSD-3-Clause |
| `github.com/gorilla/websocket` | MiaoSpeed WebSocket 客户端/测试 mock | BSD-2-Clause |
| `golang.org/x/crypto` | XChaCha20-Poly1305（`chacha20poly1305`） | BSD-3-Clause |
| `gopkg.in/yaml.v3` | Clash YAML 解析 | MIT / Apache-2.0 |

版本以 `go.mod` / `go.sum` 为准；`go mod tidy` 生成完整校验。

## 可选外部组件（不随 workspace 链接）

| 组件 | 仓库 | 许可证 | 用途 | 是否链接 |
|---|---|---|---|---|
| MiaoSpeed | `AirportR/miaospeed` | AGPL-3.0 | 可选测活服务（WebSocket，进程边界） | 否 |
| Mihomo（MiaoSpeed 依赖） | `MetaCubeX/mihomo` | GPL-3.0 | MiaoSpeed 内部代理实现 | 否 |
| VProxy | `mateo-ki/vproxy` | MIT | 解析算法参考/最小移植 | 否 |

说明：进程隔离不是许可证豁免；使用 MiaoSpeed/Mihomo 时仍需履行 AGPL/GPL 义务。当前 workspace 默认不启动 MiaoSpeed，也不分发其二进制。
