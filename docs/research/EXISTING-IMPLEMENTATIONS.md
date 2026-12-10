# 真正值得参考的代码与机制（Existing Implementations）

> 调研日期 2026-12-10。每条结论都标注**证据等级**与**来源**；源码级细节标注获取方式。
> 本文件的目标不是罗列项目，而是回答「哪一段代码/哪一个机制值得 PHLOGO 借鉴，哪些不要抄」。

---

## 1. sing-box

- 仓库：<https://github.com/SagerNet/sing-box>；最新 release **v1.14.8（2026-12-06）**（GitHub Releases API 实测）。
  默认分支是 `testing`（不存在 `dev` 分支）。
- 相关文件：`common/urltest/urltest.go`（约 165 行，探测与历史）、`protocol/group/urltest.go`（约 558 行，组与选择）。
  证据等级 **Released**（源码阅读 2026-12-10）。

### 1.1 现有 URLTest 的机制

配置字段（官方文档，Released）：`outbounds`（必填）、`url`（默认 `https://www.gstatic.com/generate_204`）、
`interval`（默认 `3m`）、`tolerance`（默认 `50` ms）、`idle_timeout`（默认 `30m`）、`interrupt_exist_connections`。

实现要点（源码阅读 2026-12-10）：

| 机制 | 实现方式 |
|---|---|
| 探测 | 发 `HEAD` 请求，计时在 `DialContext` 之前启动，取 `time.Since(start)` 并截断为 `uint16` 毫秒（**到响应头的时间，不传响应体**） |
| 历史记录 | `HistoryStorage.delayHistory[tag]`，`map[string]*adapter.URLTestHistory`，带更新订阅钩子，经 Clash API 暴露 |
| 选择 | 保留当前节点，**仅当某节点 `delay + tolerance < 当前最小值` 才切换** |
| 防抖 | 仅靠 `tolerance` 容差带；**当前版本没有中位数/滑动窗口平滑**（平滑只出现在 #4398 提案中） |
| 空闲控制 | `loopCheck` 在 `since(lastActive) > idle_timeout` 后停止 ticker |

> **注意**：`tolerance` 是 sing-box 现有的唯一防抖手段，它解决的是「抖动导致的频繁切换」，
> **不解决**「路径质量真的变了但探测看不出来」——后者需要吞吐或被动反馈。

### 1.2 PR #4398 / Issue #4397 的真实状态（本次重新核实）

| 项 | 实测值 |
|---|---|
| Issue #4397 | **state=open**，创建 2026-08-07，最后更新 2026-10-08，2 条评论，作者 `zydo` |
| PR #4398 | **state=open，merged=false，merged_at=null**；创建 2026-08-07，**最后更新 2026-12-07**；`mergeable_state=dirty`；45 commits；GitHub 报告 375 files / +22634 −6047 |
| 结论 | **截至 2026-12-10 仍未合并，未进入任何 release。不能当作可用功能。** |

**diff 必须按文件甄别，不能采信 GitHub 的汇总数字。** PR 的 `head.ref` 与 `base.ref` 同为 `testing`（作者 fork 的整树快照），
因此 375 个文件里绝大多数是与该功能无关的 upstream 改动（masque、tailscale tailcat、openvpn、tun、srs/mmap 等）。
逐个甄别后，**与本功能直接相关的文件**是（GitHub PR files API，实测）：

| 文件 | 变更 | 说明 |
|---|---|---|
| `protocol/group/urltest.go` | **+429 / −7** | 核心：选项、策略、平滑、滞回、探测编排 |
| `protocol/group/urltest_test.go` | +304（新增） | 选项校验、中位数平滑、相对滞回、滑动窗口 |
| `common/urltest/urltest.go` | +206 | 字节上限、非 2xx 拒绝、空 body、吞吐算术、存储合并 |
| `common/urltest/urltest_test.go` | +130（新增） | 同上单测 |
| `constant/urltest.go` | +20（新增） | 常量 |
| `option/group.go` | +28 / −6 | 配置结构 |
| `docs/configuration/outbound/urltest.md` / `.zh.md` | +131 −1 / +114 −2 | 文档（中英） |
| `test/urltest_test.go` | +436（新增） | 端到端集成（经真实 shadowsocks 代理） |
| `test/clash_test.go` | +4 / −3 | 适配 |

### 1.3 PR #4398 的设计（**Open PR，不得当作事实**）

- **默认关闭**：`bandwidth_test` 块关闭时，探测路径与现状**逐字节相同**（仍是 `HEAD`，不传 body）。
- **有界探测而非跑分**：启用后对每个 outbound 追加一次**有字节上限的 GET**；body 读进**一个可复用的 32 KiB 缓冲**，
  达到 `max_bytes` 后**取消请求上下文**，而不是把响应读完。`max_bytes` 限制的是**读入的字节数**，不是**保留的字节数**——
  作者明确说这是 iOS 网络扩展 jetsam 内存上限下的硬约束。
- **吞吐定义**：`throughput = bytes / transfer_time`，**排除 TTFB**；TTFB 仍按原有计时语义记入 `delay`，即 `delay` 含义不变。
- **两个新策略**：`throughput`、`throughput_with_latency_floor`（先按延迟下限淘汰，再按吞吐排序）。
- **默认探测 URL**：`https://speed.cloudflare.com/__down?bytes=<max_bytes>`，字节数由 `max_bytes` 推导；
  作者说明这与 issue 里「默认不给 url、失败即关闭」的主张不同，愿意改回。
- **成本控制**：带宽探测走**独立节奏**（默认是延迟间隔的 5 倍），**并发 2**（延迟扫描是固定 10），
  继承组已有的空闲挂起与 `pause.Manager`（组未使用或设备休眠时不探测）。
- **非 2xx 视为失败**：理由是限流端点会快速返回一个小错误页，否则会被算成极佳吞吐。注意这让两个探测**语义不对称**
  （延迟探测接受任意状态码，吞吐探测要求 2xx）。
- **失败衰减而非驱逐**：失败样本记 0 且**不触碰延迟历史**，因此不会让延迟探测仍认为可达的 outbound 被淘汰；
  对最近 N 个样本做**中位数平滑**吸收单次抖动，同时让持续失败逐步退出竞争——作者认为这是防止组反复振荡、
  反复触发 `interruptGroup.Interrupt` 的关键。
- **存储合并而非替换**：`StoreURLTestDelay` / `StoreURLTestBandwidth` 各自只更新一个指标、保留另一个，
  在锁内 copy-on-write（因为读者持有 `LoadURLTestHistory` 返回的指针）。
- **配置用数字而非字符串**：`max_bytes: 262144`、`throughput_tolerance: 25`（相对滞回百分比），
  避免为此新增两个可 marshal 的 option 类型。

### 1.4 PR #4398 顺带发现的两个既有缺陷（**Released 代码中的真实问题**）

1. **`minDelay == 0` 哨兵冲突**：延迟选择逻辑里 `minDelay == 0` 表示「还没有当前节点」，
   但快速路径上真实探测值可能就是 0 ms，于是健康 outbound 被读成「未设置」，被**更慢**的 outbound 顶掉。
   作者称在 loopback 上可复现，集成测试被迫把所有后端保持在 1 ms 以上来绕过。**属既有问题，与本功能无关。**
2. **从未被触碰的组只探测一次**：重试 ticker 只在 `Touch()` 里创建，所以一个从未被拨号的组只在 `PostStart` 探测一次、
   之后再不复探；一次瞬时失败会让它永久不被选中。

### 1.5 借鉴什么、不借鉴什么

| 判断 | 内容 |
|---|---|
| **值得借鉴** | ① 有界探测（字节上限 + 复用缓冲 + 到限即取消）是「控制探测流量」的标准做法；② 吞吐与延迟**分开记录**；③ 失败**衰减**而非直接驱逐；④ 独立节奏 + 低并发 + 空闲挂起；⑤ 非 2xx 判失败；⑥ 存储合并而非整体替换 |
| **不借鉴** | ① 默认指向 Cloudflare 测速端点的做法（探测目标应可配置且默认 fail-closed）；② 相对滞回的具体阈值；③ 把吞吐选择绑在 outbound 组内部的实现路径（PHLOGO 要的是外部建议，不是改 sing-box 内核） |
| **重要提醒** | 该 PR 仍是 **Open**，其正确性未经 maintainer 评审；引用时只能说「社区提案如此设计」，不能说「sing-box 支持带宽感知选路」 |

---

## 2. Xray-core

- 仓库：<https://github.com/XTLS/Xray-core>；最新 release **v26.11.9（2026-11-09）**。
- 官方文档：<https://xtls.github.io/config/observatory.html>、<https://xtls.github.io/config/routing.html>。
- 源码：`app/observatory/observer.go`、`app/observatory/burst/{burstobserver.go,healthping.go,ping.go,healthping_result.go}`、
  `app/router/strategy_leastload.go`、`app/router/strategy_leastping.go`、`app/router/weight.go`。证据等级 **Released**。

### 2.1 连接观测（Observatory）

官方文档明确：**使用 HTTPing 方式探测出站代理的连接状态**，结果可被负载均衡器使用。

| 组件 | 关键参数 |
|---|---|
| `observatory`（后台观测） | `subjectSelector`（前缀匹配）、`probeUrl`（示例 `https://www.google.com/generate_204`）、`probeInterval`（示例 `10s`）、`enableConcurrency`（true=并发探测全部；false=逐个探测，每个之间暂停 `probeInterval`） |
| `burstObservatory`（突发观测） | `pingConfig`: `destination`（默认 `https://connectivitycheck.gstatic.com/generate_204`）、`connectivity`（本地网络连通性检测，仅在 destination 失败时执行）、`interval`（默认 `1m`，**最小 `10s`**）、`sampling`（保留最近结果数，默认 10）、`timeout`（默认 `5s`）、`httpMethod`（默认 `HEAD`） |

文档给出的时效语义：探测周期 = `interval × sampling`，任务在周期内**随机时刻**执行（降低行为特征）。
持续失败时，**最快 1 个探测周期**、**最慢 2 个探测周期**标记为故障；从故障恢复需要一次成功探测（最慢 1 个周期）。

结果结构（源码阅读 2026-12-10）：`HealthPingStats{All, Fail, Deviation, Average, Max, Min}`，
样本存在**内存环形缓冲**（容量 = `sampling`，带 validity 标记），按 outbound tag 保存，经 `GetObservation` 供策略读取；
探测走 dispatcher 的 `tagged.Dialer`，**不跟随重定向**。标准差为有效样本的总体标准差 `sqrt(Σ(rtt-avg)²/cnt)`；
**`cnt < 2` 时取 `Average/2`**，以避免单样本因标准差 0 被永久优选（这是一个值得抄的细节）。

### 2.2 负载均衡器（Balancer）

`BalancerObject`：`tag`、`selector`（前缀匹配）、`fallbackTag`（全部不可用时兜底）、`strategy`。
`StrategyObject.type` 取值 `random`（默认）/ `roundRobin` / `leastPing` / `leastLoad`。

- `random` / `roundRobin`：可选配观测站；若设置了 `fallbackTag` 且存在观测站，会自动排除被观测为不可用的出站（**没有观测数据的假设存活**）。
- `leastPing`：选延迟最小的；**必须配合观测站**，未被观测覆盖的节点被直接排除。
- `leastLoad`：选**最稳定**的；同样必须配合观测站。

`leastLoad` 的 `settings`（官方文档明确「目前只有 leastLoad 可以添加」）：

| 参数 | 文档语义 |
|---|---|
| `expected` | 选出最优节点的个数，流量在这几个节点中随机分配 |
| `maxRTT` | 最高可接受的测速 RTT |
| `tolerance` | **最多可接受的测速失败比例**（例如 `0.01` = 1%），**不是毫秒** |
| `baselines` | 最高可接受的 RTT 标准差 |
| `costs` | 数组，`{regexp, match, value}`，`value` 越大越不容易被选中 |

源码级补充（源码阅读 2026-12-10，**未逐行复核，标注 Unverified 的细节仅供参考**）：`leastLoad` 的过滤条件为
`!Alive`、`Delay >= maxRTT`、`Fail/All > tolerance`；排序键依次为 **RTT 标准差 → 平均 RTT → 失败次数 → 样本数 → tag**；
成本函数为 `value * cost^0.5`；`expected`/`baselines` 决定入选个数与「速度优先/带宽优先」模式；选中集合内用
`dice.Roll` 随机分配。

> **对 PHLOGO 的价值**：`leastLoad` 是公开实现中最完整的「硬约束过滤 → 多因子排序 → 集合内分散」三段式。
> 尤其是**在近似相等的候选之间随机分散**这一点，直接回应了「多客户端同时切换导致节点过载」的问题。

### 2.3 被动测量信号

`policy` 提供按**出站**统计字节的开关：`statsOutboundUplink` / `statsOutboundDownlink`
（另有 `statsInboundUplink/Downlink` 与用户级 `statsUserUplink/Downlink/statsUserOnline`，见官方 policy 文档）。
计数器形如 `outbound>>>{tag}>>>traffic>>>uplink|downlink`（源码阅读 2026-12-10，`app/proxyman/outbound/handler.go` 注册）。

**结论**：Xray **具备**被动测量的原料，但**只有累计字节数，没有速率/吞吐指标**，也没有任何策略消费它。
想用它做被动反馈，外部组件必须自己采样差值并换算速率。

### 2.4 外部控制接口（这是最关键的一条）

Xray **存在**允许独立进程干预选择的接口：`xray api bo`（balancer override）经 RoutingService gRPC
设置/移除**强制目标**（`SetOverrideTarget` / `GetOverrideTarget`，源码 `main/commands/all/api/balancer_override.go`、
`features/routing/balancer.go`），另有 `balancer_info.go` 用于查询。

**但方向是单向的**：外部可以**指定用哪个 outbound**，**不能写入观测结果**（无法把外部测得的延迟/吞吐注入 balancer 的决策）。
`app/observatory/command/` 的 gRPC 方法清单本次未核实。

### 2.5 Discussion #6752（**仍是讨论，无实现**）

状态实测：`state=open`，分类 Ideas，创建 2026-09-12，1 条评论，0 reactions，作者 `markov12`。
提案要点：`burstObservatory` 增 `throughputConfig`（下载小块记录 Mbit/s，只对 RTT 前 N 个候选、低频执行）；
用活跃出站的字节计数做**被动触发**（吞吐骤降且有排队需求时立即重探）；新增 `bestThroughput` 或扩展 `leastLoad`
（过滤 `minMbps` 后在近似相等者间随机）；可选的 `X-Headroom-Mbps` 服务端提示；切换时关闭旧连接（类似 sing-box 的
`interrupt_exist_connections`）。**未检索到对应 PR 或实现。**

> 注意作者自述的真实案例：`leastPing` 选中的服务器**探测一直正常**（204 在 100–300 ms 返回），
> 但吞吐塌到约 1 Mbit/s，balancer 从不切换。这正是「探测 RTT 不能代表业务质量」的最直接证据（**Discussion**，非实测复现）。

---

## 3. Mihomo

- 仓库：<https://github.com/MetaCubeX/mihomo>；最新 release **v1.19.34（2026-11-11）**。
- 文档：<https://wiki.metacubex.one/en/config/proxy-groups/>。
- 源码：`adapter/outboundgroup/{urltest.go,fallback.go,loadbalance.go,selector.go,groupbase.go,parser.go}`、
  `adapter/provider/healthcheck.go`、`hub/route/proxies.go`。证据等级 **Released**。

### 3.1 通用字段与健康检查

`name`、`type`、`proxies`、`use`、`url`、`interval`（秒，非 0 则周期检测）、`lazy`（默认 **true**）、
`default-selected`、`empty-fallback`（默认 `COMPATIBLE`）、`timeout`（毫秒）、`max-failed-times`（默认 5）、
`expected-status`、`disable-udp`、`filter`/`exclude-filter`/`exclude-type`、`include-all*` 等（官方文档，Released）。

源码级语义（源码阅读 2026-12-10）：

| 机制 | 语义 |
|---|---|
| `lazy` 的确切条件 | `if !lazy \|\| since(lastTouch) < interval` 才执行检查，否则跳过（"Skip once health check because we are lazy"）——即**只有组近期被使用且距上次 touch 已满 interval 才探测** |
| 失败触发 | `onDialFailed`：`testTimeout` 窗口内失败达 `maxFailedTimes` 触发一次健康检查 |
| `url-test` 选择 | 若 `selected` 已被固定则**优先钉住**；否则取存活节点中 delay 最小者，**仅当当前节点延迟 > 最优 + tolerance（或当前不可用）才切换** |
| `tolerance` | 单位毫秒的切换容差 |

### 3.2 load-balance 策略（官方文档）

| 策略 | 语义 |
|---|---|
| `round-robin` | 请求在组内节点间轮转 |
| `consistent-hashing` | **同一目标地址**的请求固定到同一节点 |
| `sticky-sessions` | **同一源地址 + 同一目标地址**固定到同一节点，**缓存 10 分钟过期** |

文档补充：目标地址是域名时**按顶级域名匹配**（top-level domain matching）；`hash-key` 仅支持 `in-user`
（按入站认证用户名固定，适合「一个任务跨多个域名、不希望中途换出口 IP」的场景），且 `round-robin` 配 `hash-key` 直接报错。
两种策略的**一致性时长不同**：`consistent-hashing` 是**永久**的，`sticky-sessions` 10 分钟过期。

源码级补充（源码阅读 2026-12-10，**Unverified**）：默认键为「Host 是 IP 字面量则用之，否则 `EffectiveTLDPlusOne(Host)`，
否则 `DstIP`」；`sticky-sessions` 键为 `SrcIP + DstIP`；`consistent-hashing` 用 **jump consistent hash**，
`sticky-sessions` 用 LRU（TTL 10 分钟、容量 1000）。节点增删时 jump hash 会重映射约 `1/n` 的键（算法固有性质）。

> **对 PHLOGO 的价值**：「节点质量变化 ≠ 每个业务流都该切换」这一判断，Mihomo 用会话粘性显式表达了出来。
> PHLOGO 的推荐结果必须区分「新连接建议」与「存量连接是否值得打断」——这正是它给出的设计参照。

### 3.3 REST API（外部能否控制选择）

官方 API 文档实测包含：`/proxies`、`/proxies/{name}`（GET/PUT/DELETE）、`/proxies/{name}/delay`、`/group`、
`/group/{name}`、`/group/{name}/delay`（`?url=&timeout=&expected=`）、`/traffic`（每秒 up/down 字节速率 + 累计字节）、
`/connections`（每连接 upload/download/chains/rule）、`/providers/proxies/{name}/healthcheck` 等。

- `/proxies` 返回的条目包含 `type`、`alive`、`history`（**延迟历史数组**，每项 `{time, delay}`）、`extra`，
  策略组另有 `now`、`all`、`testUrl`、`expectedStatus`、`fixed`。
- **外部进程可以切换选择**：`PUT /proxies/{name}` 传 `{"name":"节点名"}`；`DELETE` 清除固定。
- 源码级冲突（源码阅读 2026-12-10）：`PUT` 设下 `selected` 后，`fast()` **优先钉住该节点**，
  即**内置的自动优选会被旁置**。这是一条重要的集成事实：外部后端一旦接管选择，Mihomo 自身的 url-test 就不再起作用。
- 子调研称在 `hub/route/proxies.go` 中未见 `/group/{name}/delay` 路由（可能在 `hub/route/` 其他文件）——**Unverified**；
  而官方 API 文档确实列出了该端点，故以官方文档为准。

**未找到**明确描述「外部优选后端 + 内置 url-test 同时工作」冲突的 issue；检索到的都是用户 bug 报告或未合并 PR
（如 PR #3332「feat: add throughput strategy for url-test」，Open，2026-10-17）。

---

## 4. Tailscale / WireGuard

细节见 [COMPETITIVE-LANDSCAPE.md](COMPETITIVE-LANDSCAPE.md) §3。这里只记录**机制层面的可借鉴点**（Released）：

- `wgengine/magicsock` 的自我描述是「一个能在使用中改变通信路径的 socket，主动搜索最佳通信方式」——**路径可变**是设计前提。
- `netcheck` 的 `Report` 包含 UDP 可达性、IPv4/IPv6 能力、`MappingVariesByDestIP`（硬 NAT 判据）、UPnP/NAT-PMP/PCP、
  各 DERP 区域延迟、Captive Portal——**这些是「路径能不能建立」的前置条件**，与「路径快不快」是两类指标。
- `ReSTUN` 周期随机 20–26 秒（略小于常见 30 秒 UDP NAT 超时）——**探测周期要与 NAT 超时对齐**。
- 源码按对端维护**单一 `bestAddr`**，未见并行多路径发送逻辑（grep 层面观察，**Unverified**）。

---

## 5. MiaoSpeed 与 PHLOGO 现有测量链路

- 主仓库：<https://github.com/AirportR/miaospeed>，AGPL-3.0，最新 **4.8.0 / 2026-11-20**（Released）。
- 协议：WebSocket 全双工、多客户端并发；请求体 `SlaveRequest`（Basics/Options/Configs/Vendor/Nodes/RandomSequence/Challenge），
  编译期 token 签名；支持**反向连接**（后端无公网时由测速端主动外连 `wss://`，多端点 + 连接池）；
  出站协议经 Mihomo（SS/VMess/VLESS/Trojan/Hysteria2/AnyTLS）；支持 JS 测试脚本（流媒体解锁）与 geoip 脚本。
- 测速项：节点延迟、下载/上传吞吐、流媒体解锁、出入口 IP/geoip。

**PHLOGO 现有集成**（本仓库）：`crates/checker-miaospeed/` 通过 WebSocket 提交 `CheckJob` 并回读结果，
协议认证签名与上游 Go 实现逐字节一致（golden 测试钉死），固定版本 pin 在 tag **4.7.9**（见 `docs/rebuild/01-p0-upstream-verification/p0-02-miaospeed.md`）。
结果字段为 `latency_ms` / `avg_latency_ms` / `jitter_ms` / `speed_kbps` / `region` / `streaming` / `metadata`
（`crates/checker-miaospeed/src/types.rs`），单位约定：**`latency_ms == -1` 表示死节点，`speed_kbps == 0` 表示未测速**。

> 结论：MiaoSpeed 是**测量执行器**。把它当成优选后端会混淆四个不同职责：远程测速服务、本机路径测量、
> 测量数据存储、路径决策与切换执行——它只解决第一个。

---

## 6. linkprobe-core（结论：参照可以，依赖不行）

| 项 | 实测值 |
|---|---|
| 版本 | `0.2.1`，crates.io 创建 **2026-08-26**，**唯一版本**（`num_versions = 1`） |
| 下载 | 总计 **60** 次（近期 40） |
| 代码规模 | 984 行 / 11 个文件（crates.io linecounts） |
| 仓库 | `github.com/rtmongold/linkprobe`（2026-08-15 创建，最后 push 2026-12-02，**0 star**，Apache-2.0） |
| 抽象 | `MeasurementEngine`：对 Server 跑 latency / download / upload / 可选 packet-loss |
| 后端 | `LibreSpeedEngine`（出站 HTTPS）、`Iperf3Engine`（要求 PATH 里有 iperf3） |
| 执行模型 | **所有引擎同步运行**（阻塞 HTTP 或子进程） |
| 代理支持 | **源码中没有任何代理/隧道支持**，无法指定「经代理测量」 |

→ 可用于校验 PHLOGO 自己的测量字段设计（`latency_ms` / `jitter_ms` / `download` / `upload` / `packet_loss` 全部**可选**），
**不能作为依赖引入**，也不能把它当作「Rust 生态已有成熟测量库」的证据。

---

## 7. PHLOGO 现状对照（本次调研的自查）

| 维度 | PHLOGO 现状 | 证据（本仓库） |
|---|---|---|
| 测量 | 只有 MiaoSpeed 主动测活（初筛 + 复筛），字段 `latency_ms`/`jitter_ms`/`speed_kbps`/`region`/`streaming` | `crates/checker-miaospeed/src/{types.rs,result.rs}` |
| 存储 | `node_check_results.metrics`(jsonb) + `node_status.health` | `migrations/0005_check_results.up.sql` |
| 评分 | `ewma-v1`：取最近 20 条复筛，权重 `alpha^i`（默认 0.7），分项 延迟/稳定性/质量/速度 | `crates/scoring/src/engine.rs`、`docs/scoring.md` |
| 决策对象 | **Node**（无路径概念） | `crates/domain/src/node.rs` |
| 决策依据 | 单一标量分数（`order_strategy` 默认 `score_desc`） | `migrations/0009_subscriptions.up.sql` |
| 交付形态 | 静态订阅文件（Clash YAML / sing-box JSON / Base64） | `crates/distribution/src/subscription.rs` |
| 宿主接口 | 无（宿主拿到订阅后自行处理） | — |
| 被动反馈 | 无 | — |
| 防抖 | EWMA 时间加权；分发时 A-Res 加权随机（避免固定高分节点） | `docs/distribution.md` |

**对照结论**：PHLOGO 已有「测量 → 存储 → 评分 → 分发」的完整链路，但**缺少**三件转型必需的东西：
① 路径（Path）抽象；② 按业务类型的策略层与显式防抖参数（滞回、最小驻留、失败衰减）；③ 面向宿主的实时接口。
