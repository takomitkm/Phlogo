# 宿主集成方式（Host Integration）

> 调研日期 2026-12-10。本文件比较 8 种集成方式，并明确哪些**真正可集成**、哪些只是理论可行。
> 前提事实：sing-box / Xray-core / Mihomo **均为 Go 实现**（各自的 `go.mod`，Released）；PHLOGO 为 Rust workspace。

---

## 1. 关键前提：三个核心对外暴露的控制面能力并不相同

| 宿主 | 能否读测量结果 | 能否**写入**测量结果 | 能否强制选择 | 接口 | 证据 |
|---|---|---|---|---|---|
| **sing-box** | 能（Clash API 读 URLTest 历史） | **不能** | 能（Clash API 切换 Selector） | Clash API（HTTP + secret） | Released |
| **Xray-core** | 能（gRPC 查询 balancer/观测） | **不能** | **能**（`xray api bo` 强制目标） | gRPC（RoutingService / ObservatoryService） | Released |
| **Mihomo** | 能（`/proxies` 含 `history`） | **不能** | 能（`PUT /proxies/{name}`） | REST（HTTP + secret） | Released |

**这张表决定了整个集成设计**：三个核心都只接受「**告诉我选哪个**」，都不接受「**这是我测到的**」。
所以 PHLOGO 作为外部后端，**必须自己完成测量与决策**，只把「选哪个」下发——这恰好就是任务书定义的产品边界。

---

## 2. 八种集成方式比较

| 方式 | Go 宿主可行性 | 其他语言宿主 | 跨平台 | 生命周期 | 性能 | 数据开销 | 安全边界 | API 稳定性 | 结论 |
|---|---|---|---|---|---|---|---|---|---|
| **Rust Library**（静态链接） | **不可行**（Go 无法直接链接 Rust 静态库，除非 cgo + C ABI） | 仅 Rust 宿主可行 | 好 | 随宿主 | 最好 | 无 | 与宿主同进程，边界最弱 | 需与宿主同步发版 | **不适用**（宿主不是 Rust） |
| **C ABI**（cdylib） | 可行但需 cgo，交叉编译与崩溃传播是硬伤 | 可行（各语言 FFI） | 需为每个平台/架构构建 | 随宿主 | 好 | 低 | FFI 边界弱，panic 跨语言未定义 | 需要稳定的 C 头文件 | **理论可行，实践不推荐** |
| **本地 Daemon**（独立进程） | **可行** | 可行 | 好（Rust 交叉编译成熟） | 独立，可被监督进程管理 | 好 | 中等 | **边界清晰**（进程隔离） | 由 PHLOGO 自控，可版本协商 | **推荐** |
| **Unix Domain Socket** | **可行**（Go 标准 `net` 支持） | 可行 | Linux/macOS 好，**Windows 需 AF_UNIX（Win10 1803+）** | 同上 | 最好（无 TCP 栈开销） | 低 | 用文件权限控制访问 | 同上 | **推荐（Linux/macOS 首选）** |
| **Windows Named Pipe** | **可行** | 可行 | 仅 Windows | 同上 | 好 | 低 | 用 ACL 控制 | 同上 | **推荐（Windows 对应方案）** |
| **本地 HTTP API**（127.0.0.1） | **可行**（最省事） | 可行 | 好 | 同上 | 好 | 中等 | **需 token**；易被本机其他进程访问 | 同上 | **推荐（兼容性兜底）** |
| **gRPC** | **可行**（Go 是一等公民） | 可行 | 好 | 同上 | 好 | 中等（protobuf） | 需 TLS/鉴权 | 需维护 .proto 版本 | **可选**（Xray 已用 gRPC，生态契合） |
| **WASM Component** | **不可行**（Go 编译 WASI 受限，且无法与宿主网络栈深度交互） | 部分可行 | 取决于 runtime | 随宿主 | 一般 | 低 | 沙箱强 | 生态仍在演进 | **不适用** |
| **宿主内置插件** | **可行但代价高**（需改宿主源码/维护 fork） | 同 | 好 | 随宿主 | 最好 | 无 | 强 | **与宿主版本强绑定，升级即碎** | **不推荐作为首选** |

**排序结论**：**本地 Daemon + Unix Domain Socket / Named Pipe / 本地 HTTP** 是唯一同时满足「Go 宿主可集成、跨平台、边界清晰、API 可控」的组合（建议设计）。

---

## 3. 三个宿主的具体适配路径

### 3.1 Mihomo（最容易接入）

```text
PHLOGO daemon ──(1) 读 GET /proxies            → 拿到 alive、history[{time,delay}]、now/all
              ──(2) 自测候选路径（经本地代理端口）
              ──(3) PUT /proxies/{group}  {"name": "<推荐节点>"}   ← 强制选择
```

- **能读**：`/proxies` 的 `history` 提供延迟历史（Released，官方 API 文档实测）。
- **能写**：`PUT /proxies/{name}` 切换；`DELETE` 清除固定。
- **必须知道的冲突**（源码阅读 2026-12-10）：一旦 `PUT` 设下 `selected`，`fast()` 会**优先钉住该节点**，
  内置 `url-test` 的自动优选被旁置。→ **集成契约必须写明：启用 PHLOGO 接管后，宿主组的自动优选失效。**
- **`lazy` 默认 true**（Released）：组近期未被使用时**不会探测**，因此不能指望宿主提供后台健康样本，PHLOGO 必须自己测。

### 3.2 sing-box（中等难度）

```text
PHLOGO daemon ──(1) 读 Clash API /proxies      → 延迟历史
              ──(2) 自测
              ──(3) PUT /proxies/{selector}     ← 切 Selector
```

- **不能写测量结果**，也不能改 URLTest 组的内部延迟（无接口）。
- **`interrupt_exist_connections`**（Released）：切换时是否打断已有连接——这是「存量连接是否该切换」的现成开关，
  PHLOGO 的建议应能表达「只影响新连接」这一意图。
- **未核实**：sing-box 是否有更完整的管理 API 用于外部后端。

### 3.3 Xray-core（最"哲学契合"但最受限）

```text
PHLOGO daemon ──(1) 查询 balancer/观测（gRPC）
              ──(2) 自测
              ──(3) xray api bo 设置 override target  ← 强制选择
```

- **有专门的 override 接口**（`SetOverrideTarget` / `GetOverrideTarget`，Released）：这是三个核心中唯一为「外部决定选择」设计的 API。
- **但方向单向**：外部**不能**写入观测结果，因此 Xray 自己的 `leastLoad` 仍会按它自己的探测数据排序——
  除非 PHLOGO 完全接管（用 override 覆盖它的选择）。**集成时必须二选一，不能两套决策同时生效。**
- **未核实**：`app/observatory/command/` 的 gRPC 方法清单（能否读取原始样本）。

---

## 4. 与其他类型宿主的集成

| 宿主类型 | 集成方式 | 说明 |
|---|---|---|
| **代理 GUI（Clash Verge Rev 等）** | 复用其内核的 REST/Clash API | GUI 本身通常只是内核的控制器；PHLOGO 面向内核而非 GUI。GUI 侧集成**未核实** |
| **隧道 / VPN（WireGuard、Tailscale）** | 无标准控制面 | Tailscale 的选择与自身控制平面强耦合（Released）；WireGuard 本身没有「选择」概念，路径选择由上层（路由表/策略路由）决定 |
| **游戏加速器** | 无公开接口 | 全部为闭源商业软件，**未发现任何公开 API**（见 GAME-ACCELERATION.md） |
| **普通网络应用（语音/视频/下载）** | 宿主上报 + 建议消费 | 需要应用侧适配；可行但需逐个对接 |
| **NAT 穿透 / 反向隧道工具** | 无标准 | 未发现通用接口 |

---

## 5. 建议的接口设计（建议设计）

### 5.1 传输

- **首选**：Unix Domain Socket（Linux/macOS）、Named Pipe（Windows），JSON over newline-delimited 或长度前缀帧。
- **兜底**：`127.0.0.1` HTTP + Bearer token（配置里生成随机 token，写入仅本人可读的文件）。
- **可选**：gRPC（若宿主已在用，如 Xray）。

### 5.2 最小接口面

| 方法 | 用途 |
|---|---|
| `GET /v1/paths` | 列出 PHLOGO 已知的路径与最近测量摘要 |
| `POST /v1/paths` | 宿主上报候选路径（含元素、目标、传输类型、约束） |
| `POST /v1/observe` | 宿主上报被动观测（连接速率、失败、重传——**只接受宿主真实统计，不接受自报"质量好"**） |
| `GET /v1/recommend?workload=&target=` | 返回候选集合 + 权重 + 理由（`rank_key`、`excluded_by`） |
| `GET /v1/health` | 版本、能力协商（`capabilities[]`） |

### 5.3 生命周期与升级兼容

- daemon 独立进程，宿主只做「可选依赖」：**PHLOGO 不可用时宿主必须能继续工作**（fail-open 到自身策略）。
- `GET /v1/health` 返回 `api_version` 与 `capabilities[]`，宿主按能力降级，避免版本强绑定。
- **不做**「宿主内置插件」作为第一版路径：与宿主版本强绑定，升级即碎。

---

## 6. 未核实项

- Clash Verge Rev 的接口与集成可能性：**Unverified**。
- sing-box 是否有面向外部后端的完整管理 API：**Unverified**。
- Xray `app/observatory/command/` 的 gRPC 方法清单：**Unverified**。
- Headscale 是否暴露可用的路径/中继状态接口：**Unverified**。
