# 通用路径模型（Path Model）

> 调研日期 2026-12-10。本文件判断「把优化对象从 `Node` 抽象成 `Path`」是否合理，并给出改进后的模型。
> 结论均标注证据等级；标「建议设计」的部分是设计提案，不是既有实现。

---

## 1. 现状：PHLOGO 目前只有 Node

`crates/domain/src/node.rs` 的 `NormalizedNode` 是**一个出站端点的身份描述**：
`protocol` / `server` / `port` / `credentials` / `transport` / `tls` / `network_options`，
并通过 `identity_material()` 只对身份字段做哈希（改名不影响身份，改 transport 会影响身份）。

这是一个**单跳、单端点**的模型，它无法表达：

- 一个连接要经过**多个**代理/隧道/中继（A → B → C）；
- 同一个出口节点在**不同入口/不同本地网卡**下质量完全不同；
- 同一条链路对**不同目标**（测速端点 vs 游戏服务器）表现不同；
- 路径的**建立方式**（直连 / 中继 / 打洞失败后的回退）本身是一种质量维度。

因此「从 Node 抽象到 Path」的**方向是正确且必要的**（建议设计）。

---

## 2. 任务书给出的初步模型，以及它缺什么

任务书建议：

```text
Application → Proxy A → Tunnel B → Relay C → Destination
```

这个模型**方向对，但有四处必须补**：

| 缺口 | 为什么必须补 | 证据 |
|---|---|---|
| **① 目标维度** | 同一条路径对测速端点与对游戏服务器可能完全不同（路由策略、对端 QoS、Anycast 落点都不同） | 注意事项 7（任务书）；Xray 的 `probeUrl`/`destination` 与真实业务目标是**两个不同地址**（Released） |
| **② 传输类型** | 同一代理的 TCP 与 UDP 质量可以完全不同；UDP 无内建拥塞控制，且可能被 QoS 降级 | RFC 8085（Standard）；sing-box PR #4398 作者承认「UDP 选择用的是 TCP 样本」（Open PR） |
| **③ 路径元素类型** | 「代理」「隧道」「中继」「本地网卡」的失败模式不同（NAT 穿透失败 ≠ 延迟高 ≠ 吞吐低） | Tailscale 把 direct / peer relay / DERP 当**不同类型**处理（Released） |
| **④ 约束条件** | 源接口（Wi-Fi/蜂窝/以太网）、地址族（IPv4/IPv6）、路由标记会改变可用路径集合 | Tailscale `netcheck` 报告 IPv4/IPv6 能力与 `MappingVariesByDestIP`（Released） |

---

## 3. 建议的路径模型（建议设计）

### 3.1 三层结构

把「路径」拆成三层，避免把静态拓扑与动态观测混在一起：

| 层 | 名称 | 含义 | 变更频率 |
|---|---|---|---|
| L1 | **PathTemplate** | 静态拓扑描述：有序的路径元素（代理/隧道/中继/直连） | 低（配置变化时才变） |
| L2 | **PathInstance** | 具体可用的路径 = PathTemplate × 目标 × 传输类型 × 约束 | 中（目标/网卡变化时变） |
| L3 | **Observation** | 在该实例上的一次或一组测量样本 | 高（每次探测） |

**只有 L2 是决策对象，L3 是决策输入。** 任务书原文把二者混在「Path」一个词里，这是最容易出错的地方：
如果观测与路径不分离，就会出现「同一个 path_id 下混着对不同目标、不同协议的样本」——数值不可比较（见
[NETWORK-MEASUREMENT.md](NETWORK-MEASUREMENT.md) §3 注意事项 9）。

### 3.2 PathInstance 的键（path_id）

```text
path_id = H(
    entry_interface,      // 本地入口：网卡/源地址族（例如 "wifi:ipv4" / "cell:ipv6"）
    elements[],           // 有序路径元素：[{kind, identity_hash}, ...]
    transport,            // tcp | udp | quic
    target_scope,         // 目标范围：具体 endpoint / 目标 ASN+端口 / 目标类别（如 anycast_204）
    constraints[]         // 约束：路由标记、绑定接口、SNI 等
)
```

要点：

1. **`elements[]` 复用 PHLOGO 现有的 identity 机制**：`NormalizedNode::identity_material()` 已经是「只对身份字段哈希」的成熟实现，
   路径元素的身份可以复用同一套指纹逻辑（改名字不改变身份，改 transport 会改变身份）。
2. **`target_scope` 不能省略，但也不能细到每个 IP**：建议分三档——具体 endpoint、ASN+端口、目标类别。
   过细会导致样本永远不足（每个目标都要单独积累），过粗会掩盖差异。
3. **`transport` 必须在键里**：TCP 与 UDP 的质量不可互推（注意事项 6）。
4. **`entry_interface` 必须在键里**：手机在 Wi-Fi 与蜂窝下的同一条代理路径是两条路径。

### 3.3 入口 / 出口 / 中间节点的区别

| 角色 | 对质量的影响 | 需要记录什么 |
|---|---|---|
| **入口**（本地网卡、本地代理客户端） | 决定可用地址族、NAT 行为、上行带宽上限 | 网卡类型、地址族、NAT 映射行为（Tailscale `MappingVariesByDestIP` 是现成参照） |
| **中间节点**（隧道、中继） | 引入额外跳数、可能成为瓶颈或单点故障；协议封装影响 MTU | 元素身份、封装方式（是否 UDP 隧道）、MTU 探测结果 |
| **出口**（最终出站） | 决定到目标的最后一跳质量与对端感知的 IP | 元素身份、出口 IP/ASN（隐私策略下可脱敏） |

### 3.4 路径的「有效性」不是永久的

Tailscale 的 `rebind`（关闭并重绑 UDP socket、重置 DERP 连接）说明：**网络条件变化会让已建立的路径失效或降级**
（Released，源码阅读 2026-12-10）。因此 PathInstance 必须带：

- `valid_since` / `last_validated_at`；
- `validation_state`（未验证 / 已验证 / 已失效）；
- 失效原因（NAT 映射变化、网卡切换、目标不可达……），**与「延迟高」严格区分**。

---

## 4. 与协议标准的关系（避免概念混淆）

| 标准 | 它做的多路径 | 与「PHLOGO 选路径」的关系 |
|---|---|---|
| **MPTCP**（RFC 8684） | 在**一条 TCP 连接内部**使用多个 subflow，可跨路径重传、故障切换 | 需要**通信双方**协商 MP_CAPABLE，否则降级为普通 TCP；路径选择由 path manager（内核或用户态 netlink）决定。**不是**「客户端在多个代理节点间挑一个」 |
| **QUIC**（RFC 9000 §8.2 / §9） | 在**一条 QUIC 连接内部**做路径验证与连接迁移 | 迁移只对该 QUIC 连接有效（靠 connection ID + 每路径验证），**不能迁移普通 TCP 连接**；迁移到新路径后必须重置拥塞控制与 RTT 估计（§9.3） |
| **DPLPMTUD**（RFC 8899） | 探测路径可承载的数据报尺寸 | 对 UDP 隧道与数据报应用有意义（封装会缩小可用 MTU）；ICMP PTB 被过滤时仍有效 |
| **Happy Eyeballs**（RFC 8305） | IPv4/IPv6 竞速建连 | 是**建连策略**（默认 250 ms 竞速间隔），可作为 PHLOGO 在「地址族维度」的推荐依据 |

**关键区分**：MPTCP/QUIC 解决的是「一条连接如何用多条路径」，PHLOGO 解决的是「一条连接该走哪条路径」。
两者不是竞争关系，但**不能互相替代**：PHLOGO 不能靠 QUIC 迁移去搬一个 TCP 连接。

---

## 5. 工作负载（workload）差异

同一路径对不同业务的价值不同，因此**路径评估必须带 workload 语境**：

| workload | 首要指标 | 可容忍 | 不可容忍 |
|---|---|---|---|
| `game_udp`（实时游戏） | 延迟中位数、**突发丢包**、抖动 | 一定带宽上限内的高延迟 | 连续丢包（导致卡顿/回滚） |
| `voice_video`（实时音视频） | 抖动（分位数）、丢包、延迟 | 带宽波动 | 抖动尖峰、突发丢包 |
| `web`（网页浏览） | TTFB、建连成功率 | 短时吞吐波动 | 建连失败 |
| `streaming`（视频流） | **持续吞吐**、丢包 | 中等延迟（有缓冲） | 吞吐塌陷 |
| `download`（大文件） | 持续吞吐、重传率 | 高延迟 | 吞吐塌陷、频繁重传 |

> 这正是「不能提出一个固定权重公式并声称适用于所有应用」的直接理由（任务书 §6）。
> 第一版应实现**少量固定策略**（见 [SELECTION-ALGORITHMS.md](SELECTION-ALGORITHMS.md) §4），而不是一个可调权重的通用评分。

---

## 6. 对初步模型的最终判断

| 问题 | 判断 |
|---|---|
| 「从 Node 抽象到 Path」是否合理 | **合理且必要**（建议设计，依据：现有模型无法表达多跳、目标依赖、传输类型差异） |
| 任务书的 `Application → Proxy A → Tunnel B → Relay C → Destination` 是否够用 | **不够**：缺目标维度、传输类型、路径元素类型、约束（§2） |
| 是否有更好的替代方案 | **有**：三层模型 PathTemplate / PathInstance / Observation（§3.1），并用 `path_id` 把目标与传输类型纳入键 |
| 同一条路径是否可能对不同目的地表现完全不同 | **会**。因此 `target_scope` 必须进键；但为了样本量，建议用「具体 endpoint / ASN+端口 / 目标类别」三档折中 |
| 多跳链路是否值得第一版就做 | **不建议**。第一版先支持「单元素路径（一个出口）」与「入口差异（网卡/地址族）」，多跳编排留到模型验证之后（见 [RECOMMENDATIONS.md](RECOMMENDATIONS.md)） |

---

## 7. 未核实项

- Headscale 的路径/中继模型：**Unverified**（本轮未检索）。
- 主流代理 GUI（如 Clash Verge Rev）是否暴露多跳/链式代理的路径信息：**Unverified**。
- 游戏加速器的多路径聚合是否真的同时使用多条路径：**无实现证据**（仅厂商描述，见 GAME-ACCELERATION.md）。
