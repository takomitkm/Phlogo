# 竞品与相邻实现对比（Competitive Landscape）

> 调研日期 2026-12-10。所有版本号为该日期 GitHub Releases API / crates.io API 实测值。
> 本文件只回答「谁已经做了什么、成熟到什么程度」，实现细节见 [EXISTING-IMPLEMENTATIONS.md](EXISTING-IMPLEMENTATIONS.md)。

## 1. 总览对比

| 项目 | 版本 / 日期 | 探测方式 | 决策策略 | 防抖机制 | 被动流量反馈 | 路径抽象 | 外部控制接口 | 证据等级 |
|---|---|---|---|---|---|---|---|---|
| **sing-box** URLTest | v1.14.8 / 2026-12-06 | `HEAD` 到 `url`，计到响应头 | 延迟最小 | `tolerance`（默认 50ms）容差带 + `idle_timeout` 停探测 | 无 | 仅 outbound 组 | Clash API（读延迟历史） | Released |
| **Xray-core** Observatory + Balancer | v26.11.9 / 2026-11-09 | HTTPing（`HEAD`/`GET` 到 `generate_204`） | `random` / `roundRobin` / `leastPing` / `leastLoad` | `maxRTT`、`tolerance`（失败率）、`baselines`（RTT 标准差）、`expected`、`fallbackTag` | 有字节计数（`statsOutbound*`），**无速率** | 仅 outbound | **gRPC `xray api bo` 可强制选择**；无写入观测的接口 | Released |
| **Mihomo** proxy-groups | v1.19.34 / 2026-11-11 | 健康检查 HTTP（`url` + `expected-status`） | `url-test` / `fallback` / `load-balance` / `select` | `tolerance`、`max-failed-times`（默认 5）、`lazy`（默认 true）、`interval`、`timeout` | 无（有 `/traffic`、`/connections` 全局速率） | 仅 proxy | **REST `PUT /proxies/{name}` 可切换**；延迟历史不可读 | Released |
| **Tailscale** | 文档 2026-06-01 校验；Peer Relay 2026-02-18 GA | STUN/ICMP/netcheck + 周期性 ReSTUN | 直连优先 → Peer Relay → DERP | 周期性重试升级、网络变化回退 | 无（有 netcheck 报告） | 有（direct/relay 路径类型） | 控制平面 + 本地 API（未核实） | Released |
| **MiaoSpeed** | 4.8.0 / 2026-11-20 | 经代理出站做延迟/上下行吞吐/解锁测试 | 无（只测不选） | 无 | 无 | 无（节点） | WebSocket 任务协议 | Released |
| **linkprobe-core** | 0.2.1 / 2026-08-26 | LibreSpeed HTTP 或 iperf3 子进程 | 无 | 无 | 无 | 无 | Rust 库 API | Released（但见 §5） |
| **游戏加速器**（ExitLag / UU / GearUP / LagoFast） | 各家 | 未公开（专利描述为探测包 + 丢包率） | 未公开（专利描述为丢包率/多路径权重） | 未公开 | 未公开 | 未公开 | 无 | Marketing Claim + 专利 |
| **Clash Verge Rev** | 未核实 | — | 复用 Mihomo | — | — | — | — | Unverified |

## 2. 代理核心：三个实现的能力与共同缺口

### 2.1 它们已经做得很好的部分

- **探测与选路的闭环是完整的**：三家的「探测 → 记录 → 选择 → 生效」都在核心里跑通，且都提供了容差/阈值类的防抖参数。
- **Xray 的 `leastLoad` 是公开实现里最接近多因子决策的**：它先做硬过滤（存活、`maxRTT`、失败率 `tolerance`），再按
  RTT 标准差 → 平均 RTT → 失败次数 → 样本数的顺序排序，最后在入选集合内**随机**分配（避免所有客户端挤同一节点）。
  这已经包含「过滤 → 排序 → 分散」三段式，是 PHLOGO 决策层可以直接对标的形态（语义见 EXISTING-IMPLEMENTATIONS.md §2）。
- **Mihomo 把「会话稳定性」显式建模了**：`consistent-hashing`（同目标 → 同节点）与 `sticky-sessions`
  （同源 + 同目标 → 同节点，缓存 10 分钟）承认了「节点质量变化不等于每个业务流都该立刻切换」这一事实。
- **sing-box 的 `idle_timeout` 与 Mihomo 的 `lazy`** 都做了「不活跃就不探测」的资源控制。

### 2.2 三个共同缺口（PHLOGO 的机会所在）

| 缺口 | 具体表现 | 证据 |
|---|---|---|
| **只看探测 RTT 单标量** | sing-box 只记录延迟历史；Xray `leastPing` 只比 `Delay`；Mihomo `url-test` 只比 delay | Released（三家源码/文档） |
| **没有被动反馈闭环** | Xray 有出站字节计数器，但只有累计字节、没有速率，也没有任何策略消费它 | Released（`statsOutbound*`） |
| **没有可供外部写入测量结果的接口** | Xray 只能被外部**强制指定**节点（`SetOverrideTarget`）；Mihomo 只能被外部**切换选择**；都没有「喂测量数据」的入口 | Released |

> **关键判断**：三个核心都把「测量」与「决策」焊死在自己的进程里，对外只暴露**结果的控制权**（选择哪条），
> 不暴露**决策的输入权**（这条路径测得怎么样）。这正是外部优选后端（PHLOGO 设想的位置）最缺的那个接口。

### 2.3 仍在提案阶段的能力（**不得当作可用功能**）

| 提案 | 状态 | 内容 |
|---|---|---|
| sing-box PR #4398 / Issue #4397 | **Open，未合并**（PR 最后更新 2026-12-07，`mergeable_state=dirty`） | 可选 `bandwidth_test`：有界 GET 测吞吐，新增 `throughput`、`throughput_with_latency_floor` 策略 |
| Xray discussion #6752 | **Open Discussion**（2026-09-12，1 条评论） | 吞吐探测 + 用真实流量触发重探 + `bestThroughput`/扩展 `leastLoad` + 服务端 `X-Headroom-Mbps` 提示 |
| Mihomo PR #3332 | **Open PR**（2026-10-17） | 为 `url-test` 增加 throughput 策略 |
| sing-box Issue #4436 | **Open Issue**（2026-08-21） | 请求 URLTest 支持裸 TCP/UDP RTT 探测 |

四个提案指向同一件事：**业界已经认识到「探测 RTT ≠ 业务质量」，但都还没有落地**。

## 3. 隧道类：Tailscale 的路径模型值得看，但不可复用

Tailscale 有三类连接：**Direct（UDP 点对点）→ Peer Relay → DERP Relay**，全部 WireGuard 端到端加密，差别在性能而非安全。
选择逻辑是：先经 DERP 交换直连信息 → 尝试 NAT 穿透（STUN + UPnP/NAT-PMP/PCP）→ 成功升级直连；失败尝试 Peer Relay；再不行保持 DERP。
`netcheck` 报告会给出 UDP 可达性、IPv4/IPv6 能力、`MappingVariesByDestIP`（硬 NAT 判据）、UPnP/PMP/PCP 可用性、各 DERP 区域延迟、
Captive Portal 等（来源：官方 connection-types 文档、`net/netcheck/netcheck.go`，Released）。

**可借鉴的**：① 「路径类型」是一等公民（direct vs relay），不是所有候选都可以用同一套指标比较；② NAT 穿透失败是一个**独立的失败原因**，
必须与「延迟高」区分；③ 网络变化（Wi-Fi ↔ 蜂窝）会触发重新评估。

**不可复用的**：Tailscale 的选路与它的**控制平面（协调服务器）+ WireGuard + DISCO/NAT 穿透实现**强耦合，
`magicsock` 按对端维护单一 `bestAddr`，并未提供通用的「候选路径集合 + 优选建议」接口。把它当通用选路库使用不成立。

## 4. 游戏加速器：只有营销话术与专利，没有可复现实现

- **ExitLag**：官网/商店称 "AI-driven multipath technology"、多路径同时发送、Wi-Fi↔移动网络自适应（**Marketing Claim**）。
- **UU 加速器**（网易杭州）：官网称「专利智能选路」「动态多线路加速」「丢包补偿」，**未给出专利号**（**Marketing Claim**）。
- **GearUP**：运营方为 **GEARUP PORTAL PTE. LTD.**（新加坡，UEN 202237112N），**不是腾讯/网易**；官网称 "adaptive multi-route technology"。
  有可查的第三方部署证据：华硕路由器内置 GearUP Console Booster（2024-01-01 起）。
- **LagoFast**：官网称 multipath connections、一条路径被封时切换（**Marketing Claim**）。
- **WTFast**：官网称 "Patented Gamers Private Network®"，**未找到对应专利号**（**Unverified**）。

**唯一有号可查的专利**：**CN120114824A**《游戏加速方法、游戏加速器及存储介质》，申请人 **清枫(北京)科技有限公司（小黑盒加速器）**，
申请号 202510616478.5，申请日 2025-05-14，公开日 2025-06-10。核心：按探测周期向加速节点群组发探测包，计算各节点
**当前周期与下一周期丢包率**，据此确定目标传输路径与传输方式。同申请人另有《基于强化学习多路径协同的游戏网络加速方法及装置》
（2025-06-26，已授权）：固定长度分片 + 连续序号 + FEC 纠错组标识 + 冗余分片，以**丢包率预测**作为强化学习状态输入，
计算 ≥2 个代理节点的路径权重（后三件专利号未核实）。

> 结论：加速器行业确实在做「丢包率驱动的多路径选路」，但**没有公开白皮书、工程博客或可复现实验**。
> 任何把营销描述当作算法的做法都不成立。详见 [GAME-ACCELERATION.md](GAME-ACCELERATION.md)。

## 5. 测速后端：MiaoSpeed 是「测量执行器」，不是优选后端

**MiaoSpeed 主仓库是 `AirportR/miaospeed`**（AGPL-3.0，Go，4.8.0 / 2026-11-20，128 star）。注意：
用户线索中的 `zeward-lee/miaospeed` 是**个人构建**（v4.7.8-feebox.2，2026-11-17，0 star），**不是主仓库**；
上游 `miaokobot/miaospeed` 已停更（最后 push 2023-03-13）。

逐项判断它解决了什么：

| 能力 | 是否解决 | 说明 |
|---|---|---|
| 远程测速服务 | **是** | WebSocket 全双工、多客户端并发、token 签名、支持反向连接 |
| 本机真实路径测量 | **部分** | 测的是**测速后端主机**经代理出站到目标的路径，不是终端用户设备到目标的路径 |
| 测量数据存储 | **否** | 结果经 ws 回传，不做持久化 |
| 路径决策 | **否** | 只测不选 |
| 路径切换执行 | **否** | 不做 |

**linkprobe-core 确实存在，但不适合采用**：`0.2.1`（2026-08-26 创建，**唯一版本**），总下载 **60** 次（近期 40），
984 行代码 / 11 个文件，MIT OR Apache-2.0，仓库 `github.com/rtmongold/linkprobe`（0 star，最后 push 2026-12-02）。
`MeasurementEngine` 抽象为「对 Server 跑 latency/download/upload/可选 packet-loss」，后端只有 `LibreSpeedEngine`（出站 HTTPS）
与 `Iperf3Engine`（要求 PATH 有 iperf3），**所有引擎同步阻塞**，**源码中没有任何代理/隧道支持**。
→ 可作为「测量后端应有哪几个字段」的参照，**不能作为依赖引入**。

LibreSpeed / iperf3 / Ookla 三方均**没有**「指定代理或隧道」的内建参数；能否测代理路径取决于系统/路由层是否把流量导入隧道（**Unverified**）。

## 6. 成熟度排序（回答「现在有哪些真正成熟的优选实现」）

| 档位 | 实现 | 理由 |
|---|---|---|
| **成熟、可生产使用** | sing-box URLTest、Xray Observatory+Balancer、Mihomo proxy-groups | 有发布版本、有文档、有源码、被大规模部署 |
| **成熟但领域专用** | Tailscale 路径选择 | 工程完备，但与自身控制平面/WireGuard 强耦合，不可移植 |
| **可用但定位不同** | MiaoSpeed | 是测量执行器，不是优选后端 |
| **不可用（成熟度不足）** | linkprobe-core | 单版本、60 次下载、0 star、无代理支持 |
| **无实现证据** | 全部游戏加速器 | 只有营销话术与（部分）专利 |

**没有任何一个项目提供「通用优选后端」这一层。** 这是本调研最重要的负面结论。
