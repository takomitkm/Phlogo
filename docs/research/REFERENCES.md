# 证据来源清单（References）

> 调研日期 **2026-12-10**（Asia/Shanghai）。所有版本号、PR/Issue 状态、下载量均为该日期实测值。
> 「获取方式」记录本次调研实际使用的取数路径，便于复核（GitHub REST API 在沙箱内可直连，`git clone` 会超时）。

---

## A. 代理核心（Released）

| # | 来源 | 版本 / 日期 | 获取方式 | 证据等级 |
|---|---|---|---|---|
| A1 | <https://github.com/SagerNet/sing-box> | v1.14.8 / 2026-12-06 | GitHub Releases API | Released |
| A2 | <https://sing-box.sagernet.org/configuration/outbound/urltest/> | 站点当前版 | 官方文档实读 | Released |
| A3 | `common/urltest/urltest.go`、`protocol/group/urltest.go` | 默认分支 `testing` | 源码阅读 2026-12-10 | Released |
| A4 | <https://sing-box.sagernet.org/configuration/experimental/clash-api/> | 站点当前版 | 官方文档实读 | Released |
| A5 | <https://github.com/XTLS/Xray-core> | v26.11.9 / 2026-11-09 | GitHub Releases API | Released |
| A6 | <https://xtls.github.io/config/observatory.html> | 站点当前版 | 官方文档实读 | Released |
| A7 | <https://xtls.github.io/config/routing.html> | 站点当前版 | 官方文档实读 | Released |
| A8 | <https://xtls.github.io/config/policy.html> | 站点当前版 | 官方文档实读 | Released |
| A9 | `app/observatory/observer.go`、`app/observatory/burst/*`、`app/router/strategy_leastload.go`、`app/router/strategy_leastping.go`、`app/router/weight.go` | main | 源码阅读 2026-12-10 | Released |
| A10 | `features/routing/balancer.go`、`main/commands/all/api/balancer_override.go` | main | 源码阅读 2026-12-10 | Released |
| A11 | <https://github.com/MetaCubeX/mihomo> | v1.19.34 / 2026-11-11 | GitHub Releases API | Released |
| A12 | <https://wiki.metacubex.one/en/config/proxy-groups/> | 站点当前版 | 官方文档实读 | Released |
| A13 | <https://wiki.metacubex.one/en/config/proxy-groups/load-balance/> | 站点当前版 | 官方文档实读 | Released |
| A14 | <https://wiki.metacubex.one/api/> | 站点当前版 | 官方文档实读 | Released |
| A15 | `adapter/outboundgroup/*`、`adapter/provider/healthcheck.go` | main | 源码阅读 2026-12-10 | Released |

## B. 提案与讨论（**不得当作可用功能**）

| # | 来源 | 状态（2026-12-10 实测） | 证据等级 |
|---|---|---|---|
| B1 | <https://github.com/SagerNet/sing-box/issues/4397> | open；创建 2026-08-07；更新 2026-10-08 | Discussion / Issue |
| B2 | <https://github.com/SagerNet/sing-box/pull/4398> | **open，merged=false**；`mergeable_state=dirty`；更新 2026-12-07；45 commits | Open PR |
| B3 | sing-box PR #4398 files API（逐文件甄别，功能相关 7 个文件 + 2 个测试文件） | — | Open PR |
| B4 | <https://github.com/SagerNet/sing-box/issues/4436> | open（裸 TCP/UDP RTT 探测请求） | Discussion / Issue |
| B5 | <https://github.com/XTLS/Xray-core/discussions/6752> | open；创建 2026-09-12；1 条评论；0 reactions | Discussion |
| B6 | <https://github.com/MetaCubeX/mihomo/pull/3332> | open（url-test throughput 策略） | Open PR |

## C. 隧道与 VPN（Released）

| # | 来源 | 日期 | 证据等级 |
|---|---|---|---|
| C1 | <https://tailscale.com/docs/reference/connection-types> | 页面标注 Last validated 2026-06-01 | Released |
| C2 | <https://tailscale.com/blog/peer-relays-beta> | 2025-10-29 | Released |
| C3 | <https://tailscale.com/blog/peer-relays-ga> | 2026-02-18 | Released |
| C4 | `wgengine/magicsock`、`net/netcheck/netcheck.go` | main | Released（源码阅读 2026-12-10） |

## D. 测速后端与 Rust 生态（Released）

| # | 来源 | 版本 / 日期 | 证据等级 |
|---|---|---|---|
| D1 | <https://github.com/AirportR/miaospeed>（**主仓库**） | 4.8.0 / 2026-11-20，AGPL-3.0 | Released |
| D2 | <https://github.com/zeward-lee/miaospeed> | v4.7.8-feebox.2 / 2026-11-17，0 star（**个人构建，非主仓库**） | Released |
| D3 | `miaokobot/miaospeed` | 最后 push 2023-03-13（停更） | Released |
| D4 | <https://docs.rs/linkprobe-core/latest/linkprobe_core/> | 0.2.1 / 2026-08-26；下载 60（近期 40）；984 行 | Released |
| D5 | <https://github.com/rtmongold/linkprobe> | 创建 2026-08-15；最后 push 2026-12-02；0 star；Apache-2.0 | Released |

## E. 游戏加速器与专利

| # | 来源 | 日期 | 证据等级 |
|---|---|---|---|
| E1 | ExitLag 官方资料（multipath / multi-internet） | — | Marketing Claim |
| E2 | UU 加速器官网（专利智能选路等） | — | Marketing Claim |
| E3 | GearUP 官网（adaptive multi-route）；运营方 GEARUP PORTAL PTE. LTD.（UEN 202237112N）；华硕路由器内置 GearUP Console Booster | 2024-01-01 起 | Marketing Claim + 部署证据 |
| E4 | LagoFast 官网（multipath） | — | Marketing Claim |
| E5 | WTFast 官网（Patented Gamers Private Network®） | — | Marketing Claim（专利号 Unverified） |
| E6 | **CN120114824A**《游戏加速方法、游戏加速器及存储介质》，清枫(北京)科技有限公司，申请号 202510616478.5 | 申请 2025-05-14 / 公开 2025-06-10 | 专利公开文本 |
| E7 | 《基于强化学习多路径协同的游戏网络加速方法及装置》 | 2025-06-26（称已授权） | 专利（**号未核实**） |
| E8 | 《基于实时网络状态预测的跨境游戏加速稳定方法及装置》 | 2025-07-10 | 专利（**号未核实**） |
| E9 | 《基于流量优先级管理的游戏加速器丢包优化方法及装置》 | 2025-08-11 | 专利（**号未核实**） |

## F. 协议标准与研究（Research / Standard）

| # | 标准 | 本调研用到的部分 |
|---|---|---|
| F1 | [RFC 8684](https://www.rfc-editor.org/rfc/rfc8684.html) MPTCP v1（2020-03，obsoletes 6824） | subflow、MP_CAPABLE/MP_JOIN、ADD_ADDR、DSN/DSS §2.4、MP_PRIO §2.5/§3.3.8、MP_FASTCLOSE §2.6 |
| F2 | [RFC 9000](https://www.rfc-editor.org/rfc/rfc9000.html) QUIC | §8.2 路径验证（PATH_CHALLENGE/RESPONSE，challenge ≥1200 B）、§9 连接迁移（§9.1–§9.5，迁移后重置拥塞控制与 RTT） |
| F3 | [RFC 8899](https://www.rfc-editor.org/rfc/rfc8899.html) DPLPMTUD（2020-09） | 不依赖 ICMP PTB 的 MTU 探测；updates 4821/4960/6951/8085/8261 |
| F4 | [RFC 8305](https://www.rfc-editor.org/rfc/rfc8305.html) Happy Eyeballs v2（2017-12） | 连接尝试间隔默认推荐 250 ms、最小 100 ms、不得 <10 ms、最大 2 s；成功后应取消其他尝试 |
| F5 | [RFC 3550](https://www.rfc-editor.org/rfc/rfc3550.html) RTP | §6.4.1 jitter 平滑算法，原文声明不用于定量 |
| F6 | [RFC 3393](https://www.rfc-editor.org/rfc/rfc3393.html) IPDV | §4.3 百分位、§4.5 ipdv-jitter、§4.6 peak-to-peak |
| F7 | [RFC 3611](https://www.rfc-editor.org/rfc/rfc3611.html) RTCP-XR | §4.7.2 Burst Metrics（Gilbert-Elliott、Gmin、burst/gap density/duration） |
| F8 | [RFC 5905](https://www.rfc-editor.org/rfc/rfc5905.html) NTPv4 | §10 clock filter（EWMA 同族思想） |
| F9 | [RFC 7680](https://www.rfc-editor.org/rfc/rfc7680.html) 单程丢包（obsoletes 2680） | 丢包度量 |
| F10 | [RFC 8446](https://www.rfc-editor.org/rfc/rfc8446.html) TLS 1.3 | §2.3 1-RTT / 0-RTT（PSK）握手 |
| F11 | [RFC 7413](https://www.rfc-editor.org/rfc/rfc7413.html) TCP Fast Open | 建连可省一个 RTT |
| F12 | [RFC 8085](https://www.rfc-editor.org/rfc/rfc8085.html) UDP 使用指南 | UDP 无内建拥塞控制 |
| F13 | [RFC 1812](https://www.rfc-editor.org/rfc/rfc1812.html) IPv4 路由器要求 | §4.3.2 ICMP 错误报文限速 |
| F14 | [RFC 4890](https://www.rfc-editor.org/rfc/rfc4890.html) ICMPv6 过滤建议 | ICMPv6 常被过滤 |
| F15 | [RFC 4787](https://www.rfc-editor.org/rfc/rfc4787.html)（BCP 127）UDP NAT 行为 | §4.1 映射、§5 过滤、§6 hairpinning、REQ-1（EIM） |
| F16 | [RFC 5382](https://www.rfc-editor.org/rfc/rfc5382.html)（BCP 142）TCP NAT 行为 | NAT 行为分类 |
| F17 | [RFC 6888](https://www.rfc-editor.org/rfc/rfc6888.html) CGN | 运营商级 NAT |
| F18 | [RFC 3489](https://www.rfc-editor.org/rfc/rfc3489.html) §5.1 | NAT 四分类的**历史**出处 |
| F19 | [RFC 5780](https://www.rfc-editor.org/rfc/rfc5780.html)（Experimental，updated by 8553） | 现行 NAT 行为发现方法 |
| F20 | [RFC 8489](https://www.rfc-editor.org/rfc/rfc8489.html) STUN、[RFC 8445](https://www.rfc-editor.org/rfc/rfc8445.html) ICE（§2.2/§7） | NAT 穿透与候选路径 |
| F21 | man tcp(7) `tcp_info`；Windows `GetPerTcpConnectionEStats` / `tcpestats.h`；macOS `tcp_connection_info` | 被动重传/RTT 统计接口 |
| F22 | <https://developer.mozilla.org/en-US/docs/Web/API/PerformanceResourceTiming/responseStart>（TTFB 定义） | TTFB = responseStart − requestStart，含 DNS/TCP/TLS |

## G. PHLOGO 本仓库（现状自查）

| # | 位置 | 用途 |
|---|---|---|
| G1 | `crates/domain/src/node.rs`（`NormalizedNode`、`identity_material()`） | 现有 Node 模型 |
| G2 | `crates/checker-miaospeed/src/{types.rs,result.rs}` | 现有测量字段与单位约定（`-1` = 死节点，`0` = 未测速） |
| G3 | `crates/scoring/src/engine.rs`、`docs/scoring.md` | `ewma-v1` 评分 |
| G4 | `crates/distribution/src/subscription.rs`、`docs/distribution.md` | 订阅分发与 A-Res 加权随机 |
| G5 | `migrations/0005_check_results.up.sql`、`0009_subscriptions.up.sql` | 结果与订阅表结构 |
| G6 | `docs/rebuild/01-p0-upstream-verification/p0-02-miaospeed.md` | MiaoSpeed 上游核实记录（pin 4.7.9） |
| G7 | `docs/THIRD_PARTY.md` | 第三方依赖与许可证表述基线 |

---

## H. 未核实清单（集中列出，供后续补证）

| 项 | 状态 | 说明 |
|---|---|---|
| Headscale 的路径/中继模型与接口 | **Unverified** | 本轮未检索 |
| ExitLag / 网易 UU / 腾讯 加速器专利号 | **Unverified** | 官网未给出 |
| WTFast 专利号 | **Unverified** | 官网仅称 Patented |
| 清枫另三件专利的公开号 | **Unverified** | 仅有名称与日期 |
| 任何加速器「会话中途切换路径」的实现语义 | **Unverified** | 无公开资料 |
| 加速器的工程博客 / 白皮书 / 第三方可复现实验 | **Unverified** | 未找到 |
| Xray `app/observatory/command/` 的 gRPC 方法清单 | **Unverified** | 未逐项读取 |
| Xray `leastLoad` 排序键与成本函数的逐行细节 | **Unverified** | 仅源码阅读，未逐行复核 |
| Mihomo `/group/{name}/delay` 路由所在文件 | **Unverified** | 官方 API 文档列出该端点，实现位置未定位 |
| Mihomo 是否存在决策级「最小驻留时间」 | **Unverified** | 未找到 |
| Clash Verge Rev 的接口与集成可能性 | **Unverified** | 未检索 |
| sing-box 是否有面向外部后端的完整管理 API | **Unverified** | 未找到 |
| sing-box Issue #3976（iOS jetsam）具体内容 | **Unverified** | 未读取；PR #4398 正文中的 jetsam 说明是已读到的原话 |
| LibreSpeed / iperf3 / Ookla 是否支持指定代理测量 | **Unverified** | 官方文档未见声明 |
| 不同游戏对乱序/丢包的容忍度量化研究 | **Unverified** | 未找到权威研究 |
| sing-box / Mihomo / Xray 的许可证逐项核实 | **Unverified** | 引用代码前必须以各仓库 LICENSE 为准（MiaoSpeed AGPL-3.0 已核实） |
| 代理测速后端的公开安全研究 | **未检索** | 本轮未做 |
