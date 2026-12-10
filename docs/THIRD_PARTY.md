# 第三方依赖台账 · Third-Party Inventory

当前 Phlogo Core 只使用 Go 标准库 + 一个外部模块：

| 模块 | 用途 | 许可证 |
|---|---|---|
| `github.com/google/uuid` | 稳定 Node ID / UUID 类型 | BSD-3-Clause |

Go 标准库（`net`、`net/http`、`crypto/sha256`、`encoding/json` 等）随 Go 工具链提供，无额外供应商依赖。

历史 Rust/Go 移植阶段的依赖记录见
[`docs/archive/legacy-product/THIRD_PARTY-ledger.md`](archive/legacy-product/THIRD_PARTY-ledger.md)
与 `rust-core` 分支；当前 Core 不链接 MiaoSpeed、Mihomo、Xray 或 sing-box。

MiaoSpeed 只作为测量语义参考，详见 [LICENSING](architecture/LICENSING.md) 与
[REFERENCE-RESEARCH](architecture/REFERENCE-RESEARCH.md)。
