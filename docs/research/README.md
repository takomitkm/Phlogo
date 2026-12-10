# PHLOGO 通用网络路径优选后端 · 技术调研

> **调研完成日期：2026-12-10**（Asia/Shanghai）。文中所有版本号、PR 状态、下载量、日期均为该日期实测值。
> 本目录只含调研、源码分析与设计结论，**不含任何 PHLOGO 代码改动**（按任务执行边界要求）。

## 调研背景

PHLOGO（本仓库 `Phlogo Gnosis`）当前是一条**订阅生产流水线**：抓取订阅源 → 解析去重 → 经 MiaoSpeed 远程测活 →
EWMA 评分 → 按地区/评分筛选 → 输出 Clash / sing-box / Base64 订阅。它的测量对象是**节点**（`crates/domain/src/node.rs`
的 `NormalizedNode`），决策依据是**单条 EWMA 分数**，交付形态是**静态订阅文件**——宿主（Clash/sing-box 等）拿到订阅后自行决定怎么用。

本次调研的目标是评估 PHLOGO 转型为**通用网络路径测量与优选后端**的可行性：让代理核心、代理 GUI、游戏加速器、
隧道软件、网络应用都能向 PHLOGO 提供候选路径，并由 PHLOGO 返回测量结果与优选建议。

## 证据等级约定

全文（含 `REFERENCES.md`）统一使用以下标签，**不得混用**：

| 标签 | 含义 |
|---|---|
| **Released** | 已在正式发布版本中可用，可被外部观察或配置 |
| **Merged** | 已合并进主分支，可能尚未进入 release |
| **Open PR** | 已提交、未合并的实现提案（**不能当作可用功能**） |
| **Discussion / Issue** | 需求提案或讨论，无对应实现 |
| **Research / Standard** | RFC、内核文档、平台 API 文档等标准类来源 |
| **Marketing Claim** | 厂商宣传，缺少可核实的实现证据 |
| **Unverified** | 本次未能核实，文中显式标注 |

## 文档索引

| 文档 | 内容 | 一句话结论 |
|---|---|---|
| [COMPETITIVE-LANDSCAPE.md](COMPETITIVE-LANDSCAPE.md) | 代理核心 / 隧道 / 加速器 / 测速后端的功能对比 | 主流实现都停在「单标量探测 + 容差防抖」，无人提供通用优选后端 |
| [EXISTING-IMPLEMENTATIONS.md](EXISTING-IMPLEMENTATIONS.md) | 值得借鉴的代码、文件与机制（含 PR 逐文件 diff） | 最值得读的是 sing-box `protocol/group/urltest.go`、Xray `app/observatory`+balancer、Mihomo `outboundgroup`+`healthcheck` |
| [NETWORK-MEASUREMENT.md](NETWORK-MEASUREMENT.md) | 逐指标测量方法与局限、建议数据结构 | 指标必须携带来源/时间/探测方式/目标/协议/置信度，否则不可比较 |
| [PATH-MODEL.md](PATH-MODEL.md) | 用 `Path` 替代 `Node` 的模型设计 | 路径模型合理，但必须把「目标地址」放进路径键，否则同一路径对不同目标结论矛盾 |
| [SELECTION-ALGORITHMS.md](SELECTION-ALGORITHMS.md) | 决策算法与防抖机制比较 | 不做统一权重公式；第一版用「硬约束过滤 → 按 workload 策略排序 → 滞回」 |
| [HOST-INTEGRATION.md](HOST-INTEGRATION.md) | 8 种集成方式的可行性 | 现实可行的是本地 HTTP/JSON（Unix socket 优先）与宿主插件；C ABI/WASM 只是理论可行 |
| [GAME-ACCELERATION.md](GAME-ACCELERATION.md) | 游戏加速场景的通用需求 | 只有专利级证据（CN120114824A 等）；可抽象的是「UDP 质量 + 突发丢包 + 会话级切换语义」 |
| [SECURITY-AND-RESOURCE-BUDGET.md](SECURITY-AND-RESOURCE-BUDGET.md) | 安全与资源预算 | 探测流量与 SSRF 是最大风险；必须默认关停后台探测并设并发/流量上限 |
| [RECOMMENDATIONS.md](RECOMMENDATIONS.md) | 对 PHLOGO 的建议（回答 11 个问题） | 第一版只做「本机测量 + 评估 + 建议」，不做转发、不做 ML、不做多跳编排 |
| [REFERENCES.md](REFERENCES.md) | 完整来源清单（URL + 日期 + 证据等级） | — |

## 结论速览

1. **不存在可直接使用的通用优选后端。** 代理核心的选路能力全部内嵌在各自核心里，且都建立在「探测 RTT 单标量」之上。
2. **最成熟的三个参考实现**：sing-box URLTest（HEAD 探测 + 容差带）、Xray Observatory + Balancer（HTTPing + leastLoad 多因子排序）、
   Mihomo proxy-groups（健康检查 + jump consistent hash）。
3. **PR #4398 截至 2026-12-07 仍是 Open、未合并**（`mergeable_state=dirty`），不能作为已发布能力引用；其设计思路（有界 GET 测吞吐、
   失败衰减而非驱逐、独立节奏与低并发）值得借鉴。
4. **主流核心的共同缺口**：没有路径抽象、没有被动吞吐反馈、没有「按业务类型选择」的策略层、没有可供外部后端写入测量结果的接口。
5. **Xray 是唯一提供「外部进程强制选择」接口的核心**（`xray api bo` / RoutingService `SetOverrideTarget`），但它只能**写入选择**、
   不能**写入观测结果**——这正是 PHLOGO 这类外部后端最需要的那个方向。
6. **Mihomo 的 REST API 足够让外部后端切换选择**（`PUT /proxies/{name}`），但**读不到延迟历史**，且外部固定会旁置内置自动优选。
7. **linkprobe-core 确实存在但不可采用**：单版本 0.2.1（2026-08-26）、总下载 60 次、984 行代码、0 star、同步阻塞、无代理支持。
8. **游戏加速器只有专利级证据**：CN120114824A（清枫北京科技/小黑盒）以「当前周期与下一周期丢包率」选路；其余均为 Marketing Claim。
9. **协议标准不提供现成的优选后端**：MPTCP/QUIC 的多路径是**端到端**能力（RFC 8684 / RFC 9000 §8.2、§9），与「客户端挑代理节点」不是同一层问题。
10. **PHLOGO 第一版应做**：本机路径测量、统一指标结构、按 workload 的策略与防抖、本地 API 输出建议；**明确不做**：流量转发、多跳编排、ML 选路、跨用户共享测量。

## 调研方法与已知局限

- 沙箱直连 `github.com` 超时（`git clone` 120s 未完成），改用 **GitHub REST API、raw 源、官方文档站点** 取证据；PHLOGO 仓库以 zip 快照读取（main 分支）。
- 三条并行子调研分别覆盖：代理核心 / 隧道与加速器与测速后端 / 协议标准与测量方法论。关键结论由本人二次核对：
  sing-box PR #4398 与 Issue #4397 状态、Xray discussion #6752 状态、三个核心的 release 版本、linkprobe-core 的 crates.io 数据。
- **PR #4398 的 diff 不可直接采信**：其 `head.ref` 与 `base.ref` 同为 `testing`，GitHub 报告的 375 文件 / +22634 −6047 含大量无关 upstream 改动；
  本调研按文件逐个甄别功能改动（见 [EXISTING-IMPLEMENTATIONS.md](EXISTING-IMPLEMENTATIONS.md)）。
- 部分源码级细节（行号、内部结构体字段）来自子调研的源码阅读，标注为「源码阅读 2026-12-10」；未逐行复核的一律标 **Unverified**，
  并在 `REFERENCES.md` 的「未核实清单」中集中列出。
