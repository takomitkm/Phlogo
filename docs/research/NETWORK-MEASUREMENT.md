# 网络测量：逐指标方法、局限与数据结构（Network Measurement）

> 调研日期 2026-12-10。标准类结论给出 RFC 与章节号；实现类结论给出项目与版本；**设计建议**单独标注为「建议设计」。
> 本文件回答「每个指标怎么测、能代表什么、不能代表什么」，并给出 PHLOGO 应采用的测量数据结构。

---

## 1. 指标逐项分析

| 指标 | 怎么测（可行手段） | 能代表什么 | 关键局限 | 证据 |
|---|---|---|---|---|
| **Availability** | 完成一次完整应用层交互（HTTP 请求拿到 2xx/204）；或传输层握手成功 | 「此刻该路径能完成一次真实交互」 | 单包/单次握手可达**不足以**判定可用（可能偶发，也可能被中间盒伪造）；应区分「探测失败」与「目标拒绝」 | RFC 9000 §8.2 的路径验证本身就是一次挑战-应答（Standard） |
| **DNS** | 独立计时一次解析（system resolver 或指定 DoH/DoU） | 解析耗时、解析失败率 | TTFB 等复合指标会把 DNS 混进总时长，掩盖根因；DNS 结果受缓存影响，冷/热解析差异大 | MDN TTFB 定义（Released）；独立测量为**建议设计** |
| **TCP Connect** | SYN → SYN/ACK → ACK 完成耗时 | 到目标的 L3/L4 可达性与 RTT 的近似 | 含内核/应用栈处理；受 SYN backlog、TCP Fast Open（RFC 7413，可省一个 RTT）影响；**不代表应用可用** | RFC 7413（Standard） |
| **TLS / QUIC 握手** | 记录握手完成耗时与失败率 | 证书链、协议协商、中间盒干扰、SNI 阻断 | TLS 1.3 常规 1-RTT、PSK 可 0-RTT（early data，安全性更弱且可重放），两者不可混入同一均值；QUIC 握手还包含传输层参数协商 | RFC 8446 §2.3（Standard） |
| **RTT** | ICMP echo / TCP 握手 / HTTP 请求往返 | 路径的往返延迟下界 | **主动探测 RTT ≠ 业务 RTT**：不含应用处理、TLS、排队、拥塞窗口增长；报文大小与优先级也不同 | Standard + 推断 |
| **TTFB** | `responseStart − requestStart` | 用户感知的首字节时间 | 定义上**包含** DNS + TCP + TLS 握手；不拆分阶段就无法定位瓶颈；受服务端与缓存影响 | MDN（Released） |
| **Jitter** | 相邻样本延迟差（ipdv）或到达间隔的平滑偏差 | 实时流（语音/游戏）的稳定性 | 均值对离群不稳健；RFC 3550 的平滑算法原文声明该字段「不用于定量」；实时流适合平滑均值，SLA 更适合分位数 | RFC 3550 §6.4.1、RFC 3393 §4.3/§4.5/§4.6（Standard） |
| **Packet Loss** | 序列号/时间戳配对统计（应用层或传输层） | 丢包率 | **不能用 ICMP 无响应推断**：ICMP 错误报文被要求限速（RFC 1812 §4.3.2），ICMPv6 常被过滤（RFC 4890）；UDP 无内建拥塞控制（RFC 8085） | Standard |
| **Burst Loss** | 连续丢包长度分布；或按 RFC 3611 §4.7.2 的 Gmin 定义统计 burst/gap density、duration | 突发性丢包（对游戏/语音致命） | 需要足够高的采样密度；平均丢包率相同的两条路径，突发分布可能完全不同 | RFC 3611 §4.7.2（Gilbert-Elliott 两状态模型）（Standard） |
| **Throughput** | 有界下载（字节上限）或限时下载 | 该路径在**探测条件下**的持续传输能力 | 小请求测不出持续吞吐（未离开慢启动，受初始 cwnd 与 BDP 限制）；单流受 BDP 与拥塞算法限制；多流并行会互相抢带宽；CUBIC/BBR 对 RTT/丢包反应不同；**探测本身消耗带宽** | Standard + sing-box PR #4398 设计（Open PR） |
| **Retransmission** | Linux `TCP_INFO`（`tcpi_retrans`/`tcpi_total_retrans`）；Windows `GetPerTcpConnectionEStats`；macOS `tcp_connection_info` | 链路质量的被动证据 | 含 spurious retrans；跨内核版本语义有差异；接口不可移植；**只有本地视角** | man tcp(7)、Apple `tcp_connection_info`（Research/Standard） |
| **Passive Feedback** | 从宿主取真实业务的字节/连接统计换算速率与失败率 | 真实用户体验的直接证据 | 需要宿主配合暴露统计；**只有累计字节时无法直接得到速率**（要自己差分采样）；受业务流量本身波动影响 | Xray `statsOutbound*`（Released）、Mihomo `/traffic`（Released） |
| **MTU** | 递增尺寸探测（DPLPMTUD） | 路径可承载的最大数据报尺寸 | 仅在路径 MTU 可能小于默认值、出现大包黑洞、或走 UDP/QUIC 隧道时才需要；ICMP PTB 被过滤时 PLPMTUD 仍有效 | RFC 8899（Standard） |

---

## 2. 探测方式的差异（为什么不能混用）

| 方式 | 测到的是什么 | 偏差来源 |
|---|---|---|
| **ICMP** | 网络层可达性与 RTT | ICMP 错误报文被要求限速（RFC 1812 §4.3.2）；ICMPv6 常被防火墙过滤（RFC 4890）→ **ICMP 不通不代表 TCP/UDP 不通** |
| **TCP** | 传输层可达性与握手 RTT | 含内核处理；受 SYN backlog、TFO 影响；**不能代表 UDP 质量** |
| **UDP / QUIC** | 数据报可达性与 RTT | 部分网络对 UDP/QUIC 降级或封堵；UDP 无内建拥塞控制（RFC 8085） |
| **HTTP(S)** | 端到端应用质量（含 DNS+TLS+服务端） | 受服务端性能、CDN、缓存影响；**最接近用户体验但最难归因** |

---

## 3. 逐条回应任务书列出的 9 条注意事项

| # | 注意事项 | 调研结论 |
|---|---|---|
| 1 | 服务器端测量无法代替用户端真实网络环境测量 | **成立**。MiaoSpeed 测的是**测速后端主机**经代理出站到目标的路径（Released，其仓库 README 与协议），与终端用户到目标的路径不是同一条。PHLOGO 的既有 `checker-miaospeed` 属于这一类。 |
| 2 | 延迟测试与吞吐测试不是同一件事 | **成立且已有实证**。Xray discussion #6752 的案例：探测 204 在 100–300 ms 正常返回，实际吞吐塌到约 1 Mbit/s（**Discussion，非复现实验**）。sing-box PR #4398 的立论同样基于此。 |
| 3 | 小型 HTTP 请求可能测不出持续吞吐能力 | **成立**。小请求在慢启动阶段就结束了（未离开初始 cwnd 与 BDP 限制）。sing-box PR #4398 明确承认「几百 KiB 的上限会让快路径被低估」，但认为**用于排序足够**（成形路径与未成形路径的比值在早期就很大）。 |
| 4 | 主动测速本身消耗带宽，不能无限制测试 | **成立**。可用的控制手段（有 Released 实现支撑）：① 字节上限 + 到限即取消（PR #4398）；② 独立节奏（PR #4398 默认 5× 延迟间隔）与低并发（并发 2）；③ 空闲挂起（sing-box `idle_timeout`、Mihomo `lazy`、Xray `interval×sampling` 周期）；④ 只对 RTT 前 N 名做吞吐探测（#6752 提案）。 |
| 5 | ICMP 不通不代表 TCP 或 UDP 不通 | **成立**（RFC 1812 §4.3.2、RFC 4890）。因此可用性判定**不应**以 ICMP 为准。 |
| 6 | TCP 测得的质量不一定代表 UDP 游戏流量 | **成立**。协议不同（UDP 无内建拥塞控制，RFC 8085）、QoS 处理不同。**sing-box PR #4398 自己承认了这个缺口**：TCP 与 UDP 分开选择，但只有一个走 TCP 的探测，因此 UDP 选择实际用的是 TCP 样本（Open PR 作者自述）。 |
| 7 | 测速服务器与真实目标服务器路径不同，测量结果可能不一致 | **成立**。这也是「必须把目标地址放进路径键」的直接理由（见 [PATH-MODEL.md](PATH-MODEL.md) §3）。 |
| 8 | 不能把未知指标直接当成 0，也不能把未测量当成健康 | **成立，且有反例**：Xray 的 `random`/`roundRobin` 在启用观测站时会「**没有观测数据的假设存活**」（官方文档原话），这是明确的「未测量当成健康」。PHLOGO 现有代码用 `-1` 表示死节点、`0` 表示未测速（`crates/checker-miaospeed/src/result.rs` 的单位约定），已经是把「未知」与「数值」分开的雏形。 |
| 9 | 不同协议和不同测试端点的指标未必具有直接可比性 | **成立**。不同探测方式（§2）、不同目标、不同协议的数值不可直接比较，**必须随指标一起携带来源元数据**（§4）。 |

---

## 4. 建议的数据结构（建议设计）

任务书要求「一个能够表达指标来源、测量时间、探测方式、目标、协议和置信度的数据结构」。以下为**建议设计**（非既有实现）：

### 4.1 单条测量样本（MetricSample）

```jsonc
{
  "metric": "rtt",              // 指标名：rtt | jitter | loss | burst_loss | throughput | ttfb | dns | tcp_connect | tls_handshake | retrans
  "value": 42.5,                 // 数值；null 表示未知（禁止用 0 表示未知）
  "unit": "ms",                  // ms | kbps | ratio | count | bytes
  "stat": "p50",                 // 该数值的统计口径：instant | mean | median | p50 | p95 | p99 | max
  "window": { "samples": 12, "from": "2026-12-10T08:00:00Z", "to": "2026-12-10T08:05:00Z" },

  "source": {
    "kind": "active_probe",      // active_probe | passive_flow | host_reported | remote_checker
    "probe": "http",             // icmp | tcp | udp | http | quic | host_stats
    "observer": "local",         // local = 用户设备本机；remote:<id> = 远端测速节点
    "implementation": "phlogo-probe/0.1"
  },
  "target": {
    "kind": "endpoint",          // endpoint | anycast_204 | speedtest | game_server
    "host": "1.2.3.4",           // 允许为 null（若隐私策略要求脱敏）
    "port": 443,
    "protocol": "tcp",           // tcp | udp | quic
    "app_protocol": "tls",       // tls | http | quic | none
    "asn": null, "country": null
  },
  "path_id": "p_7f3a...",        // 见 PATH-MODEL.md；路径标识必须包含目标维度

  "quality": {
    "confidence": 0.72,          // 0..1：样本量、探测成功率、探测方式与业务的匹配度共同决定
    "reason": ["small_sample", "probe_mismatch_udp"],  // 置信度不足的原因，可审计
    "measured": true,            // false = 未测量（区别于「测得为 0」）
    "stale": false               // 超过该指标的时效阈值
  },
  "ts": "2026-12-10T08:05:00Z"
}
```

设计要点（每条都对应上文的局限）：

1. **`value: null` + `measured: false`** 表示未知，**禁止**用 `0` 表示未知（对应注意事项 8）。
2. **`stat` + `window`** 必须随数值携带：没有统计口径与窗口的「延迟」无法比较（对应注意事项 9）。
3. **`source.probe` 与 `target.protocol` 分离**：能表达「用 TCP 探测但业务是 UDP」这种不匹配，从而给出低置信度（对应注意事项 6）。
4. **`observer` 区分 local 与 remote**：`remote` 的测量不能当作本机路径质量（对应注意事项 1）。
5. **`confidence` 可解释**：用 `reason` 数组列出降权原因，便于宿主与用户审计，也避免「看起来有数就是可信」。
6. **`path_id` 必须包含目标维度**：同一出口对不同目标的表现可能完全不同（对应注意事项 7，详见 PATH-MODEL.md）。
7. **`stale` 显式标记**：过期样本可以参与长期统计，但不得参与实时选择。

### 4.2 路径测量汇总（PathMeasurement）

```jsonc
{
  "path_id": "p_7f3a...",
  "path_signature": ["proxy:A", "tunnel:B", "relay:C"],   // 有序路径元素
  "target": { "host": "game.example.com", "port": 27015, "protocol": "udp" },
  "workload": "game_udp",        // 见 SELECTION-ALGORITHMS.md
  "availability": { "probe_ok": true, "last_ok_ts": "...", "consecutive_fail": 0 },
  "metrics": [ /* MetricSample[] */ ],
  "decision": {
    "eligible": true,
    "excluded_by": [],           // 例：["max_rtt", "min_throughput"]
    "rank_key": ["p50_rtt", "p95_jitter"],  // 使用的排序键，便于复现
    "hysteresis_state": "incumbent"         // incumbent | challenger | probation
  }
}
```

---

## 5. 哪些指标适合实时选择、哪些只适合长期统计

| 用途 | 指标 | 理由 |
|---|---|---|
| **适合实时选择** | Availability、TCP/QUIC 握手成功、RTT（分位数）、短窗 Jitter、被动速率（有宿主统计时） | 变化快、与业务体验直接相关、探测成本可控 |
| **只适合长期统计** | Throughput（持续吞吐能力）、Retransmission、Burst Loss、MTU、DNS | 测量成本高（吞吐消耗带宽、MTU 探测有风险）、变化慢、需要足够样本才有意义 |
| **两者都用** | Packet Loss | 短窗用于故障判定，长窗用于质量画像 |

> **设计原则**：实时选择只用「低成本 + 高时效」指标；高成本指标用于**周期性重评估与画像**，
> 其结果通过「约束过滤」（例如 `min_throughput`）间接影响实时选择，而不是直接参与逐次比较。

---

## 6. 已知未核实项

- LibreSpeed / iperf3 / Ookla 官方是否声明支持「指定代理/隧道」的端到端测量：**Unverified**（官方文档未见相关声明）。
- Xray `app/observatory/command/` 的 gRPC 方法清单：**Unverified**。
- sing-box 现有实现中延迟历史的持久化行为（重启后是否保留）：**Unverified**。
