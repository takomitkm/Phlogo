# 03 实现说明：QUIC 握手探测（宿主注入）

## 决议执行

按 `00-未完项清单与总则.md` §11.1：**本库不新增 quic-go 依赖**。QUIC 拨号与握手元数据由宿主通过 `engine.PathQUICDialer` 注入；宿主未提供时返回 `engine.ErrCapabilityUnsupported`，测量矩阵状态为 `unsupported`，不伪造成功。

## 变更

1. `engine/contract.go`
   - `CapQUICProbe` 能力位；
   - `QUICProbeRequest`（PathID/Network/Address/ServerName/Timeout）；
   - `QUICHandshakeResult`（Completed/HandshakeDuration/ZeroRTT/Version/RetryReceived/WireBytes）；
   - `QUICFailureKind`（blocked/timeout/certificate/version/other）与 `*QUICProbeError`；
   - `PathQUICDialer` 接口。
2. `measurement/quicprobe`：`quic_probe` 宏
   - 目标先过 `security.Guard`（私网/链路本地/metadata 拒绝）；
   - 无 dialer → `ErrMetricUnsupported`；
   - typed 失败 → `failed` + `quic.failure_kind`；
   - 成功 → `quic.handshake_ok`、`quic.handshake_ms`、`quic.zero_rtt`、`quic.version`、`quic.retry`。
3. `measurement/defaults/registry.go`：注册 `quic_probe` 与矩阵 `QUIC_HANDSHAKE_OK`、`QUIC_HANDSHAKE_MS`、`QUIC_ZERO_RTT`、`QUIC_VERSION`、`QUIC_RETRY`、`QUIC_FAILURE_KIND`，`RequiredCapability="quic_probe"`。
4. `scheduler/scheduler.go`：path 能力映射 + `DialQUIC` 注入（路径 ID 由 Core 填入，宿主不需要信任调用方）。

## 测试

`measurement/quicprobe/quicprobe_test.go`：成功握手元数据、0-RTT 真/假、blocked/timeout/certificate/version 四类失败、缺 dialer unsupported、guard 拒绝且不调用宿主、未完成且无错误按 failed、executor 在缺能力时输出 unsupported。

## 未做 / 边界

- 可选 `quicprobe` build tag 的 quic-go 自实现**未做**（引入依赖与宿主版本冲突风险按决议默认关闭）；真实握手验证需要宿主提供 QUIC 栈，本环境记 `ENV-BLOCKED`。
- 默认 `go test ./...` 不需要网络或 QUIC 服务端。
