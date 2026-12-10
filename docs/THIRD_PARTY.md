# 第三方依赖台账 · Third-Party Inventory

> 状态：当前实现
> 证据基准：working tree 2026-12-11

当前 PhlogoGnosis Core 只使用 Go 标准库 + 一个外部模块：

| 模块 | 版本 | 用途 | 许可证 | 备注 |
|---|---|---|---|---|
| `github.com/google/uuid` | v1.6.0 | UUIDv5 path/node ID、随机推荐记录 ID | BSD-3-Clause | 唯一直接依赖 |

Go 标准库（`net`、`net/http`、`net/http/httptrace`、`crypto/sha256`、`crypto/tls`、`encoding/json`、`log/slog` 等）随 Go 工具链提供，无额外供应商依赖。

## 本次改造新增依赖

无。路径模型、决策引擎、STUN/NAT、预算、安全校验均使用标准库实现；未引入数据库、消息队列、代理内核、Web 框架、RPC 框架、WASM 运行时或 PQC 库。

## 外部参考（非代码依赖，未链接）

| 来源 | 关系 | 许可证状态 |
|---|---|---|
| MiaoSpeed | 仅测量语义/指标名参考；未链接代码，未实现其 WebSocket 协议 | AGPL-3.0（已核实，见 `docs/research/RECOMMENDATIONS.md`） |
| sing-box / Mihomo / Xray | `docs/research/` 中的设计参考（含 Open PR / Discussion 引用）；未链接代码 | 本次未逐项核实（未链接，不产生分发义务） |
| Tailscale netcheck | 设计参考；未链接代码 | 未核实（仅文档引用） |
| Mihomo v1.19.34 | 仅用于真实代理 E2E 验证；由 `.github/workflows/e2e-build.yml` 下载并随测试 artifact 分发，未链接进 Core | GPL-3.0（上游项目；测试用途） |
| sing-box v1.14.8 | 真实代理 E2E 的第二个核；由 Actions workflow 下载并随测试 artifact 分发，未链接进 Core | GPL-3.0（上游 LICENSE 已核对） |
| Xray v26.11.9 | 真实代理 E2E 的第三个核；由 Actions workflow 下载并随测试 artifact 分发，未链接进 Core | MPL-2.0（上游 LICENSE 随 bundle 分发） |
| Sub-Store / sub-store-convert | 旧分支旁挂转换工具（commit 44341ec），本轮用于把真实 Mihomo YAML 转成 sing-box outbounds 与 Xray `v2ray` URI 列表；未链接进 Core | AGPL-3.0（bundle vendor 了 Sub-Store） |

调研材料本身以文档形式存放于 `docs/research/`，不参与编译。引用时保留其原始证据等级；`Open PR` / `Discussion-Issue` / `Marketing Claim` 不作为能力声明。

## 历史记录

历史 Rust/Go 移植阶段的依赖记录见
[`docs/archive/legacy-product/THIRD_PARTY-ledger.md`](archive/legacy-product/THIRD_PARTY-ledger.md)
与 `rust-core` 分支；当前 Core 不链接 MiaoSpeed、Mihomo、Xray 或 sing-box。

MiaoSpeed 只作为测量语义参考，详见 [LICENSING](architecture/LICENSING.md) 与
[REFERENCE-RESEARCH](architecture/REFERENCE-RESEARCH.md)。

## 复核命令

```bash
go list -m all
go mod why -m all
go list -deps ./... | sort -u
```