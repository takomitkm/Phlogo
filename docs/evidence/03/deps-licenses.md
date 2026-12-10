# 03 依赖与许可证审查（结论：不新增依赖）

| 字段 | 内容 |
|---|---|
| module | `github.com/quic-go/quic-go`（候选，未引入） |
| version | —（未写入 `go.mod`） |
| license | MIT（上游仓库 LICENSE；未使用该依赖，故不产生分发义务） |
| license_source | https://github.com/quic-go/quic-go/blob/master/LICENSE |
| purpose | 可选 `quicprobe` build tag 的自带 QUIC 栈（未实现） |
| replaceable | 是：宿主注入 `engine.PathQUICDialer`，Core 零 QUIC 依赖 |
| host_conflict | 宿主（mihomo/sing-box）可能已依赖 quic-go；本库不引入即可避免版本顶替 |
| conclusion | 不引入（允许的宽松许可证，但按用户决议默认不使用） |
| evidence | `docs/evidence/03/implementation.md`、`go.mod` 无 quic-go |
| review_date | 2026-12-11 |

## 理由

Go module 只能选定一个 quic-go 版本，本库引入会顶掉宿主版本并改变宿主行为；双栈还会抢 UDP 端口与 CPU、污染测速结果。故默认路径只用宿主注入接口，缺失即 `unsupported`。
