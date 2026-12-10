# PhlogoGnosis 后续改造 · 详细执行计划

> 文档性质：**计划**。本文件不包含任何关于本次改造工作「已执行」「已完成」的断言；所有现状描述均带来源标签与日期，执行 agent 必须在 Phase 0 逐条复测。
> 读者：被指派执行本计划的 agent（可能再拆分为多个并行 agent）。
> 目标：把 PhlogoGnosis 改造为 **Universal Network Path Measurement and Optimization Backend** 的代码底座，交付真正可运行的核心 + `adapters/generic` + `adapters/standalone` + 可运行演示，并同步全部文档。
> 语言约定：正文中文；命令、路径、标识符、环境变量、既有 crate/包名与历史提交信息保持英文原样，不改名。
> 命名约定：项目与仓库名在本文档中统一写 `PhlogoGnosis`；但**仓库实际名称与远端 URL 一律以 `git remote -v` 实测为准**（见 §1.4 与 §1.6）。

---

## 0. 如何使用本计划

1. **先做 Phase 0**。Phase 0 是只读基线确认 + 分支/远端判定，未通过闸门不得进入任何写操作阶段。
2. 每个阶段都按「输入 → 命令 → 产出物 → 闸门 → 失败回退」五段执行。命令可直接复制执行，命令块内已标注**用途**与**判读方式**。
3. 「以执行中实际为准」是硬规则（§2）。实际与计划不符时，**以可复核证据为准**，记入偏差台账并在最终报告汇报；禁止为了贴合计划而伪造、硬套或隐藏差异。
4. 并行与文件安全约束见 §3，**不满足则停机交主控裁决**。
5. 每条裁决必须能回指「文件路径 + 行号」或「命令输出」（§4）。证据不足一律标 `INVESTIGATE`，并写清缺什么证据、如何补。
6. §5 是 do-not-do 清单，违反即回滚该波次。
7. 交付物清单见 §10；验收矩阵见 §7；`docs/refactor/` 八份文档骨架见 §8；最终报告模板见 §9。

### 0.1 环境变量与工作目录约定

执行 agent 开工第一步设定（**工作目录放在仓库之外**，避免污染仓库与提交）：

```bash
# 用途：建立仓库外工作区（证据、锁、备份、临时文件），避免向仓库写入中间产物
# 判读：无输出即成功；$PHLOGO_WORK 下应出现 evidence/ locks/ backup/ tmp/ 四个目录
export PHLOGO_REPO="/path/to/Phlogo"            # 以实际克隆路径为准，不要照抄
export PHLOGO_WORK="${PHLOGO_WORK:-$HOME/.phlogo-work}"
mkdir -p "$PHLOGO_WORK"/{evidence,locks,backup,tmp}
cd "$PHLOGO_REPO" && pwd
```

Windows（PowerShell）对应：

```powershell
# 用途：同上（Windows 执行环境）
$env:PHLOGO_REPO = "D:\path\to\Phlogo"
$env:PHLOGO_WORK = "$env:USERPROFILE\.phlogo-work"
New-Item -ItemType Directory -Force -Path "$env:PHLOGO_WORK\evidence","$env:PHLOGO_WORK\locks","$env:PHLOGO_WORK\backup","$env:PHLOGO_WORK\tmp" | Out-Null
```

### 0.2 证据采集函数（全阶段复用）

```bash
# 用途：把「命令 + 时间 + 工作目录 + 退出码 + 输出」落盘成可复核证据
# 判读：调用后 $PHLOGO_WORK/evidence/<name>.log 存在且含 "# exit: 0"（失败命令的 exit 非 0 也照样留证）
ev() {
  local name="$1"; shift
  mkdir -p "$PHLOGO_WORK/evidence"
  { echo "# ts: $(date -Is)"; echo "# cwd: $(pwd)"; echo "# cmd: $*"; echo "# ----";
    "$@" 2>&1; echo "# exit: $?"; } >> "$PHLOGO_WORK/evidence/$name.log"
}
```

> 规则：**原始输出只进 `$PHLOGO_WORK/evidence/`**；只有经过整理、非敏感、可长期保存的摘要才允许提交进仓库 `docs/refactor/_evidence/`（该目录在仓库中已存在）。禁止把含目标地址、凭据、token 的原始日志提交进仓库。

### 0.3 裁决体系（沿用旧计划的七类，语义不变）

`KEEP` / `KEEP AND DECOUPLE` / `EXTRACT` / `OPTIONAL ADAPTER` / `REMOVE` / `DEFER` / `INVESTIGATE`。
每条裁决必须带：对象（文件路径+行号）、裁决、理由、证据、回退方式。

---

## 1. 现状基线

本节严格区分四类来源，**不得混用**：

| 标签 | 含义 | 使用限制 |
|---|---|---|
| **【用户已确认】** | 用户在本次任务书/草案中明确声明 | 可作为设计前提，但涉及仓库状态时仍需 Phase 0 复测 |
| **【材料记载】** | 用户提供的调研包（`phlogo-docs-research.zip`）或草案文本中的记载 | 可能已过时（尤其涉及 Rust 路径的部分），必须标注为快照 |
| **【公开观察】** | 本计划撰写时（2026-12-10，Asia/Shanghai）对 GitHub 公开页面/公开 API 的**只读**观察，方法为网页抓取，**未克隆、未认证、未修改任何内容** | 只能当线索，Phase 0 必须以本地实测覆盖 |
| **【待实测】** | 尚未确认，Phase 0 必须实测 | 未实测前禁止据此写代码或文档结论 |

### 1.1 【用户已确认】

- 仓库原名 `Phlogo`，现已更名为 **PhlogoGnosis**；旧地址 `https://github.com/takomitkm/Phlogo` **可能有重定向但不得假设**，实际远端以 `git remote -v` 为准。
- 分支口径：旧 `main` 冻结为 `archive`（只读基线），裁剪改动在**新 `main`** 上做。
- 目标方向：把节点收集/测速/评分/订阅分发服务，裁剪为面向「Universal Network Path Measurement and Optimization Backend」的代码底座。
- 语言与构建体系：**必须继续用 Go**；不得重新引入 Rust / Cargo / Rust workspace / Rust crate / 为跨语言而设计的 C ABI、FFI / 没有实际必要的跨语言 RPC 层。
- 旧产品架构裁剪**已完成**，不得重做：删除旧管理 API、旧 Web 面板、旧订阅服务、旧 PostgreSQL / Apalis 架构、重新裁剪 `archive`、重建旧 worker 与服务体系。历史依据保留在 `docs/refactor/`。
- 本次必须交付**真正可运行**的核心与通用适配示例，不是只交架构文档。
- 本次**不得**实现正式的 Mihomo / Xray / sing-box 适配器，也**不得**创建这三个宿主的空壳目录。
- 本次**不得**把 MiaoSpeed WebSocket 协议作为核心通信协议；借鉴的是能力、指标与执行思想。
- 不得用固定延迟、随机数或 Mock 数据冒充真实测速（测试专用 Mock 可存在，但必须明确标注）。
- 不得把节点延迟伪装成端到端 Path RTT；不得把 `Unknown` 当作 `0`；不得把未测量当作健康。
- 不得覆盖其他贡献者的提交；不得用 TODO、占位符或虚假测试结果宣称功能完成。
- 不得只更新代码不更新文档；文档同步是正式交付内容。
- 不得实现没有实际必要的 Daemon（是否进入本次，以实际架构证据与必要性决定）。
- 不得为了 PQC、WASM、IPC 等概念强行增加依赖。

### 1.2 【材料记载】——用户新计划草案（`粘贴的内容.txt`，共 1781 行；撰写本计划时通读，2026-12-10）

草案是本次任务的**权威意图来源**，其全部条目必须被本计划吸收。核心条目（编号沿用草案章节）：

- §1 总体目标：PHLOGO 是独立、通用、可嵌入的网络路径测量与智能优选核心；不是代理客户端、不是协议实现、不是某代理软件的附属测速模块。目标宿主包含 Mihomo、sing-box、Xray、Clash Verge、游戏加速器、VPN、WireGuard / Tailscale 类工具、隧道/中转/网络调度软件。核心原则：**PHLOGO 定义自己的领域、接口、算法与测量语义；宿主适配 PHLOGO，而不是 PHLOGO 为某个宿主改变设计**。
- §2.1 技术栈：继续 Go，使用现有 Go Module 与标准库优先。
- §2.2 已完成裁剪（见 §1.1）。
- §2.3 需重点审计的现有目录：`domain/ engine/ measurement/ observability/ scheduler/ scoring/ selection/ storage/ config/`，以及仓库中实际存在的其他模块；逐一审计接口是否满足新领域模型、职责重复、未使用代码、错误依赖方向、是否需拆分合并、历史技术债；**优先复用经过测试的代码，不为重构而重写**。
- §2.4 重要历史约束：特别审计 `ewma-v1` 的历史算法语义及 golden fixtures、`engine/` 现有接口、`measurement/` 的 Matrix / Macro 机制、`scheduler/` 的并发与取消语义、`storage/` 的历史数据结构、`selection/` 的决策逻辑。**不能在不了解历史语义的情况下直接替换算法或数据模型**。
- §3 必读研究材料：优先检查 `docs/research/`、`docs/refactor/`、`docs/architecture/`；优先阅读 `docs/research/{RECOMMENDATIONS,EXISTING-IMPLEMENTATIONS,NETWORK-MEASUREMENT,PATH-MODEL,SELECTION-ALGORITHMS,HOST-INTEGRATION}.md` 与 `docs/refactor/{TRIM-DECISIONS,PRESERVED-COMPONENTS,POST-TRIM-ARCHITECTURE,FINAL-REPORT}.md`，以及 `docs/architecture/` 下 `SYSTEM-ARCHITECTURE.md`、`DESIGN-PRINCIPLES.md`、`DOMAIN-MODEL.md`、`ENGINE-CONTRACT.md`、`MEASUREMENT-ARCHITECTURE.md`、`MEASUREMENT-CATALOG.md`、`MACRO-EXECUTION.md`、`SCORING-AND-SELECTION.md`、`IDENTITY-AND-CATALOG.md`、`SCHEDULER.md`、`STORAGE.md`、`LIFECYCLE-AND-CONSISTENCY.md`、`REFERENCE-RESEARCH.md`、`IMPLEMENTATION-REPORT.md`。若研究文件尚未进入仓库：**不得假装已阅读**、不得把不存在的研究结论当事实、先记录实际缺失、再按已有证据继续、只对缺失部分补充必要调研。研究成果是证据不是设计指令，对每项建议重新检查兼容性、职责边界、是否解决实际问题、是否值得增加依赖、是否有更简单实现、测量偏差、平台限制、是否绑定某宿主、是否造成不必要抽象；采用/修改/否决理由同步记录到文档。
- §4 核心设计原则：4.1 不重实现代理协议与转发；可实现路径抽象、网络探测、测量执行、质量统计、候选比较、业务策略决策、历史数据管理、宿主接入契约、优选状态管理。4.2 不以任何宿主为中心，不把 Outbound / Proxy Group / Selector / URLTest / Balancer / Observatory 直接作为核心领域对象（可在适配层映射）。4.3 简洁优先：小型 Go interface、明确领域类型、接口组合、标准库网络类型、显式错误与生命周期、必要时能力分离；不为未来宿主预建大量接口；不重复封装标准库；一个概念只保留一个权威定义。4.4 依赖方向：`adapters/ → engine/ → Core（Measurement / Scoring / Selection）→ Scheduler → Storage`；硬性要求 Core 不导入具体宿主包、Core 不依赖 `adapters/`、Adapter 依赖 Core、Adapter 不修改 Core 领域语义、不允许循环依赖；实际依赖由代码职责决定，不必机械采用目录划分。
- §5 Path Domain Model：优选对象重点考虑 Path 而非简单 Node；需认真决定 Node / Hop / Path / Candidate / Endpoint / Workload / Target 的边界；5.1 **单个代理节点的延迟不能直接代表端到端质量**，必须区分节点连通性、节点入口延迟、节点出口延迟、Path 端到端延迟、实际业务连接延迟；宿主无法提供真实 Path Probe 时必须明确标注测量范围。5.2 身份与版本：内部 Path ID、外部宿主引用、Hop Identity、Endpoint Identity、配置代际、身份版本、快照版本；名称不是身份，更名不应导致历史数据丢失；结构或连接属性变化时应能识别旧结果是否失效；**不把宿主凭据与私钥复制进核心**。
- §6 Engine Contract 与 Host Integration：本次必须设计并实现 Core 所需的最小稳定契约，但**不实现** Mihomo / Xray / sing-box 正式适配器。6.1 宿主可能需提供：注册宿主、提供候选路径、获取 Path 元信息、获取路径能力、指定 Path 的 Stream Dial、指定 Path 的 Packet Dial、可选真实 Path Probe、被动业务统计、网络环境变化通知、获取优选结果、获取当前选择状态、提交实际选择结果、报告切换失败、更新或删除路径（不强制全部实现）。6.2 网络连接能力优先用 `context.Context` / `net.Conn` / `net.PacketConn` / `net.Dialer`；接口必须让宿主把探测流量**明确通过指定候选 Path** 发出；**不要默认使用本机直连**；不能让所有候选节点的测量实际都走同一条网络路径。6.3 能力协商：支持 TCP / UDP / 指定目标 Dial / 端到端探测 / 被动统计 / 实际路径切换 / 连接迁移 / 网络变化通知；不支持的能力必须明确表达，**不要伪造成功**。6.4 配置与一致性：PHLOGO 应能发现 Path 被删除/修改/重新创建、Hop 结构变化、网络接口变化、外部引用失效、旧测量结果过期；机制由 PHLOGO 定义，不要求宿主使用特定内部状态机。
- §7 Measurement Engine：完整借鉴 MiaoSpeed 的有价值测速能力、测试指标与执行思想，但**借鉴能力与算法，不照搬客户端架构**。7.1 保留并审计 Matrix / Macro（Matrix 定义指标、输入参数、输出类型、单位、失败语义、版本、所需能力；Macro 执行底层测量、管理资源、输出原始样本、支持多 Matrix 共享一次执行结果、管理超时与取消、支持部分结果、错误隔离；避免重复连接/重复传输/不必要开销）。7.2 Reachability（TCP 连通性、UDP 可达性、TLS 握手、QUIC 握手、超时、连接错误分类、协议可用性）。7.3 Latency（DNS、TCP Connect、TLS Handshake、QUIC Handshake、RTT、TTFB、最大延迟、总耗时、平均延迟；各阶段时间独立记录）。7.4 Stability（Jitter、Median、P50/P95/P99、Packet Loss、Burst Loss、连续失败、RTT 波动、长时间连接稳定性、重传信息；区分主动测量推断与宿主提供的实际 TCP/QUIC 统计）。7.5 Throughput（下载、上传、平均/最大下载速度、平均/最大上传速度、每秒速度序列、总传输量、短时吞吐、持续吞吐、并发、超时、重试、失败状态；必须借鉴 `SPEED_AVERAGE`、`SPEED_MAX`、`SPEED_PER_SECOND`；不能只提供接口或固定结果，测试必须真实传输数据；主动测速必须具备最大传输字节数、最大执行时间、最大并发、请求间隔、取消机制、全局流量预算、单 Path 流量预算；优先参考 sing-box PR #4398 的有限字节探测思路，但必须评估偏差，不能直接照搬）。7.6 MiaoSpeed 能力完整映射：逐项核查 `TEST_PING_RTT`、`TEST_PING_CONN`、`TEST_PING_MAX_RTT`、`TEST_PING_MAX_CONN`、`TEST_PING_TOTAL_RTT`、`TEST_PING_TOTAL_CONN`、`TEST_PING_SD_RTT`、`TEST_PING_SD_CONN`、`TEST_HTTP_CODE`、`SPEED_AVERAGE`、`SPEED_MAX`、`SPEED_PER_SECOND` 的实际测量行为、计算公式、单位、数据来源、是否重复测量、能否共享 Macro、是否适用于真实 Path、与新模型的映射关系；**不能只照搬枚举名称**。7.7 UDP / STUN / NAT（UDP 请求响应、连通性、STUN Binding、外部映射地址、NAT Mapping Behavior、NAT Filtering Behavior、NAT 类型判定、IPv4/IPv6；必须区分 UDP 不可达、UDP 被阻断、STUN 服务不可用、测量条件不足、成功但无法判定 NAT 类型；不能把不确定结果伪装成确定 NAT 类型）。7.8 IP Stack（IPv4、IPv6、多地址、网络栈连通性比较、不同 IP Family 的测量关联；不能把本机 IPv6 能力当作代理出口 IPv6 能力）。7.9 GeoIP（入口 IP、出口 IP、ISP、ASN、ASN Organization、国家、地区、时区；数据源可替换；GeoIP 查询失败不得等同于 Path 连接失败）。7.10 Passive Telemetry（实际流量速率、业务 RTT、TCP 重传、QUIC 统计、连接失败、业务中断、拥塞信息、实际流量需求；必须记录对应的 Path、时间与来源；没有实际业务需求时低吞吐不能判定路径性能差；被动统计不得与主动探测数据混淆）。7.11 Script（研究 MiaoSpeed 脚本能力，设计 PHLOGO 自己的脚本扩展机制；明确输入输出、执行时间、CPU 限制、内存限制、输出大小限制、文件访问、网络访问、取消、错误处理；不能让脚本绕过 Scheduler 随意访问系统资源；选择真正具有隔离能力的执行机制；不得为引入 WASM 而引入 WASM，也不得仅靠 API 约定声称实现了安全沙箱）。7.12 Measurement Provenance（Path ID、Path Revision、Measurement Type、Timestamp、Target、Protocol、Probe Method、Measurement Source、Network Interface、Local/Remote Address（注意隐私）、Success/Failure、Metrics、Confidence、Validity、Expiration；必须区分 Unknown / Zero / Failed / Unsupported）。
- §8 Scheduler：支持单次、周期、手动触发、Path 指定、Target 指定、Workload 指定、Matrix 指定、Macro 指定、Profile、多 Path 并发、单 Path 并发限制、全局资源限制、超时、重试、取消、进度、任务状态、失败记录、网络环境变化、配置变化后的任务失效；不同 Macro 应有不同资源预算，大流量测速不得阻塞低成本延迟探测；必须避免 Goroutine 泄漏、连接泄漏、重复调度、无限重试、不受控后台任务、配置代际失效后继续应用旧结果；支持 Adaptive Probe Interval、Lazy Probing、Idle Suspension。
- §9 Decision Engine：不能只把所有指标加权相加取最高分。9.1 硬约束（不可达、不支持目标协议、超过最大延迟、不满足最低可用性、不满足 Workload 约束、测量结果过期、必须指标缺失）。9.2 Workload Policy 至少覆盖 Online Game / Voice / Video / Download / Web / General VPN（草案给出默认参考指标，**不是硬编码固定策略**，必须允许扩展与自定义）。9.3 稳定性机制：EWMA、Median/Percentile、Hysteresis、Minimum Dwell Time、Cooldown、Consecutive Failure Threshold、Recovery Threshold、Confidence、Cold Start、Exploration；避免频繁切换，也避免长期停留在已恶化的 Path。9.4 可解释输出：每次推荐至少说明为什么选该 Path、为什么排除其他候选、用了哪些指标、哪些指标缺失、数据新鲜程度、置信度、策略 ID、当前决策有效期、重新评估条件；保留现有 `ewma-v1` 的兼容性审计与 golden fixtures，**不要为了新算法破坏历史可验证语义**。
- §10 Adapters：最终项目必须拥有独立的 `adapters/` 目录，不是空目录也不是未来计划列表，必须有实际实现。10.1 建议结构 `adapters/README.md`、`adapters/generic/`、`adapters/standalone/`（可按 Go 包组织与实际依赖调整，不强制拆多 Go Module）。10.2 Generic Adapter 要求：使用 PHLOGO 自己定义的 Engine Contract；不依赖任何特定代理软件；能接收宿主提供的路径目录；能为不同 Path 提供不同 Dial 能力；能执行真实的指定 Path 探测；能将测量结果提交给 Core；能获取 Recommendation；能将选择结果返回给调用者；能处理配置代际与路径失效；能处理取消、错误与资源释放；优先用 `net.Conn` / `net.PacketConn` / `context.Context`；不应成为巨大的通用框架。10.3 Standalone Adapter / Reference Host：必须实际可运行，能独立启动、配置多个候选 Path、执行真实网络探测、展示不同 Path 的测量结果、展示评分与排序、展示最终 Recommendation、展示选择原因、观察路径质量变化、验证切换阈值与滞回机制、处理 Path 故障与恢复；**必须有真实的网络执行路径**，不得仅用固定延迟、随机数或 Mock 作为最终演示（测试专用 Mock 可存在但须明确标注）；若示例宿主只能使用直接网络连接，必须明确它验证的是直连路径，**不得宣称已验证代理隧道端到端质量**。10.4 可试用性：提供可运行命令、示例配置、配置说明、运行输出、测试目标、常见错误说明；开发者应能在不修改 Core 的情况下运行示例；至少提供一套本地可复现演示场景与一套真实网络环境可用测试配置。10.5 未来正式适配器目录本次**不创建空壳、不实现正式集成、不提前引入对应宿主依赖**。10.6 Adapter 是依赖 Core 的边界层，负责映射、真实 Dial/Probe、可选 Telemetry、接收 Recommendation、把选择结果交还宿主；**不负责重新实现评分与选择算法**；Core 不应反向导入 Adapter。
- §11 IPC / Daemon / Library：独立评估 Embedded Library 与 Local Daemon（Unix Domain Socket / Windows Named Pipe / 本地 HTTP / 其他轻量协议）两种模式；必须结合实际用户与集成场景决定 Library 是否为主模式、是否值得提供 Daemon、是否需要稳定跨语言协议、是否需要 CLI、API 如何版本化；**不要为了通用性同时实现所有集成方式**；本次必须保证 Embedded Library 与参考适配器的使用路径清晰；Daemon 是否进入本次以实际架构证据与必要性决定。
- §12 Path Switching 与 Connection Lifecycle：必须区分 New Connection Selection、Per-Flow Stickiness、Session Affinity、Existing Connection Interruption、TCP Connection Migration、QUIC Connection Migration、UDP Flow Switching、MPTCP Multi-Path；**选择新路径不代表已有连接可以无损迁移**；默认 PHLOGO 只输出建议，不直接修改系统路由或终止连接；宿主明确决定是否允许中断/迁移/只影响新连接/按应用或目标管理路径/保持已有会话；PHLOGO 必须支持宿主报告实际选择结果及失败情况。
- §13 Security & Privacy：设计并实现 Path ID 校验、宿主身份、API 版本、探测目标限制、SSRF 防护、请求超时、并发限制、请求取消、敏感数据脱敏、历史数据最小化、本地存储安全、IPC 访问控制（若实现 Daemon）；不把代理节点密码与私钥复制进 Core；尽可能由宿主提供受控 Dial / Probe；审计现有 `fetch/`、`observability/`、`payload-crypto/` 决定实际保留哪些能力；**不要因为历史上存在 XChaCha20-Poly1305 就强制将其引入新的核心执行链路**；PQC 独立评估（对称 AEAD、PQC KEM、PQC Signature、TLS 后量子密钥协商），PQC 不是路径优选算法的一部分，没有真实通信安全需求时不要新增 PQC 依赖。
- §14 Storage：保存 Path 元信息、测量结果、原始样本、统计数据、历史趋势、推荐记录、实际选择反馈、配置代际信息；要求可追溯、有时间戳、可过期、可清理、支持进程重启、不破坏历史结果语义、支持合理保留策略；优先轻量本地持久化；**不重新引入旧版 PostgreSQL / Redis / Apalis / 消息队列**；若需更换现有 JSON 存储，必须给出性能、可靠性与依赖成本依据。
- §15 Performance & Resource Budget：以低资源环境为设计目标，考虑空闲 CPU、活跃 CPU、内存、磁盘写入、探测流量、并发数、启动时间、电池消耗、Metered Network、后台运行；支持 Lazy Probing、Adaptive Probe Interval、Idle Suspension、Bounded Concurrency、Cancellation、Probe Budget；主动测速不得无限制占用带宽；不因提升测试数量破坏宿主正常业务；提供真实 Benchmark 与资源使用证据。
- §16 Dependency Management：执行 `go mod tidy`、`go mod graph`、`go mod why -m all`；优先标准库；不为抽象引入框架；不引入没有实际必要的数据库、消息队列、完整代理内核、Web 管理框架、大型依赖注入框架、不必要的 RPC 框架；新增依赖须报告使用目的、为什么标准库不够、维护状态、许可证、资源成本、是否可替代；Core 与 Adapter 的依赖分开审计。
- §17 测试与验证：17.1 Unit（Path Identity、Path Revision、Catalog Snapshot、Measurement Normalization、Unknown、Failed、Unsupported、EWMA、Percentile、Jitter、Packet Loss、Candidate Filtering、Workload Policy、Hysteresis、Cold Start、Failure/Recovery、Recommendation Explanation）。17.2 Network（使用本地可控测试服务器，覆盖 TCP Connect、HTTP、TLS、DNS、RTT、TTFB、上传、下载、持续吞吐、并发、超时、取消、UDP、STUN、GeoIP Mock、IPv4、IPv6、部分失败、网络变化）。17.3 Scheduler（并发限制、超时、取消、重试、重复任务、资源预算、Path 失效、配置代际变化、Goroutine 泄漏、连接泄漏）。17.4 Adapter（必须验证 Generic 与 Standalone：能否正确注册 Path、能否使用指定 Dial、**是否真正通过指定路径执行测量**、能否提交结果、能否取得推荐、能否处理路径变化、能否正确释放资源；**不得仅通过接口编译宣称 Adapter 完成**）。17.5 Network Simulation（适当使用 Linux `tc netem`、本地 TCP/UDP 测试服务器、可控 HTTP 服务、可控延迟与带宽限制；构造不同 RTT、Jitter、Packet Loss、Burst Loss、吞吐上限、临时断网、恢复、延迟突变、带宽突变；验证算法是否真正做出合理选择）。17.6 Benchmark（必要时对比 PHLOGO、sing-box URLTest、Xray Observatory / leastPing、Mihomo url-test，使用相同路径、目标与测量条件；不能只比较分数，需比较测量开销、实际响应、稳定性与切换行为；缺乏可比真实环境时明确记录限制，**不得伪造结果**）。17.7 Go CI 至少执行 `gofmt -l .`、`go vet ./...`、`go test ./...`、`go test -race ./...`、`go build ./...`，增加合理 Fuzz 与 Benchmark；所有实际测试结果必须可核查；保留现有 GitHub Actions 中有效的检查并同步更新。
- §18 最终目录组织：以现有仓库为基础调整，参考结构包含 `domain/ engine/ measurement/{netmacro,scriptmacro} scheduler/ scoring/ selection/ storage/ observability/ config/ adapters/{generic,standalone,README.md} cmd/phlogo-demo/ examples/{config,integrations} docs/{research,refactor,architecture,implementation,adapters} .github/ go.mod go.sum README.md`；这是参考结构不是强制拆包清单，合并更简单就合并，不要为目录整齐创建大量单文件包；**但 `adapters/` 必须实际存在并包含可运行实现**。
- §19 文档同步要求：新增或更新 `docs/architecture/`（`PRODUCT-BOUNDARY.md`、`SYSTEM-ARCHITECTURE.md`、`DESIGN-PRINCIPLES.md`、`PATH-MODEL.md`、`DOMAIN-MODEL.md`、`ENGINE-CONTRACT.md`、`MEASUREMENT-ENGINE.md`、`MEASUREMENT-CATALOG.md`、`MACRO-EXECUTION.md`、`DECISION-ENGINE.md`、`HOST-INTEGRATION-API.md`、`CONNECTION-LIFECYCLE.md`、`STORAGE.md`、`SCHEDULER.md`、`SECURITY.md`、`PERFORMANCE.md`、`DEPENDENCY-BOUNDARIES.md`、`LICENSING.md`、`REFERENCE-RESEARCH.md`）、`docs/adapters/`（`README.md`、`GENERIC-ADAPTER.md`、`STANDALONE-ADAPTER.md`、`ADAPTER-DEVELOPMENT.md`、`HOST-CAPABILITY-MAPPING.md`）、`docs/implementation/`（`ROADMAP.md`、`MIGRATION.md`、`TEST-STRATEGY.md`、`BENCHMARKS.md`、`IMPLEMENTATION-REPORT.md`）；同时同步根 README、`docs/architecture/README.md`、`docs/refactor/README.md`、`docs/THIRD_PARTY.md`、现有依赖说明、CI 配置、示例配置、API 文档、Adapter 使用说明。文档准确性要求：历史文档必须区分历史实现 / 当前实现 / 已废弃设计 / 当前架构 / 尚未实现的计划；不得把计划写成实际能力；不得在 README 中宣称已支持 Mihomo、Xray 或 sing-box 集成；必须说明如何从 Core 开始编写自己的 Adapter；必须给出从零到成功运行 Generic / Standalone Adapter 的完整步骤。
- §20 实施计划：Phase A 基线核查 → Phase B 领域模型与架构（先确定架构再大规模改代码）→ Phase C 核心实现 → Phase D Adapter 实现（不得实现正式 Mihomo/Xray/sing-box Adapter）→ Phase E 验证与优化 → Phase F 文档与交付。
- §21 明确禁止的做法（20 条，本计划在 §5 完整吸收并展开）。
- §22 最终验收标准（Core / Measurement / Decision / Adapters / Quality 五组勾选清单）。
- §23 最终实施报告：`docs/implementation/IMPLEMENTATION-REPORT.md` 记录 21 项内容，每项功能必须标记「已完整实现并验证 / 已实现但存在限制 / 尚未实现」，**不能把未来计划当作已完成能力**。

### 1.3 【材料记载】——调研包（`phlogo-docs-research.zip`，`docs/research/` 共 11 个 md，1537 行）

撰写本计划时通读全部 11 个文件（2026-12-10）。文件清单与要点：

| 文件 | 行数 | 关键结论（均为该文件自述，证据等级见文件内标注） |
|---|---|---|
| `README.md` | 68 | 证据等级标签体系：Released / Merged / Open PR / Discussion-Issue / Research-Standard / Marketing Claim / Unverified，**不得混用** |
| `RECOMMENDATIONS.md` | 208 | ① 必须补三条产品边界：不提供数据面；推荐结果是**集合 + 权重 + 理由**而非单一最优；存量连接与新连接推荐语义不同。② 成熟的优选实现只有三个且全部内嵌在代理核心里；**不存在可直接使用的通用优选后端**（最重要的负面结论）。③ 值得借鉴排序：Xray `strategy_leastload.go`、Xray `app/observatory/burst/*`、sing-box `protocol/group/urltest.go`、sing-box PR #4398（Open PR）、Mihomo `adapter/outboundgroup/*` + `healthcheck.go`、Tailscale `net/netcheck`、Xray discussion #6752。④ 不值得重造：HTTP 探测与延迟测量、节点级测活测速、代理协议实现、会话粘性、内核级多路径、DPLPMTUD。⑤ 主流核心的缺口：按业务类型选择、被动流量反馈参与决策、可供外部写入测量结果的接口、吞吐作为选择依据、目标地址维度的路径质量、未测量 ≠ 健康、突发丢包。⑥ 游戏加速器可抽象四条：UDP 质量单独测量、突发/连续丢包用 RFC 3611 §4.7.2、抖动用分位数、目标必须由宿主指定；不值得抽象：多路径聚合、RL 选路、「被封自动切换」营销描述。⑦ 测量方式：本机主动探测 + 宿主被动统计互补；**必须避免用远端测速结果冒充本机路径质量**。⑧ 实时 vs 长期指标分工：高成本指标通过约束过滤间接影响实时选择。⑨ 集成方式：本地 Daemon + UDS / Named Pipe / 本地 HTTP；不推荐 C ABI、WASM、宿主内置插件。⑩ 第一版能力 V1-1~V1-7 与明确不做清单；分期 M0~M4。⑪ 与现有代码衔接表；**许可证提醒：PHLOGO 为 AGPL-3.0，MiaoSpeed 为 AGPL-3.0（已核实），sing-box / Mihomo / Xray 许可证本次未逐项核实；通过外部进程或协议调用不豁免许可证义务**，`docs/THIRD_PARTY.md` 须同步更新 |
| `PATH-MODEL.md` | 147 | 现状只有单跳单端点模型，无法表达多跳、入口差异、目标差异、建立方式差异。三层模型：**PathTemplate（静态拓扑）/ PathInstance（决策对象）/ Observation（决策输入）**；`path_id = H(entry_interface, elements[], transport, target_scope, constraints[])`；`target_scope` 三档（具体 endpoint / ASN+端口 / 目标类别）；`transport` 与 `entry_interface` 必须在键里；`elements[]` 复用既有 identity 指纹逻辑；入口/中间/出口角色区分；路径有效性需 `valid_since` / `last_validated_at` / `validation_state` 与失效原因（与「延迟高」严格区分）；MPTCP / QUIC / DPLPMTUD / Happy Eyeballs 概念边界（**PHLOGO 不能靠 QUIC 迁移去搬一个 TCP 连接**）；workload 差异表；**第一版不建议做多跳编排** |
| `HOST-INTEGRATION.md` | 126 | 三核心控制面能力表：都能读测量结果、**都不能写入测量结果**、都能强制选择（sing-box Clash API、Xray gRPC + override、Mihomo REST）。八种集成方式比较与结论。Mihomo 接入路径与冲突（`PUT` 钉住后内置 url-test 被旁置；`lazy` 默认 true）；sing-box `interrupt_exist_connections`；Xray `SetOverrideTarget` 单向。Clash Verge Rev / WireGuard / Tailscale / 游戏加速器 / NAT 穿透工具的集成现实。最小接口面 `GET /v1/paths`、`POST /v1/paths`、`POST /v1/observe`、`GET /v1/recommend?workload=&target=`、`GET /v1/health`（含 `api_version` 与 `capabilities[]`）；fail-open 要求；未核实项清单 |
| `NETWORK-MEASUREMENT.md` | 143 | 逐指标方法与局限表（Availability、DNS、TCP Connect、TLS/QUIC 握手、RTT、TTFB、Jitter、Packet Loss、Burst Loss、Throughput、Retransmission、Passive Feedback、MTU）；探测方式差异表（ICMP / TCP / UDP-QUIC / HTTP(S)）；对 9 条注意事项的逐条回应（全部成立）；建议数据结构 `MetricSample`（`value: null` + `measured: false` 表示未知、禁止用 0 表示未知；`stat` + `window` 必须随数值携带；`source.probe` 与 `target.protocol` 分离；`observer` 区分 local / `remote:<id>`；`confidence` + `reason[]` 可解释；`path_id` 必须含目标维度；`stale` 显式标记）与 `PathMeasurement`（`eligible`、`excluded_by[]`、`rank_key[]`、`hysteresis_state`）；实时 vs 长期指标表；未核实项 |
| `SELECTION-ALGORITHMS.md` | 102 | 算法比较表（单指标排序、加权评分、先过滤约束再排序、Lexicographic、Pareto、按 workload 的策略集）；结论：**主流核心实际采用「单指标排序 + 少量硬约束」，Xray `leastLoad` 可概括为「硬约束过滤 → Lexicographic 排序 → 集合内随机分散」，正是第一版骨架**。防抖机制表（EWMA 只用于长期画像不用于实时切换判据；滑动窗口；中位数；分位数 P50 实时 / P95-P99 画像；**必须采用相对滞回**；最小驻留；失败衰减而非驱逐；恢复比故障更保守；置信度必须采用；cold start 标记 unknown + 探索配额；探测频率自适应；**必须采用集合 + 权重避免多客户端过载**）。现有实现缺陷清单（`minDelay == 0` 哨兵冲突、从未 `Touch()` 的组只探测一次、`leastPing` 系统性偏斜、探测正常但吞吐塌陷不切换、外部固定选择旁置内置优选、「没有观测数据的假设存活」）。建议决策流水线五段（硬约束过滤 → 置信度检查 → workload Lexicographic 排序 → 滞回与驻留 → 输出候选集合）。明确不做：固定权重公式、机器学习选路、第一版 Pareto、直接照搬某项目算法 |
| `SECURITY-AND-RESOURCE-BUDGET.md` | 90 | IPC 鉴权表（UDS `0600` + `SO_PEERCRED`；Named Pipe DACL；本地 HTTP **必须 Bearer token**，`127.0.0.1` 不等于只有我能访问；gRPC 需鉴权）。探测攻击面表（SSRF 目标白名单/黑名单含 link-local、loopback、RFC 1918、云元数据 `169.254.169.254`；不跟随重定向；解析后校验最终 IP 防 DNS 重绑定；强制字节上限与总超时；每目标速率限制、全局并发上限、日流量上限；**禁止跳过 TLS 校验**；RFC 9000 §8.2「先验证后使用」→ 未通过验证的路径不得被推荐为可用）。隐私表（目标地址脱敏/哈希；凭据永不返回，只返回不透明 `path_id`；时间序列本地保留可配；不做跨用户聚合；日志默认不记录目标与凭据）。资源预算表（全局并发 ≤ 8、移动端 ≤ 4；单目标基线 ≥ 60 s，Xray `burstObservatory.interval` 最小 10 s 是官方硬下限；单次吞吐探测字节上限 ≤ 256 KiB，PR #4398 默认 `262144`；日探测流量默认 ≤ 50 MiB；空闲判定用 `idle_timeout`；单次探测总超时 ≤ 5 s；所有探测必须可取消）。插件隔离与故障传播（PHLOGO 崩溃不应拖垮宿主 → 独立进程；宿主必须能 fail-open；第一版不需要复杂沙箱） |
| `GAME-ACCELERATION.md` | 100 | 游戏加速器侧的可抽象需求与不可抽象项（详见 `RECOMMENDATIONS.md` §6）；无公开实现 |
| `EXISTING-IMPLEMENTATIONS.md` | 302 | 三核心实现细节与源码阅读记录。**sing-box 事实（2026-12-10 源码阅读）**：最新 release **v1.14.8（2026-12-06）**，默认分支 `testing`（无 `dev`）；`common/urltest/urltest.go` 约 165 行、`protocol/group/urltest.go` 约 558 行；配置默认 `url=https://www.gstatic.com/generate_204`、`interval=3m`、`tolerance=50ms`、`idle_timeout=30m`；发 `HEAD`、计时到响应头、截断 `uint16` ms；切换条件 `delay + tolerance < 当前最小值`；无中位数/滑动窗口平滑；Issue #4397 state=open（2026-08-07 创建，最后更新 2026-10-08，2 评论，作者 `zydo`）；PR #4398 **open/unmerged**、`mergeable_state=dirty`、45 commits，GitHub 汇总 375 files / +22634 −6047，**但绝大多数为无关 upstream 改动**（head.ref 与 base.ref 同为 `testing` 的整树快照），真正相关仅 `protocol/group/urltest.go`（+429/−7）与 `protocol/group/urltest_test.go`（+304 新增） |
| `COMPETITIVE-LANDSCAPE.md` | 118 | 竞品格局与定位判断 |
| `REFERENCES.md` | 133 | 引用清单与**未核实清单**（执行 agent 引用前必须先看这份清单） |

> **【材料记载】的重要冲突**：调研包多处仍按 Rust workspace 描述现状（如 `crates/domain/src/node.rs`、`crates/checker-miaospeed`、`crates/scoring`、`crates/database` + `migrations/`、`crates/distribution`）。这与 §1.1 的 Go 现状冲突，判定为**旧快照**，执行时以 Go 现状为准，并在引用这些段落时显式标注「材料记载的旧快照」。

### 1.4 【公开观察】计划撰写时的只读观察（2026-12-10，方法：公开网页/公开 API 抓取，未克隆、未认证、未修改）

以下每一条都必须在 Phase 0 用本地命令复测覆盖；**任何一条与实测不符，都记入偏差台账并以实测为准**。

| 观察项 | 观察结果 | 用途 |
|---|---|---|
| `https://github.com/takomitkm/PhlogoGnosis` | 返回 404（页面文案为「仓库不存在或需要认证访问」） | 说明**公开层面未见更名后的仓库**；不得据此断言用户未改名，只能说明公开不可见 |
| `https://github.com/takomitkm/Phlogo` | 可访问，默认分支 `main` | 旧地址当前公开可访问 |
| 根 README（`main`） | 明确写 **Go Core**，自述为「engine-independent core for proxy network measurement, scoring and path selection」；列出 `engine/`（Engine Contract）、`domain/`、`measurement/`（含 `netmacro`、`scriptmacro`、`defaults`）、`scheduler/`、`storage/`、`scoring/`（`ewma-v1` baseline）、`selection/`、`config/`、`observability/`；明示 **"No Mihomo, Xray, or sing-box adapter is implemented"** | 佐证 Go 现状与包清单；佐证适配器尚未实现 |
| 根目录公开条目（contents API，17 项） | `.github`、`.gitignore`、`LICENSE`、`README.md`、`assets`、`config`、`docs`、`domain`、`engine`、`go.mod`、`go.sum`、`measurement`、`observability`、`scheduler`、`scoring`、`selection`、`storage` | **未见 `adapters/`、`cmd/`、`examples/`**；也未见 `migrations/`、Dockerfile |
| `go.mod`（`main`） | `module github.com/takomitkm/Phlogo`、`go 1.26.0`、唯一直接依赖 `github.com/google/uuid v1.6.0` | 佐证模块路径与依赖极简；模块路径仍含 `Phlogo` |
| 分支页 | 仅 3 个分支：`main`、`rust-core`、`archive`（均更新于 Dec 10, 2026） | **`archive` 已存在**；另存在草案未提及的 `rust-core` |
| `docs/` 公开条目 | `THIRD_PARTY.md`、`architecture/`、`archive/`、`golang-port/`、`refactor/`（其余被截断） | **未见 `docs/research/`** → 调研材料很可能只在仓库外 |
| `docs/architecture/README.md` | 列出 17 篇架构文档与包映射表；明示 `docs/refactor/`（Rust trim）与 `docs/golang-port/`（Rust→Go port）为**历史记录，非当前架构** | 佐证历史文档定位；佐证 `docs/research/` 未被纳入 |
| `docs/architecture/` 公开条目 | 含 `DEPENDENCY-BOUNDARIES.md`、`DESIGN-PRINCIPLES.md`、`DOMAIN-MODEL.md`、`ENGINE-CONTRACT.md`、`IDENTITY-AND-CATALOG.md`、`IMPLEMENTATION-REPORT.md`、`LICENSING.md`、`LIFECYCLE-AND-CONSISTENCY.md`、`MACRO-EXECUTION.md`、`MEASUREMENT-…`（其余被截断） | 与草案 §3 必读清单大体对应 |
| `docs/refactor/` 公开条目 | 至少 12 个文件：`CODE-INVENTORY.md`、`CURRENT-ARCHITECTURE.md`、`DATA-MIGRATION.md`、`DEPENDENCY-GRAPH.md`、`FINAL-REPORT.md`、`POST-TRIM-ARCHITECTURE.md`、`PRESERVED-COMPONENTS.md`、`PhlogoGnosis-审计与裁剪-执行计划.md`、`README.md`、`REMOVED-FEATURES.md`（另 2 项被截断，含 `_evidence/`） | **八份目标文档已存在同名文件** → 本次是「审计并更新/对齐」，不是「新建」 |
| `docs/architecture/IMPLEMENTATION-REPORT.md`（部分） | `engine/contract.go` 定义小型可选接口 `CatalogSource`、`StreamDialer`、`PacketDialer`、`ConfigRevision`、`OptimizationSink`；不支持能力返回 `ErrCapabilityUnsupported`（无假成功路径）；`DialStream` 返回 `net.Conn`、`DialPacket` 返回 `net.PacketConn`；选择经 `OptimizationSink.Apply` 独立步骤；Fakes 仅测试用（`engine/contract_test.go`）；测量能力表显示 TCP/HTTP 延迟、下载/上传真实字节传输、UDP 连通性等已实现并附测试证据 | 现有 Engine Contract 与测量能力基线；**注意草案还要求被动遥测、网络变化通知、真实 Path Probe 等能力，可能需要扩展** |
| `.github/workflows/` | 仅 `go-verify.yml` 一个 workflow | CI 现状单一 |
| `go-verify.yml` | job `verify`（ubuntu-latest，timeout 30 min），步骤：`gofmt` → `go vet ./...` → `go build ./...` → `go test ./...` → `go test -race ./...` → `go test -run '^$' -bench . -benchtime=1x ./...` → `go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain`；触发 push `main` + PR + workflow_dispatch | CI 已覆盖草案 §17.7 的基本项；缺口是 adapter 集成测试、netem 场景、golden fixtures 校验 |
| 沙箱 `curl` 直连 GitHub API | 返回 `{"error":"connection_not_active"}` | 执行环境若同样无直连网络，需改用可访问通道或本地已有克隆 |

### 1.5 冲突与取舍（含与旧计划的差异）

| # | 冲突 | 取舍 | 理由 |
|---|---|---|---|
| C1 | 任务背景称仓库已更名 `PhlogoGnosis`；公开观察显示 `PhlogoGnosis` 404、`Phlogo` 可访问且 `go.mod` 模块路径仍为 `github.com/takomitkm/Phlogo` | **不猜测**。文档统一写 `PhlogoGnosis`，但远端 URL、模块路径、克隆地址一律以 `git remote -v` 与 `go.mod` 实测为准；Phase 0 设「命名/远端一致性核对」闸门 | 用户明确要求不得自行猜测远端 URL |
| C2 | 任务背景给出「旧 main 冻结为 archive → 再从 archive 新建 main」的顺序闸门；公开观察显示 `archive` **已存在**，且另有 `rust-core` | Phase 0 **先判定** `archive` 是否即冻结基线、`main` 是否为其后代、`rust-core` 是什么；若冻结已完成则**跳过**重命名与推送步骤，只做校验与记录 | 重复执行 `git branch -m main archive` 会破坏现状 |
| C3 | 调研包按 Rust workspace 描述现状；用户草案与公开观察均为 Go | **以 Go 为准**；调研包中 Rust 路径一律标注为旧快照；不得据此引入 Rust/Cargo/crate | 用户草案 §2.1 + §21.1，且有 `go.mod`/CI/README 佐证 |
| C4 | 旧计划以「六专题审计 + 七类裁决 + 8 份 `docs/refactor/` 交付」为骨架；用户已完成一轮裁剪 | **不重做裁剪**；`docs/refactor/` 八份文档改为「审计并更新/对齐」；本次范围是 Path 模型、Workload、被动遥测、可解释推荐、`adapters/`、演示与文档同步 | 用户草案 §2.2 明确不得重新执行已完成的裁剪 |
| C5 | 用户草案 §5 强调 Path/Hop/Candidate/Endpoint/Workload/Target；调研包建议三层模型 PathTemplate / PathInstance / Observation 且第一版不做多跳编排 | **两者合并**：采用三层模型作为实现结构，把用户术语映射进去（Path 拓扑 = PathTemplate；Candidate = PathInstance；测量样本 = Observation；Hop = 路径元素）；**多跳仅建模不编排**，标 `DEFER` | 兼顾用户意图与调研结论（样本量与验证成本不足） |
| C6 | 用户草案 §9.3 要求 EWMA 等平滑机制；调研包建议 EWMA 只用于长期画像、不用于实时切换判据 | **实时判据用窗口分位数 + 相对滞回**；`ewma-v1` 保留为节点/长期画像与兼容基线，**golden fixtures 不得破坏** | 草案 §9.4 明确要求保留 `ewma-v1` 兼容性审计与 golden fixtures |
| C7 | 用户草案 §9 要求「不能只加权相加」；调研包建议输出「候选集合 + 权重 + 理由」 | 采用「硬约束过滤 → 置信度门槛 → workload Lexicographic 排序 → 滞回/驻留 → Top-N + 权重 + 理由」；`ewma-v1` 分数不得直接当作实时排序键 | 两份材料方向一致 |
| C8 | 调研包推荐「本地 Daemon + UDS/Named Pipe/HTTP」；用户草案 §21.14 禁止实现没有实际必要的 Daemon | **本次只保证 Embedded Library 路径 + 参考适配器**；Daemon 标 `DEFER`，在 `docs/implementation/ROADMAP.md` 写明触发条件与最小接口面草案 | 草案禁止项优先 |
| C9 | 调研包 §11 建议保留 `crates/checker-miaospeed` 作为远端 observer；用户已完成裁剪且草案要求不得重新引入旧服务体系 | **不复活 miaospeed checker**；MiaoSpeed 只作为**能力与指标映射的参考来源**（草案 §7.6 的 12 项指标），并在 provenance 中明确 `observer` 语义（`local` vs `remote:<id>`） | 草案 §2.2 + §7.6 |
| C10 | 旧计划最终报告第 5 问为「workspace 剩多少 crate」；仓库已为 Go | 报告模板中该问**改写为「workspace/模块剩多少（Go package 数与目录清单）」**，并注明 crate 口径随 Rust→Go 迁移失效 | 保持报告可填、不误导 |
| C11 | 调研包与草案都提到 AGPL-3.0 与第三方许可证 | 任何新增依赖、代码引用、外部进程/协议调用都必须同步更新 `docs/THIRD_PARTY.md`；许可证未逐项核实前标 `INVESTIGATE` | `RECOMMENDATIONS.md` §11 明确「通过外部进程或协议调用不豁免许可证义务」 |

### 1.6 【待实测】——Phase 0 开工前置清单

以下每一项都必须在 Phase 0 用命令实测并留证，**不得用本计划或调研包的记载代替**：

1. 仓库实际名称与远端 URL（`git remote -v`）；是否已更名为 `PhlogoGnosis`；旧地址是否重定向。
2. 当前 HEAD、分支列表、远端分支列表（`git branch -vv --all`、`git ls-remote --heads origin`）。
3. `archive` 是否存在、是否等于旧 main 的冻结 SHA；`main` 是否为 `archive` 的后代；`rust-core` 是什么（提交信息、是否含 Rust workspace、是否早于 Go 迁移）。
4. 工作区是否干净（`git status --porcelain=v1 -uall`）。
5. 根目录结构：是否已存在 `adapters/`、`cmd/`、`examples/`、`migrations/`、Dockerfile、`.golangci*`、`Makefile`。
6. `go.mod` / `go.sum`：module 路径、Go 版本、直接与间接依赖。
7. Go 工具链版本与 `go env` 关键项（`GOFLAGS`、`GOMODCACHE`、是否离线）。
8. 包清单与导出符号清单（`go list ./...`、每包 `go doc`）。
9. 现有测试清单与基线结果（`go test ./...`、`go test -race ./...`、fuzz、bench smoke）。
10. `docs/` 实际结构：`docs/architecture/`、`docs/refactor/`、`docs/research/`、`docs/golang-port/`、`docs/archive/`、`docs/implementation/`、`docs/adapters/` 是否存在及各自文件清单。
11. 研究材料可访问性：用户提供的 `docs/research/` 11 个 md 是否已落地到仓库或工作区；若缺失，**记录缺失清单并停下询问**，不得假装已读。
12. CI 现状：`.github/workflows/` 文件清单与触发条件；是否已有 adapter / netem / golden 相关 job。
13. `ewma-v1` golden fixtures 的实际位置、格式与当前数值（草案与调研包提到 `0.967722` 一类数值，**必须以仓库内实际文件为准**）。
14. 是否存在遗留 `fetch/`、`payload-crypto/`、`observability/` 中的旧能力（草案 §13 要求审计）。
15. 执行机器剩余性能（CPU 核数、空闲内存、磁盘可用空间、是否可 root、是否可用 WSL2 / `tc netem`）。
16. 网络可达性：能否访问 GitHub、能否访问外部测试目标、是否处于需要代理的环境。

---

## 2. 硬规则：以执行中实际为准

### 2.1 规则条文（违反即视为该波次失败，需回滚并记偏差）

1. **证据优先于计划**。当计划条目、草案条目、调研包结论与仓库实际不一致时，**以可复核证据为准**（文件路径 + 行号，或命令输出），并把差异记入偏差台账。
2. **禁止伪造**。不得为了让结果贴合计划而：编造文件/行号、编造测试输出、把 Mock 当真实测速、把未实现写成已实现、把 `Unknown` 写成 `0`、把节点延迟写成端到端 RTT。
3. **禁止硬套**。不得因为计划写了某个包/文件/字段，就强行创建、改名或移动代码来「对齐计划」。若计划中的对象不存在，按 §2.3 预设分支处置。
4. **禁止隐藏差异**。所有偏差必须在最终报告的「执行偏差汇总」中列出，即使已解决也要列出。
5. **计划可被修订，事实不可被修订**。允许执行 agent 修改计划条目（记为「计划修订」类偏差），不允许修改事实。
6. **不确定即停**。证据不足时标 `INVESTIGATE`，写清缺什么证据、如何补；影响后续波次时停机交主控裁决，不得凭猜测继续。
7. **文档不得超前于实现**。任何文档中「当前架构」章节只能写实际存在的结构；计划与未实现能力必须进「尚未实现的计划」章节。

### 2.2 偏差台账

**位置**：`$PHLOGO_WORK/deviations.md`（仓库外工作副本）+ 交付时同步到 `docs/implementation/IMPLEMENTATION-REPORT.md` 的「执行偏差汇总」节。

**字段（每条一行，缺一不可）**：

| 字段 | 说明 |
|---|---|
| 发现时间 | ISO 8601 带时区，如 `2026-12-11T10:23:00+08:00` |
| 计划条目 | 本计划中的章节/条目编号（如 `§6.3 W3.3 / 草案 §7.5`） |
| 实际情况 | 一句话描述实际观察到什么 |
| 证据路径 / 命令输出 | 文件路径 + 行号，或 `$PHLOGO_WORK/evidence/<name>.log`（必要时附关键行） |
| 采取动作 | 实际做了什么（跳过 / 替代方案 / 计划修订 / 停机待裁决） |
| 影响范围 | 受影响的包、文件、文档、验收项 |
| 是否需回滚 | `否` / `是（已回滚，方式…）` / `待定` |
| 状态 | `OPEN` / `RESOLVED` / `BLOCKED` |
| 关联裁决 | 若涉及裁决，填七类裁决之一 + 裁决 ID |

**台账模板**（执行 agent 首次创建时直接复制）：

```markdown
# PhlogoGnosis 执行偏差台账

| ID | 发现时间 | 计划条目 | 实际情况 | 证据路径/命令输出 | 采取动作 | 影响范围 | 是否需回滚 | 状态 | 关联裁决 |
|---|---|---|---|---|---|---|---|---|---|
| D-001 | 2026-12-11T10:23:00+08:00 | §1.6-1 / C1 | 示例：git remote -v 显示 origin 为 … | $PHLOGO_WORK/evidence/p0-remote.log | 按实测远端执行，文档不改仓库名 | 文档 §1.1 表述 | 否 | RESOLVED | — |
```

### 2.3 常见偏差的预设处置分支

| 偏差类型 | 触发判据 | 预设处置 |
|---|---|---|
| **计划中的包/文件不存在**（含「crate 已不存在」） | `ls`/`go list` 找不到计划提到的路径 | ① 记录偏差 + 证据；② 在 `CODE-INVENTORY.md` 标 `MISSING`；③ 不得为了对齐而新建同名空包；④ 由 Phase 1 裁决该能力是否仍需实现，需要则按新路径纳入 Phase 3 波次 |
| **测试基线已变** | Phase 0 基线 `go test ./...` 与预期不同（已有失败 / 已有新增测试） | ① 完整留证基线失败清单；② **不修、不删、不 skip 现有失败**来「让基线变绿」；③ 把既有失败标为 `PRE-EXISTING`，写入验收矩阵的「已知基线」；④ 本次新增失败才算回归 |
| **依赖已升级 / go.mod 已变** | `go.mod` 的 module 路径、Go 版本或依赖与 §1.4 观察不符 | ① 以实测为准；② 若 Go 版本高于工具链可用版本，停下报告（不得擅自降级或改 `go.mod` 的 `go` 行来绕过）；③ 依赖差异记入依赖审计表 |
| **文档已改写** | `docs/architecture/` 或 `docs/refactor/` 内容与草案 §3/§19 清单不符 | ① 以仓库现状为准；② 清单只作为「应有项」检查表，缺项补、冲突项按 §2.1 处置；③ 不得删除历史文档（见 §5） |
| **CI 路径不同** | `.github/workflows/` 文件名或步骤与 §1.4 观察不符 | ① 列出实际 workflow 与步骤；② 保留现有有效检查；③ 只增补缺口（adapter 集成、netem、golden fixtures），不删改现有步骤 |
| **远端 / 仓库名不同** | `git remote -v` 与预期不符，或 `PhlogoGnosis` 不可访问 | ① 不得猜测或替换远端；② 记录实测 URL；③ 若需要改远端或改仓库名，**停下询问用户**，由用户决定 |
| **分支已存在 / 冻结已完成** | `archive` 已存在且 `main` 为其后代 | ① 跳过冻结重命名与推送；② 只做校验（`archive` 未被改动、SHA 记录）；③ 记为偏差（计划条目被现状覆盖） |
| **研究材料缺失** | `docs/research/` 不在仓库且工作区也找不到 | ① 列出缺失文件清单；② **不得假装已读**、不得引用未读结论；③ 停下询问用户是否提供；④ 若确认无法提供，只补必要调研并明确标注来源与日期 |
| **环境不满足**（无 root、无 WSL2、无 `tc`、无外网） | Phase 0 性能与能力检查不通过 | ① netem 场景降级为 `DEFER` 并记录限制；② 外网不可达时，真实网络演示降级为「本地可控测试服务器 + 直连路径」，并显式声明验证范围；③ 不得用 Mock 冒充真实测速 |
| **与其他贡献者提交冲突** | `git pull` 出现冲突或远端有新提交 | ① 立即停止本波次；② 不得 `force push`、不得 `--ours/--theirs` 批量覆盖；③ 交主控裁决 |
| **计划条目与草案冲突** | 执行中发现本计划某条与用户草案原意不符 | ① **以用户草案为准**；② 记为「计划修订」类偏差并写明取舍理由；③ 在最终报告说明 |

---

## 3. 并行、文件安全与协作约束

### 3.1 先测机器余量，再分波次

**禁止一次性全量并行。** 开工先测：

```bash
# 用途：测量执行机器余量，决定并行波次规模
# 判读：nproc 为逻辑核数；MemAvailable 为可用内存；Avail 为磁盘可用空间；id -u 为 0 表示 root
ev p0-machine nproc
ev p0-machine-mem bash -c "free -h | sed -n '1,2p'"
ev p0-machine-disk bash -c "df -h \"$PHLOGO_REPO\" | tail -n 1"
ev p0-machine-root bash -c "id -u"
ev p0-machine-net bash -c "command -v tc || echo NO_TC; command -v wsl || echo NO_WSL"
```

Windows：

```powershell
# 用途：同上（Windows）
Get-CimInstance Win32_ComputerSystem | Select-Object NumberOfLogicalProcessors, TotalPhysicalMemory
Get-CimInstance Win32_OperatingSystem | Select-Object FreePhysicalMemory
Get-PSDrive -PSProvider FileSystem | Select-Object Name, Used, Free
```

**波次规模规则（硬性）**：

| 机器余量 | 并行 agent 上限 | 说明 |
|---|---|---|
| ≤ 4 逻辑核 或 可用内存 < 4 GiB | **1**（纯串行） | 任何并行都会拖慢 `go test -race` |
| 5–8 逻辑核 且 可用内存 ≥ 8 GiB | **2** | 只并行「无共享文件」的波次 |
| ≥ 9 逻辑核 且 可用内存 ≥ 16 GiB | **3** | 仍受文件 owner 约束，见 §3.2 |
| 任意 | **只读审计阶段最多 4** | 只读 agent 只写各自的 evidence 文件 |

并行 agent 数量超过上限 → 停机交主控裁决。

### 3.2 唯一文件 owner 与锁登记

**同一文件同一时间只有一个 agent 写。** 每个波次开始前必须登记 owner：

```bash
# 用途：登记文件 owner 锁（仓库外），防止两个 agent 同时写同一文件
# 判读：成功无输出；已存在则输出 "LOCKED by <owner>" 并返回非 0，必须停止
lock() {
  local f="$1" owner="$2"
  local l="$PHLOGO_WORK/locks/$(printf '%s' "$f" | tr '/ ' '__').lock"
  if [ -e "$l" ]; then echo "LOCKED by $(cat "$l")"; return 1; fi
  printf '%s\t%s\t%s\n' "$owner" "$(date -Is)" "$f" > "$l"
}
unlock() { rm -f "$PHLOGO_WORK/locks/$(printf '%s' "$1" | tr '/ ' '__').lock"; }
```

```bash
# 用途：波次开始前登记本 agent 负责的文件；波次结束后释放
# 判读：locks/ 下出现对应 .lock 文件即登记成功
lock domain/path.go agent-A
lock domain/path_test.go agent-A
# … 完成并通过本波次闸门后 …
unlock domain/path.go
unlock domain/path_test.go
```

**占用检查（写之前必做）**：

```bash
# 用途：写之前确认目标文件当前没有被其他改动占用
# 判读：输出为空表示该文件无未提交改动；非空必须先停下确认归属
git status --porcelain=v1 -- domain/path.go
```

**登记总表**：`$PHLOGO_WORK/locks/OWNERS.tsv`，列为 `owner<TAB>start<TAB>path<TAB>wave`。主控 agent 负责维护与冲突裁决。

### 3.3 备份、临时文件与原子替换

```bash
# 用途：改任何已跟踪文件前先备份到仓库外
# 判读：backup/ 下出现带时间戳的 .bak 文件
bak() {
  local f="$1"
  cp -p "$f" "$PHLOGO_WORK/backup/$(basename "$f").$(date +%Y%m%dT%H%M%S).bak"
}
```

```bash
# 用途：原子替换——先写临时文件，再一次性移动覆盖，避免写一半被其他 agent 读到
# 判读：无输出即成功；mv 失败必须立刻停止并检查锁
atom() {
  local src="$1" dst="$2"
  cp "$src" "$PHLOGO_WORK/tmp/$(basename "$dst").tmp"
  mv -f "$PHLOGO_WORK/tmp/$(basename "$dst").tmp" "$dst"
}
```

Windows 对应：`Copy-Item` 备份，`Move-Item -Force` 原子替换（同一卷内为原子操作）。

**规则**：
- 不得直接用 `>` 重定向覆盖已跟踪文件，一律走临时文件 + 原子替换。
- 临时文件只放 `$PHLOGO_WORK/tmp/`，不得留在仓库工作区内。
- 每个波次结束前清理本波次临时文件；`backup/` 保留到整个任务结束。

### 3.4 冲突处置

出现以下任一情况，**立即停止本波次**并交主控裁决：
- 目标文件已被其他 agent 锁住。
- 目标文件出现非本 agent 的未提交改动。
- 两个 agent 需要修改同一文件。
- `git pull` 出现冲突。
- 远端出现非本任务产生的提交。

**禁止**用 `git checkout --`、`git restore`、`git reset --hard`、`git clean -fd`、强制覆盖等方式「清干净」继续。允许的只有：`git stash push -u -m "..."` 或提交到 `archive`（且需主控同意）。

---

## 4. 证据规则与裁决要求

### 4.1 证据形式

每条裁决必须能回指以下之一：

- **文件路径 + 行号**，例：`domain/node.go:42-58`（行号以执行时的实际文件为准，不得抄本计划）。
- **命令输出**，`$PHLOGO_WORK/evidence/<name>.log` 中的具体行。
- **上游源码/文档引用**，必须带项目名、版本或 commit、文件路径、以及证据等级（`Released` / `Merged` / `Open PR` / `Discussion-Issue` / `Research-Standard` / `Marketing Claim` / `Unverified`），**等级不得混用**。

### 4.2 证据等级纪律

- `Open PR`（例如 sing-box PR #4398）**不得**当作可用能力对外描述；只能作为设计参照，并写明「open/unmerged、`mergeable_state=dirty`、统计数字含大量无关 upstream 改动」。
- `Discussion-Issue`（例如 Xray discussion #6752、sing-box Issue #4397）只能作为问题动机，不能作为实现依据。
- `Marketing Claim`（例如加速器「被封自动切换」「多路径聚合」）不得进入能力清单。
- `Unverified` 必须保留原标注，并在引用处写明未核实什么。

### 4.3 `INVESTIGATE` 的写法

证据不足时必须写：

```markdown
### INVESTIGATE-<ID>：<对象>
- 现有证据：<文件路径+行号 或 命令输出>
- 缺失的证据：<具体缺什么，例如「缺少 ewma-v1 golden fixtures 的实际文件位置与数值」>
- 补证方法：<具体命令或需要谁提供什么>
- 阻塞范围：<影响哪些波次/验收项>
- 负责人 / 期限：<agent 名 / 期望解决时间>
```

`INVESTIGATE` 项不得在验收中被当作通过；也不得用推测填补。

### 4.4 禁止的证据

- 凭记忆或训练知识断言仓库现状。
- 用调研包中的 Rust 路径当作 Go 仓库现状证据。
- 用本计划 §1.4 的公开观察代替 Phase 0 实测。
- 用「应该」「大概」「通常」作为裁决理由。

---

## 5. do-not-do 清单（违反即回滚该波次）

### 5.1 范围类

1. **不实现完整 Path Selector**：不实现端到端路径选择器、不接管宿主路由、不终止或迁移已有连接；只输出建议（集合 + 权重 + 理由）。
2. **不实现通用 Measurement Engine 的全部理想形态**：以第一版可验证能力为准；未实现项必须标 `DEFER` 并写明触发条件，不得用占位接口充数。
3. **不实现宿主适配体系**：不实现 Mihomo / Xray / sing-box 正式适配器，不创建这三个宿主的空壳目录，不提前引入其依赖。
4. **不把 Node 直接改成 Path**：`domain` 中既有 Node 类型与 `identity_material()` 语义不得被改写；Path 作为**新增**领域类型，与 Node 并存并复用身份指纹逻辑。
5. **不重新执行已完成的裁剪**：不删旧管理 API / Web 面板 / 订阅服务 / PostgreSQL-Apalis（已完成）；不重新裁剪 `archive`；不重建旧 worker 与服务体系。
6. **不重新引入 Rust / Cargo / Rust workspace / Rust crate / C ABI / FFI / 无必要的跨语言 RPC**。
7. **不实现没有实际必要的 Daemon**；本次只保证 Embedded Library + 参考适配器路径清晰。
8. **不引入机器学习 / 强化学习选路**；不提出「一个固定权重公式适用于所有应用」；第一版不做 Pareto 多目标选择；不直接照搬某个项目的算法。
9. **不为 PQC、WASM、IPC 等概念强行增加依赖**；不因为历史上存在 XChaCha20-Poly1305 就把它塞回核心执行链路。
10. **不重新引入 PostgreSQL / Redis / Apalis / 消息队列**；如需更换现有 JSON 存储，必须先给出性能、可靠性与依赖成本依据。

### 5.2 数据与安全类

11. **不自动删用户数据库**、不自动清理历史测量数据；保留策略必须是可配置且默认保守的。
12. **不把宿主凭据、私钥、节点密码复制进 Core**；接口中永不返回凭据，只返回不透明 `path_id`。
13. **不跳过 TLS 证书校验**来「测得更快」。
14. **不把 `Unknown` 当作 `0`**、不把未测量当作健康、不用数值哨兵表示状态（用 `Option` / `null` / 独立状态位）。
15. **不把节点延迟伪装成端到端 Path RTT**；宿主无法提供真实 Path Probe 时必须标注测量范围。
16. **不用固定延迟、随机数或 Mock 数据冒充真实测速**（测试专用 Mock 必须明确标注，且不得作为最终演示）。
17. **不把远端测速结果冒充本机路径质量**；`observer` 必须区分 `local` 与 `remote:<id>`。
18. **不允许「用户指定任意目标 + 无限频率」的组合**：必须有目标白名单/黑名单、速率限制、并发上限、字节上限、日流量上限。
19. **不做跨用户聚合测量 / 共享画像**；默认本地存储，日志默认不记录目标与凭据。

### 5.3 仓库与协作类

20. **不 force push**（`git push --force`、`--force-with-lease` 一律禁止）。
21. **不删历史文档与审计证据**：`docs/refactor/`、`docs/golang-port/`、`docs/archive/`、`docs/refactor/_evidence/`、旧计划文件 `docs/refactor/PhlogoGnosis-审计与裁剪-执行计划.md` 一律保留；内容不再适用时**归档并标注**，不得删除。
22. **不发布 issue / PR**，不创建远程仓库，不改远端 URL，不改仓库名。
23. **不自行猜测远端 URL**、不假设 `PhlogoGnosis` 已存在或已重定向。
24. **不覆盖其他贡献者的提交**；冲突时停下交裁决。
25. **不用 `git checkout --` / `git restore` / `git reset --hard` / `git clean -fd` 强行清工作区**；只允许 `git stash push -u` 或提交到 `archive`。
26. **不用 TODO、占位符或虚假测试结果宣称功能完成**。
27. **不只更新代码不更新文档**；也不得把计划写成实际能力。
28. **不在 README 中宣称已支持 Mihomo / Xray / sing-box 集成**。
29. **不为目录整齐创建大量只有一个文件的包**；一个概念只保留一个权威定义。
30. **不引入没有实际必要的数据库、消息队列、完整代理内核、Web 管理框架、大型依赖注入框架、不必要的 RPC 框架**。

---

## 6. 阶段化执行计划

> 阶段与用户草案 §20 的对应：Phase 0 = 前置（草案未列，属本计划新增的闸门）；Phase 1 = 草案 Phase A；Phase 2 = Phase B；Phase 3 = Phase C；Phase 4 = Phase D；Phase 5 = Phase E；Phase 6 = Phase F。

### Phase 0：前置、基线确认与冻结校验

**输入**：本计划 §1；用户草案；调研包；本地仓库克隆。

**性质**：只读为主。唯一允许的写操作是 §6.0.4 中「冻结确实未完成」时的分支操作，且需主控同意。

#### 6.0.1 命名、远端与分支判定

```bash
# 用途：记录实际远端与仓库名，不猜测
# 判读：origin 的 fetch/push URL 必须两行一致；与预期不符 → 记偏差 D-xxx，禁止自行替换
ev p0-remote git remote -v

# 用途：记录当前 HEAD 与工作区状态
# 判读：分支名、HEAD SHA；status 输出必须为空才允许继续写操作
ev p0-head bash -c "git rev-parse --abbrev-ref HEAD; git rev-parse HEAD"
ev p0-status git status --porcelain=v1 -uall

# 用途：枚举本地与远端分支
# 判读：确认 main / archive / rust-core 是否存在、各自指向的 SHA
ev p0-branches git branch -vv --all
ev p0-lsremote git ls-remote --heads origin

# 用途：判定 archive 与 main 的关系（冻结是否已完成）
# 判读：三条命令分别回答「main 是否为 archive 后代」「archive 是否为 main 后代」「两者差异规模」
ev p0-ancestry bash -c "git merge-base --is-ancestor archive main && echo MAIN_IS_DESCENDANT_OF_ARCHIVE || echo NOT_DESCENDANT"
ev p0-ancestry2 bash -c "git merge-base --is-ancestor main archive && echo ARCHIVE_IS_DESCENDANT_OF_MAIN || echo NOT_DESCENDANT"
ev p0-diffstat git diff --stat archive..main

# 用途：查看 rust-core 是什么（草案未提及，必须查清）
# 判读：提交信息、是否含 Cargo.toml / crates/ 目录
ev p0-rustcore bash -c "git log --oneline -n 20 rust-core"
ev p0-rustcore-tree bash -c "git ls-tree --name-only rust-core"
```

**判定分支**：

| 观察 | 处置 |
|---|---|
| `archive` 存在且 `main` 是 `archive` 的后代 | 冻结已完成 → **跳过** §6.0.4，只记录 SHA 与关系；记偏差（计划条目被现状覆盖） |
| `archive` 存在但 `main` 与 `archive` 无祖先关系 | **停机**交主控裁决（可能是并行历史），不得自行合并或重置 |
| `archive` 不存在 | 进入 §6.0.4 执行冻结顺序 |
| `rust-core` 存在 | 查清其定位（Rust 时代快照 / 试验分支），在 `docs/refactor/README.md` 标注为历史分支；**不得删除、不得推送改动** |

#### 6.0.2 结构、工具链与依赖基线

```bash
# 用途：记录根目录结构（确认 adapters/ cmd/ examples/ migrations/ Dockerfile 是否存在）
# 判读：缺哪些目录即为本次待建项，写入 Phase 3/4 波次输入
ev p0-root bash -c "ls -1a"
ev p0-tree bash -c "find . -type f -name '*.go' -not -path './.git/*' | sort"

# 用途：记录 Go 工具链与模块信息
# 判读：go version 需满足 go.mod 的 go 行；module 路径与远端是否一致需记录（不一致不算错，但必须记）
ev p0-go bash -c "go version; go env GOFLAGS GOMODCACHE GOPATH GOTOOLCHAIN"
ev p0-gomod bash -c "cat go.mod"
ev p0-gosum bash -c "wc -l go.sum"

# 用途：包清单与依赖方向基线
# 判读：包数量与目录对应关系；后续用于校验「Core 不依赖 adapters」
ev p0-packages go list ./...
ev p0-imports bash -c "go list -f '{{.ImportPath}} -> {{join .Imports \" \"}}' ./... | sort"

# 用途：docs 现状清点
# 判读：docs/research 是否存在；docs/refactor 八份文档是否齐
ev p0-docs bash -c "find docs -type f | sort"
```

#### 6.0.3 测试与 CI 基线

```bash
# 用途：记录格式、静态检查、构建、测试、竞态、bench smoke、fuzz smoke 的基线结果
# 判读：任何非 0 退出都要完整留证并标为 PRE-EXISTING；不得为了让基线变绿而修改或跳过测试
ev p0-gofmt bash -c "gofmt -l ."
ev p0-vet go vet ./...
ev p0-build go build ./...
ev p0-test go test ./...
ev p0-race go test -race ./...
ev p0-bench go test -run '^$' -bench . -benchtime=1x ./...
ev p0-fuzz go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain

# 用途：记录 CI 现状
# 判读：workflow 文件名、job、步骤、触发分支；与 §1.4 观察不符记偏差
ev p0-ci bash -c "ls -1 .github/workflows; echo '----'; cat .github/workflows/*.yml"
```

> 若 `go test` 因无网络/无权限失败，记录失败原因并**不得**用 `-short`、跳过或删除测试来掩盖。

#### 6.0.4 冻结顺序（仅在 `archive` 不存在时执行，需主控同意）

严格按顺序执行，**任一步失败立即停止，不得继续下一步**：

```bash
# 步骤 1：把当前 main 重命名为 archive（仅本地，尚未推送）
# 判读：git branch -vv 显示 main 已不存在、archive 指向原 main 的 SHA
git branch -m main archive

# 步骤 2：推送 archive
# 判读：输出 new branch archive -> archive；被拒绝则停止，不得 force
git push -u origin archive

# 步骤 3：确认远端存在且 SHA 匹配（未确认前不得创建新 main）
# 判读：远端 archive 的 SHA 必须等于本地 archive 的 SHA
git ls-remote --heads origin archive
git rev-parse archive

# 步骤 4：从 archive 新建 main（此时 main == archive，尚无裁剪差异）
# 判读：git branch -vv 显示 main 与 archive 指向同一 SHA
git switch -c main archive

# 步骤 5：推送新 main
# 判读：输出 new branch main -> main；被拒绝则停止
git push -u origin main

# 步骤 6：最终校验（必须全部满足）
git ls-remote --heads origin
git rev-parse main archive
ev p0-freeze-final bash -c "git ls-remote --heads origin; echo '----'; git rev-parse main archive"
```

**回退**：若步骤 2 或 5 被拒绝（远端已存在同名分支或非快进），**停止并交主控裁决**；不得 `force`、不得删除远端分支。若步骤 4 之后发现工作区不干净，用 `git stash push -u -m "phase0-wip"` 后再继续。

#### 6.0.5 研究材料可访问性

```bash
# 用途：确认调研材料是否已落地仓库或工作区
# 判读：任一路径不存在即记录缺失清单，停下询问用户，不得假装已读
ev p0-research bash -c "ls -1 docs/research 2>/dev/null || echo 'NO docs/research IN REPO'"
ev p0-research2 bash -c "ls -1 \"$PHLOGO_WORK\"/research 2>/dev/null || echo 'NO research IN WORKDIR'"
```

**处置分支**：

| 观察 | 处置 |
|---|---|
| `docs/research/` 已在仓库 | Phase 1 直接读；记录 commit SHA |
| 只在工作区/用户提供处 | **不擅自写入仓库**；Phase 1 从工作区读；若需入库，停下询问用户 |
| 完全找不到 | 记录 11 个文件的缺失清单；停下询问；用户确认无法提供后，只补必要调研并标注来源与日期 |

#### 6.0.6 机器余量与波次定档

执行 §3.1 的命令，按表定并行上限，写入 `$PHLOGO_WORK/wave-plan.md`：

```markdown
# 波次计划
- 逻辑核数 / 可用内存 / 磁盘：<实测值>
- 并行 agent 上限：<1|2|3>
- 是否可 root / 可用 tc / 可用 WSL2：<实测值>
- 外网可达性：<实测值>
- 结论：netem 场景 <可执行|DEFER>；真实网络演示 <可执行|降级为本地可控服务器+直连>
```

#### 6.0.7 Phase 0 产出物

- `$PHLOGO_WORK/evidence/p0-*.log`（全部基线证据）
- `$PHLOGO_WORK/deviations.md`（偏差台账，已含 C1/C2 相关条目）
- `$PHLOGO_WORK/wave-plan.md`（波次与能力定档）
- 一份「Phase 0 基线摘要」（可放 `$PHLOGO_WORK/phase0-summary.md`），内容：远端与仓库名、分支关系、目录与包清单、Go 版本与依赖、测试基线（含 PRE-EXISTING 失败清单）、docs 现状、研究材料可访问性、机器余量、待实测项的最终答案。

#### 6.0.8 Phase 0 闸门

| 闸门 | 通过标准 |
|---|---|
| G0-1 | 远端 URL 已由 `git remote -v` 记录；与预期不符已记偏差且**未自行替换** |
| G0-2 | 工作区干净（`git status --porcelain=v1 -uall` 为空），或已按规则 stash / 提交到 archive |
| G0-3 | `archive` / `main` / `rust-core` 的存在与祖先关系已判定并留证；冻结步骤「执行」或「确认已完成后跳过」二选一，结论明确 |
| G0-4 | Go 工具链、`go.mod`、依赖清单已记录；模块路径与远端是否一致已记录 |
| G0-5 | 包清单、导入关系、根目录结构已记录；`adapters/` `cmd/` `examples/` 是否存在已明确 |
| G0-6 | 测试与 CI 基线已留证；既有失败已标 `PRE-EXISTING` |
| G0-7 | `docs/` 结构已清点；研究材料可访问性结论明确（缺失则已停机询问） |
| G0-8 | 机器余量已测、波次上限已定、netem 与外网能力已定档 |

**任一闸门未通过 → 停机**，输出缺口清单交主控/用户，不得进入 Phase 1。

**失败回退**：Phase 0 本身不改代码，回退成本极低；若执行了 §6.0.4 且中途失败，按「停止 + 报告」处理，不做反向操作（不删远端分支、不 force）。

---

### Phase 1：基线核查与证据台账（= 草案 Phase A）

**输入**：Phase 0 全部产出；`docs/architecture/`、`docs/refactor/`、`docs/golang-port/`、`docs/archive/`、`docs/THIRD_PARTY.md`；调研包 11 个 md；现有 Go 代码。

**性质**：只读 + 仓库内**文档**更新（`docs/refactor/CODE-INVENTORY.md`、`docs/refactor/DEPENDENCY-GRAPH.md`）。**本阶段不改任何 Go 代码。**

#### 6.1.1 读文档

```bash
# 用途：确认必读文档清单的实际存在情况与规模
# 判读：缺失项进入「应有项缺口表」，不臆造内容
ev p1-doclist bash -c "find docs -type f -name '*.md' | sort | xargs wc -l | sort -k2"
```

必读（存在则读，不存在则记缺口）：
- `docs/architecture/`：`SYSTEM-ARCHITECTURE.md`、`DESIGN-PRINCIPLES.md`、`DOMAIN-MODEL.md`、`ENGINE-CONTRACT.md`、`MEASUREMENT-ARCHITECTURE.md`、`MEASUREMENT-CATALOG.md`、`MACRO-EXECUTION.md`、`SCORING-AND-SELECTION.md`、`IDENTITY-AND-CATALOG.md`、`SCHEDULER.md`、`STORAGE.md`、`LIFECYCLE-AND-CONSISTENCY.md`、`REFERENCE-RESEARCH.md`、`IMPLEMENTATION-REPORT.md`、`DEPENDENCY-BOUNDARIES.md`、`LICENSING.md`（清单以实际为准）。
- `docs/refactor/`：`TRIM-DECISIONS.md`、`PRESERVED-COMPONENTS.md`、`POST-TRIM-ARCHITECTURE.md`、`FINAL-REPORT.md`、`CURRENT-ARCHITECTURE.md`、`CODE-INVENTORY.md`、`DEPENDENCY-GRAPH.md`、`REMOVED-FEATURES.md`、`DATA-MIGRATION.md`、`README.md`、`_evidence/`。
- `docs/golang-port/`、`docs/archive/`、`docs/THIRD_PARTY.md`：作为历史与许可证依据。
- 调研包 11 个 md（若可访问）。

#### 6.1.2 读代码（逐包审计）

对 `domain/ engine/ measurement/ scheduler/ scoring/ selection/ storage/ config/ observability/` 以及仓库中实际存在的其他包，逐包执行：

```bash
# 用途：导出某包的导出符号，作为「接口是否满足新领域模型」的证据
# 判读：把输出与草案 §5/§6/§7/§8/§9 的需求逐条对照，缺口写进裁决表
ev p1-domain-doc go doc -all ./domain
ev p1-engine-doc go doc -all ./engine
ev p1-measurement-doc go doc -all ./measurement
ev p1-scheduler-doc go doc -all ./scheduler
ev p1-scoring-doc go doc -all ./scoring
ev p1-selection-doc go doc -all ./selection
ev p1-storage-doc go doc -all ./storage
ev p1-config-doc go doc -all ./config
ev p1-observability-doc go doc -all ./observability
```

```bash
# 用途：找出未使用/未被引用的导出符号与死代码线索
# 判读：命中项进入「是否未使用代码」裁决；不得据此直接删代码
ev p1-unused bash -c "for p in \$(go list ./...); do echo \"== \$p\"; go doc -all \$p 2>/dev/null | grep -E '^(func|type|const|var) ' | head -50; done"
```

```bash
# 用途：确认既有测试覆盖与 golden fixtures 位置（ewma-v1 兼容性审计的入口）
# 判读：golden/fixture 文件路径必须落到具体文件；找不到即 INVESTIGATE
ev p1-tests bash -c "find . -name '*_test.go' -not -path './.git/*' | sort"
ev p1-golden bash -c "grep -rIl -E 'golden|fixture|ewma' --include='*.go' --include='*.json' --include='*.md' . | sort"
```

#### 6.1.3 依赖审计（草案 §16）

```bash
# 用途：依赖图与存在理由
# 判读：输出用于「为什么标准库不够」的逐项说明；新增依赖前必须先看这里
ev p1-modgraph go mod graph
ev p1-modwhy go mod why -m all
ev p1-deps bash -c "go list -deps ./... | sort -u"
```

> `go mod tidy` **会修改 `go.mod`/`go.sum`**，属写操作：本阶段只在主控同意后执行一次，并立即 `git diff --stat go.mod go.sum` 留证；若产生非预期变更，记偏差并评估是否回滚。

#### 6.1.4 MiaoSpeed 能力映射（草案 §7.6）

产出「12 项指标逐项映射表」，每行必填：指标名（`TEST_PING_RTT` / `TEST_PING_CONN` / `TEST_PING_MAX_RTT` / `TEST_PING_MAX_CONN` / `TEST_PING_TOTAL_RTT` / `TEST_PING_TOTAL_CONN` / `TEST_PING_SD_RTT` / `TEST_PING_SD_CONN` / `TEST_HTTP_CODE` / `SPEED_AVERAGE` / `SPEED_MAX` / `SPEED_PER_SECOND`）、MiaoSpeed 侧实际测量行为、计算公式、单位、数据来源、是否重复测量、能否共享 Macro、是否适用于真实 Path、与 PHLOGO 新模型的映射关系、证据（来源文件 + 行号 + 证据等级）。

```bash
# 用途：在调研包中定位 MiaoSpeed 字段与单位约定，作为映射表证据来源
# 判读：命中行号必须记录；调研包不可访问时该表相应行标 INVESTIGATE
ev p1-miaospeed bash -c "grep -rIn -E 'TEST_PING_|SPEED_AVERAGE|SPEED_MAX|SPEED_PER_SECOND|TEST_HTTP_CODE' \"$PHLOGO_WORK/research\" 2>/dev/null | head -80 || echo 'RESEARCH NOT ACCESSIBLE'"
```

#### 6.1.5 裁决表（每条必须带证据）

在 `$PHLOGO_WORK/phase1-decisions.md` 建立裁决表，列：`ID | 对象（路径:行号） | 裁决 | 理由 | 证据 | 回退方式 | 关联偏差`。裁决覆盖：

- 每个现有包与关键类型/接口的 `KEEP` / `KEEP AND DECOUPLE` / `EXTRACT` / `OPTIONAL ADAPTER` / `REMOVE` / `DEFER` / `INVESTIGATE`。
- `fetch/`、`observability/`、`payload-crypto/`（若存在）逐项裁决保留范围（草案 §13）。
- `ewma-v1` 与 golden fixtures 的位置、语义、兼容策略。
- `engine/contract.go` 现有五个可选接口（`CatalogSource`、`StreamDialer`、`PacketDialer`、`ConfigRevision`、`OptimizationSink`）与草案 §6 能力清单的差距（是否需要新增被动遥测、网络变化通知、真实 Path Probe 能力）。
- `measurement/` 的 Matrix / Macro 现状与草案 §7.1 的差距。
- `scheduler/` 的并发/取消语义与草案 §8 的差距。
- `storage/` 的数据结构与草案 §14 的差距。
- `selection/` 的决策逻辑与草案 §9 的差距。

#### 6.1.6 Phase 1 产出物

- `$PHLOGO_WORK/evidence/p1-*.log`
- `$PHLOGO_WORK/phase1-decisions.md`（裁决表）
- `$PHLOGO_WORK/phase1-reuse-matrix.md`（复用 / 修复 / 新增 判定矩阵）
- 仓库内更新：`docs/refactor/CODE-INVENTORY.md`、`docs/refactor/DEPENDENCY-GRAPH.md`（按 §9 骨架补齐，**只写实际存在的结构**）
- 偏差台账新增条目

#### 6.1.7 Phase 1 闸门

| 闸门 | 通过标准 |
|---|---|
| G1-1 | 必读文档清单已核对，缺口表完成 |
| G1-2 | 九个包（及实际存在的其他包）逐包审计完成，每包有裁决 |
| G1-3 | 每条裁决可回指路径+行号或命令输出；`INVESTIGATE` 项已写明缺什么、怎么补 |
| G1-4 | MiaoSpeed 12 项映射表完成（或对应行标 `INVESTIGATE` 并写明补证方法） |
| G1-5 | 依赖审计完成；新增依赖候选已列「用途 / 为什么标准库不够 / 维护状态 / 许可证 / 资源成本 / 可替代性」 |
| G1-6 | `ewma-v1` 与 golden fixtures 的实际位置与语义已确认；未确认则 `INVESTIGATE` 且阻塞 Phase 3 的 W3.6 |
| G1-7 | `CODE-INVENTORY.md` 与 `DEPENDENCY-GRAPH.md` 已更新且与实际一致 |

**失败回退**：本阶段只改两份文档，回退方式为 `git checkout -- docs/refactor/CODE-INVENTORY.md docs/refactor/DEPENDENCY-GRAPH.md`（**仅限本阶段这两份由本 agent 改动的文件**，且必须先确认无其他 agent 改动；若有冲突则停机交裁决）。裁决表与证据在仓库外，无需回滚。

---

### Phase 2：领域模型与架构定稿（= 草案 Phase B）

**输入**：Phase 1 裁决表、复用矩阵、调研包 `PATH-MODEL.md` / `SELECTION-ALGORITHMS.md` / `HOST-INTEGRATION.md` / `NETWORK-MEASUREMENT.md` / `SECURITY-AND-RESOURCE-BUDGET.md` / `RECOMMENDATIONS.md`。

**硬约束**：**先确定架构，再大规模改代码**（草案 §20 Phase B）。本阶段允许写文档，不允许改 Go 代码（注释级改动也需记偏差）。

#### 6.2.1 必须定稿的决策点

| 决策点 | 必须写清的内容 | 依据 |
|---|---|---|
| D1 产品边界 | PHLOGO 不提供数据面；只回答「走哪条」并解释为什么；推荐是集合 + 权重 + 理由；存量连接与新连接语义不同 | `RECOMMENDATIONS.md` §0；草案 §1、§12 |
| D2 路径三层模型 | PathTemplate（静态拓扑）/ PathInstance（决策对象）/ Observation（决策输入）；Hop 作为路径元素；Node 保持既有语义不被改写 | `PATH-MODEL.md` §3；草案 §5；C5 |
| D3 `path_id` 组成 | `entry_interface`、`elements[]`、`transport`、`target_scope`、`constraints[]`；`target_scope` 三档；`transport` 与 `entry_interface` 必须入键 | `PATH-MODEL.md` §3.2；`NETWORK-MEASUREMENT.md` §4.1 要点 6 |
| D4 身份与版本 | 内部 Path ID / 外部宿主引用 / Hop Identity / Endpoint Identity / 配置代际 / 身份版本 / 快照版本；更名不丢历史；结构变化使旧结果失效；`valid_since` / `last_validated_at` / `validation_state` / 失效原因（与「延迟高」严格区分） | 草案 §5.2；`PATH-MODEL.md` §3.4 |
| D5 端到端质量语义 | 明确区分节点连通性 / 节点入口延迟 / 节点出口延迟 / Path 端到端延迟 / 实际业务连接延迟；宿主无真实 Path Probe 时必须标注测量范围 | 草案 §5.1 |
| D6 Engine Contract | 保留现有可选接口与 `ErrCapabilityUnsupported` 语义（不支持即明确表达，不伪造成功）；补齐草案 §6.1 能力清单中实际需要的部分（被动遥测、网络变化通知、真实 Path Probe、选择结果回报与切换失败上报）；Dial 优先标准库；**不得默认本机直连**，必须能指定候选 Path | 草案 §6；`IMPLEMENTATION-REPORT.md` 观察 |
| D7 测量语义 | Matrix / Macro 职责边界与共享执行；各阶段时间独立记录；`Unknown` / `Zero` / `Failed` / `Unsupported` 四态；provenance 字段清单；`value: null` + `measured: false`；`stat` + `window` 必带；`observer` 区分 local / `remote:<id>`；`stale` 显式标记；confidence + `reason[]` | 草案 §7；`NETWORK-MEASUREMENT.md` §4.1 |
| D8 决策流水线 | 硬约束过滤 → 置信度门槛（低于阈值进探索集合）→ workload Lexicographic 排序 → 滞回与驻留 → 输出 Top-N + 权重 + 理由；硬约束与排序分离，不达标即出局；`excluded_by[]` 可审计 | `SELECTION-ALGORITHMS.md` §4；草案 §9 |
| D9 稳定性机制 | EWMA 只用于长期画像；实时判据用窗口分位数 + **相对**滞回；最小驻留；冷却；连续失败阈值；恢复比故障更保守（连续 k 次成功）；失败衰减而非驱逐；cold start 标 `unknown` + 探索配额，不等同健康；探索配额有上限 | `SELECTION-ALGORITHMS.md` §2；草案 §9.3 |
| D10 Workload 策略 | 至少覆盖 Online Game / Voice / Video / Download / Web / General VPN；每条策略的排序键序列与硬约束可单测；允许扩展与自定义；不得硬编码为不可扩展的固定权重 | 草案 §9.2；`PATH-MODEL.md` §5 |
| D11 可解释输出 | 每次推荐至少含：选择理由、排除理由（`excluded_by`）、使用指标、缺失指标、数据新鲜度、置信度、策略 ID、决策有效期、重新评估条件、`rank_key[]` | 草案 §9.4；`NETWORK-MEASUREMENT.md` §4.2 |
| D12 `ewma-v1` 兼容 | 保留其历史语义与 golden fixtures；不得为新算法破坏历史可验证语义；路径级评分与节点级评分分开，避免同一数据双重计权 | 草案 §2.4、§9.4；`RECOMMENDATIONS.md` §11 |
| D13 Adapter 边界 | Adapter 依赖 Core，Core 不依赖 Adapter；Adapter 不重实现评分与选择；不实现正式 Mihomo/Xray/sing-box 适配器；不建空壳目录 | 草案 §10.6、§21 |
| D14 集成模式 | 本次只保证 Embedded Library + 参考适配器；Daemon 标 `DEFER`，在 `docs/implementation/ROADMAP.md` 写触发条件与最小接口面草案（`GET /v1/paths`、`POST /v1/paths`、`POST /v1/observe`、`GET /v1/recommend?workload=&target=`、`GET /v1/health` 含 `api_version` + `capabilities[]`；fail-open 要求） | 草案 §11、§21.14；`HOST-INTEGRATION.md` §5；C8 |
| D15 连接生命周期 | 区分新连接选择 / 每流粘性 / 会话亲和 / 存量连接中断 / TCP 迁移 / QUIC 迁移 / UDP 流切换 / MPTCP；默认只输出建议，不改路由不终止连接；支持宿主回报实际选择结果与失败 | 草案 §12；`PATH-MODEL.md` §4 |
| D16 安全边界 | Path ID 校验、宿主身份、API 版本、目标白名单/黑名单（含 link-local、loopback、RFC 1918、`169.254.169.254`）、不跟随重定向、解析后校验最终 IP、字节上限、总超时、并发上限、速率限制、日流量上限、取消、脱敏、历史最小化、本地存储安全、凭据永不返回 | 草案 §13；`SECURITY-AND-RESOURCE-BUDGET.md` §1-§3 |
| D17 资源预算 | 全局并发、单目标频率、吞吐字节上限、日流量上限、空闲判定、探测总超时、取消语义、Lazy Probing、Adaptive Probe Interval、Idle Suspension、Bounded Concurrency、Probe Budget；具体默认值以 `SECURITY-AND-RESOURCE-BUDGET.md` §4.2 为参照并在文档中标注来源与可配置性 | 草案 §15；`SECURITY-AND-RESOURCE-BUDGET.md` §4 |
| D18 存储 | 保存 Path 元信息、测量结果、原始样本、统计、历史趋势、推荐记录、选择反馈、配置代际；可追溯 / 有时间戳 / 可过期 / 可清理 / 支持重启 / 不破坏历史语义 / 保留策略可配；不引入 PostgreSQL/Redis/Apalis/消息队列 | 草案 §14 |
| D19 脚本扩展 | 输入输出、执行时间、CPU、内存、输出大小、文件访问、网络访问、取消、错误处理；不得绕过 Scheduler；必须选择真正具有隔离能力的机制；不得仅靠 API 约定声称沙箱 | 草案 §7.11 |
| D20 不做清单 | 写入 `docs/architecture/PRODUCT-BOUNDARY.md`：不转发流量、不重写代理协议、不做多跳编排（第一版）、不做跨用户聚合、不做移动端（第一版）、不承诺多路径聚合、不把未合并提案当可用能力、不做 ML 选路、不做 Pareto（第一版） | `RECOMMENDATIONS.md` §10.2；草案 §21 |

#### 6.2.2 依赖方向校验命令（定稿后立即跑一次，作为后续回归基线）

```bash
# 用途：验证 Core 不依赖 adapters（草案 §4.4 硬性要求）
# 判读：无输出即通过；出现 adapters 相关导入即 VIOLATION，必须修
ev p2-coredeps bash -c "go list -deps ./domain ./engine ./measurement ./scheduler ./storage ./scoring ./selection ./config ./observability 2>/dev/null | grep -E '(^|/)adapters(/|$)' && echo VIOLATION || echo CORE_CLEAN"
```

#### 6.2.3 Phase 2 产出物

- `docs/architecture/` 定稿（新增或更新）：`PRODUCT-BOUNDARY.md`、`PATH-MODEL.md`、`DOMAIN-MODEL.md`、`IDENTITY-AND-CATALOG.md`、`ENGINE-CONTRACT.md`、`DECISION-ENGINE.md`、`HOST-INTEGRATION-API.md`、`CONNECTION-LIFECYCLE.md`、`DEPENDENCY-BOUNDARIES.md`（其余文档在 Phase 6 同步）
- `$PHLOGO_WORK/phase2-decisions.md`：D1–D20 逐条定稿结论 + 证据 + 取舍理由（含与调研包建议不一致之处）
- 依赖方向基线证据 `p2-coredeps.log`

#### 6.2.4 Phase 2 闸门

| 闸门 | 通过标准 |
|---|---|
| G2-1 | D1–D20 全部有定稿结论，每条附证据或明确标 `INVESTIGATE` |
| G2-2 | 三层模型与 `path_id` 组成已定稿，且明确「多跳仅建模不编排」 |
| G2-3 | `ewma-v1` 兼容策略已定稿，golden fixtures 保护方式明确 |
| G2-4 | 依赖方向基线通过（`CORE_CLEAN`） |
| G2-5 | 「不做清单」已写入 `PRODUCT-BOUNDARY.md` |
| G2-6 | 本阶段未改任何 Go 代码（`git status` 仅显示 `docs/architecture/` 变更） |

**失败回退**：若发现既有 `domain` 无法在不破坏 `identity_material()` / `ewma-v1` 的前提下扩展 → 记偏差，采用「新增 Path 类型、Node 保持不变」的兼容路线，**不得改写 Node 语义**。若架构定稿与 Phase 1 裁决冲突 → 停机交主控裁决。

---

### Phase 3：核心实现（= 草案 Phase C）

**输入**：Phase 2 定稿架构；Phase 1 裁决表与复用矩阵；现有代码。

**总原则**：优先复用经过测试的代码，不为重构而重写；一个概念只保留一个权威定义；不为目录整齐创建单文件包；每波次只做一件事并立即回归。

#### 6.3.0 波次与串行依赖

| 波次 | 内容 | owner | 前置 |
|---|---|---|---|
| W3.1 | `domain`：Path / Hop / Candidate / Target / Workload / Revision / Identity / Snapshot | agent-A | Phase 2 完成 |
| W3.2 | `engine`：Engine Contract 扩展（能力协商、遥测、网络变化、Probe、选择回报与失败上报） | agent-B | W3.1 |
| W3.3 | `measurement`：Matrix / Macro 审计与补齐、provenance、四态、有界吞吐、UDP/STUN/NAT、IP stack、GeoIP、script 限制 | agent-C | W3.2 |
| W3.4 | `storage`：Path 元信息、样本、统计、趋势、推荐、反馈、代际、保留策略 | agent-E | W3.2（可与 W3.3 并行，文件集不相交） |
| W3.5 | `scheduler`：任务类型、Profile、资源分级预算、取消/重试/失效、adaptive / lazy / idle | agent-D | W3.3 + W3.4 |
| W3.6 | `scoring` + `selection`（Decision Engine）：硬约束 → 置信度 → workload Lexicographic → 滞回/驻留/冷却/失败恢复 → Top-N + 权重 + 理由；`ewma-v1` 与 golden 保护 | agent-F | W3.5 |
| W3.7 | `config` + `observability` + 安全边界：预算配置、脱敏、SSRF 防护、Path ID 校验、API 版本 | agent-G | W3.6 |

**并行规则**：只有「文件集不相交」的波次可并行（W3.3 ∥ W3.4）。并行前必须按 §3.2 登记锁，并按 §3.1 的机器余量限制同时运行的 agent 数。**禁止**把 W3.1–W3.7 一次性全量并行。

#### 6.3.1 每波次的固定动作（模板）

每个波次都按下面五步执行，命令中的包名按实际波次替换：

```bash
# 步骤 1：登记锁 + 占用检查（§3.2 / §3.3）
lock domain/path.go agent-A
git status --porcelain=v1 -- domain/path.go

# 步骤 2：改前备份
bak domain/path.go

# 步骤 3：实现（写入临时文件后原子替换，见 §3.3 atom）

# 步骤 4：本波次局部回归（只跑本波次相关包，快反馈）
# 判读：全部 0 退出才算通过；失败必须当场修，不得留到下一波次
ev w31-gofmt bash -c "gofmt -l ./domain"
ev w31-vet go vet ./domain/...
ev w31-test go test ./domain/...
ev w31-race go test -race ./domain/...

# 步骤 5：全量回归（确认没有波坏别的包）+ 释放锁
# 判读：与 Phase 0 基线对比；新增失败即本波次回归，必须修
ev w31-full bash -c "gofmt -l . && go vet ./... && go build ./... && go test ./..."
unlock domain/path.go
```

#### 6.3.2 W3.1 `domain`：路径领域模型

**必须实现**（以 Phase 2 定稿为准）：

- PathTemplate / PathInstance / Observation 三层；Hop 作为路径元素；Candidate = PathInstance。
- `path_id` 由 `entry_interface`、`elements[]`、`transport`、`target_scope`、`constraints[]` 组成；`target_scope` 三档。
- 身份体系：内部 Path ID、外部宿主引用、Hop Identity、Endpoint Identity、配置代际、身份版本、快照版本；**复用既有身份指纹逻辑（只对身份字段哈希，改名不改身份、改 transport 改身份）**，**不得改写 Node 既有语义**。
- 有效性：`valid_since` / `last_validated_at` / `validation_state` / 失效原因（与「延迟高」严格区分）。
- Workload 类型与可扩展注册机制（不得硬编码为不可扩展的固定权重表）。
- 四态语义：`Unknown` / `Zero` / `Failed` / `Unsupported` 的类型级表达（**禁止用数值哨兵**）。

**单测必须覆盖**（草案 §17.1）：Path Identity、Path Revision、Catalog Snapshot、Unknown / Failed / Unsupported 语义。

**闸门**：`go test ./domain/...` 与 `-race` 全绿；`gofmt -l` 为空；既有 Node 测试与 golden 相关测试无变化；`path_id` 对同一出口不同目标产生不同 ID（可用单测断言）。

**回退**：若新类型与既有 identity 逻辑冲突 → 保留既有类型不动，新增独立类型并记偏差；不得为对齐而重写。

#### 6.3.3 W3.2 `engine`：Engine Contract 扩展

**必须实现**：

- 保留现有可选接口与 `ErrCapabilityUnsupported`（不支持即明确表达，**不伪造成功**）。
- 按 Phase 2 的 D6 补齐实际需要的能力：候选路径提供、Path 元信息、路径能力、指定 Path 的 Stream Dial（`net.Conn`）、指定 Path 的 Packet Dial（`net.PacketConn`）、可选真实 Path Probe、被动业务统计、网络环境变化通知、获取优选结果、获取当前选择状态、提交实际选择结果、报告切换失败、更新或删除路径。
- 能力协商：宿主声明支持 TCP / UDP / 指定目标 Dial / 端到端探测 / 被动统计 / 实际路径切换 / 连接迁移 / 网络变化通知；不支持必须明确表达。
- **不得默认使用本机直连**；探测流量必须能明确通过指定候选 Path 发出；不能让所有候选节点的测量实际都走同一条网络路径。
- 配置一致性：能发现 Path 删除 / 修改 / 重建、Hop 结构变化、网络接口变化、外部引用失效、旧结果过期；机制由 PHLOGO 定义，不要求宿主使用特定状态机。

**单测必须覆盖**：能力缺失时返回 `ErrCapabilityUnsupported`（无假成功路径）、Fakes 仅用于测试且必须标注、取消与资源释放。

**闸门**：契约测试全绿；`go list -deps` 校验 Core 仍不依赖 `adapters`（`CORE_CLEAN`）。

**回退**：若扩展会破坏既有实现方（现有测试或 Fakes）→ 采用「新增可选接口 + 保留旧接口」的方式，记偏差；不得删除既有接口。

#### 6.3.4 W3.3 `measurement`：测量引擎

**必须实现/审计**：

- Matrix：定义指标、输入参数、输出类型、单位、失败语义、版本、所需能力。
- Macro：执行底层测量、管理资源、输出原始样本、支持多 Matrix 共享一次执行结果、管理超时与取消、支持部分结果、错误隔离；**避免重复连接、重复传输与不必要开销**。
- Reachability：TCP 连通性、UDP 可达性、TLS 握手、QUIC 握手、超时、连接错误分类、协议可用性。
- Latency：DNS、TCP Connect、TLS Handshake、QUIC Handshake、RTT、TTFB、最大延迟、总耗时、平均延迟；**各阶段时间独立记录**。
- Stability：Jitter、Median、P50/P95/P99、Packet Loss、Burst Loss（按 RFC 3611 §4.7.2 的 burst/gap 思路）、连续失败、RTT 波动、长连接稳定性、重传信息；**区分主动测量推断与宿主提供的实际 TCP/QUIC 统计**。
- Throughput：下载/上传、平均/最大速度、每秒速度序列、总传输量、短时吞吐、持续吞吐、并发、超时、重试、失败状态；必须真实传输数据；必须有最大传输字节数、最大执行时间、最大并发、请求间隔、取消机制、全局流量预算、单 Path 流量预算；参考 sing-box PR #4398 的有界探测思路但**必须评估偏差，不得直接照搬**（并在文档标注该 PR 为 open/unmerged）。
- MiaoSpeed 12 项指标映射落地（按 Phase 1 映射表），**不得只照搬枚举名称**。
- UDP / STUN / NAT：UDP 请求响应、连通性、STUN Binding、外部映射地址、NAT Mapping / Filtering Behavior、NAT 类型判定、IPv4/IPv6；必须区分 UDP 不可达 / UDP 被阻断 / STUN 服务不可用 / 测量条件不足 / 成功但无法判定 NAT 类型；**不得把不确定结果伪装成确定 NAT 类型**。
- IP Stack：IPv4 / IPv6 / 多地址 / 网络栈连通性比较 / 不同 IP Family 的测量关联；**不得把本机 IPv6 能力当作代理出口 IPv6 能力**。
- GeoIP：入口 IP、出口 IP、ISP、ASN、ASN Organization、国家、地区、时区；数据源可替换；**GeoIP 查询失败不得等同于 Path 连接失败**。
- Passive Telemetry 接收：实际流量速率、业务 RTT、TCP 重传、QUIC 统计、连接失败、业务中断、拥塞信息、实际流量需求；必须记录对应 Path、时间与来源；**没有实际业务需求时低吞吐不能判定路径性能差**；**被动统计不得与主动探测数据混淆**。
- Script：输入输出、执行时间、CPU、内存、输出大小、文件访问、网络访问、取消、错误处理；不得绕过 Scheduler；必须选择真正具有隔离能力的执行机制；**不得仅靠 API 约定声称沙箱**。
- Provenance：Path ID、Path Revision、Measurement Type、Timestamp、Target、Protocol、Probe Method、Measurement Source、Network Interface、Local/Remote Address（注意隐私）、Success/Failure、Metrics、Confidence、Validity、Expiration；四态区分。

**闸门**：`go test ./measurement/...` 与 `-race` 全绿；网络测试使用本地可控测试服务器（不得依赖外网）；每个指标都有「测不到时输出什么」的断言（`measured:false` / `Unknown` / `Unsupported`，**不是 0**）。

**回退**：某项能力（如 QUIC 握手、STUN、NAT 类型判定、script 隔离）证据或环境不足 → 标 `DEFER`，在 `docs/architecture/MEASUREMENT-CATALOG.md` 写明未实现与触发条件；**不得用假实现或固定值充数**。

#### 6.3.5 W3.4 `storage`：历史数据

**必须实现**：保存 Path 元信息、测量结果、原始样本、统计数据、历史趋势、推荐记录、实际选择反馈、配置代际信息；可追溯、有时间戳、可过期、可清理、支持进程重启、不破坏历史结果语义、支持合理保留策略。

**硬约束**：优先轻量本地持久化；**不重新引入 PostgreSQL / Redis / Apalis / 消息队列**；若要更换现有 JSON 存储，必须先给出性能、可靠性与依赖成本依据（作为 Phase 2 决策记录）。

**闸门**：重启后数据可读（单测覆盖）；过期与清理行为可单测；写入具备原子性（临时文件 + 原子替换）；不自动删除用户数据（保留策略默认保守）。

**回退**：若现有 JSON 存储无法满足「原始样本 + 趋势」体量 → 先量化（写入量、磁盘占用、读取延迟）再决定；不得凭感觉换存储。

#### 6.3.6 W3.5 `scheduler`：调度

**必须实现**：单次 / 周期 / 手动触发；Path / Target / Workload / Matrix / Macro 指定；Profile；多 Path 并发、单 Path 并发限制、全局资源限制；超时、重试、取消、进度、任务状态、失败记录；网络环境变化与配置变化后的任务失效；**不同 Macro 不同资源预算**（大流量测速不得阻塞低成本延迟探测）；Adaptive Probe Interval、Lazy Probing、Idle Suspension。

**必须避免**：Goroutine 泄漏、连接泄漏、重复调度、无限重试、不受控后台任务、配置代际失效后继续应用旧结果。

**单测必须覆盖**（草案 §17.3）：并发限制、超时、取消、重试、重复任务、资源预算、Path 失效、配置代际变化、Goroutine 泄漏、连接泄漏。

**泄漏检查建议**：优先用标准库自检（如在测试中记录 `runtime.NumGoroutine()` 基线并在结束时断言回落），避免为测试引入新依赖；若确需引入 `go.uber.org/goleak` 之类，必须按 §5.30 与依赖审计要求说明用途、许可证与可替代性。

**闸门**：调度测试全绿；`-race` 通过；关闭时所有任务可取消且资源释放。

#### 6.3.7 W3.6 `scoring` + `selection`：Decision Engine

**必须实现**：

- 硬约束过滤：不可达、不支持目标协议、超过最大延迟、不满足最低可用性、不满足 Workload 约束、测量结果过期、必须指标缺失；被过滤项记入 `excluded_by[]`（**不静默丢弃**）。
- 置信度门槛：低于阈值归入探索集合，不参与正式排序。
- Workload Lexicographic 排序：排序键序列 = 策略（不是权重公式）；至少覆盖 Online Game / Voice / Video / Download / Web / General VPN；允许扩展与自定义。
- 稳定性：窗口分位数、**相对**滞回、最小驻留、冷却、连续失败阈值、恢复阈值（比故障更保守）、失败衰减而非驱逐、cold start 标 `unknown` + 探索配额、探索配额有上限。
- 输出：Top-N + 权重 + 理由（选择理由、排除理由、使用指标、缺失指标、数据新鲜度、置信度、策略 ID、决策有效期、重新评估条件、`rank_key[]`）。
- `ewma-v1`：保留历史语义与 golden fixtures；**路径级评分与节点级评分分开**，避免同一数据被双重计权；`ewma-v1` 分数不得直接当作实时排序键。

**单测必须覆盖**：EWMA、Percentile、Jitter、Packet Loss、Candidate Filtering、Workload Policy、Hysteresis、Cold Start、Failure / Recovery、Recommendation Explanation；并断言「同一候选集在不同 workload 下可得出不同推荐」。

**闸门**：`go test ./scoring/... ./selection/...` 与 `-race` 全绿；**golden fixtures 校验通过且数值未变**；注入抖动与瞬时失败不产生切换振荡（单测断言）。

**回退**：若新决策逻辑与 `ewma-v1` 语义冲突 → 保留 `ewma-v1` 原实现与 golden，新增独立路径级决策路径并记偏差；**不得修改 golden 期望值来让测试通过**。

#### 6.3.8 W3.7 `config` + `observability` + 安全边界

**必须实现**：预算与限制的配置项（并发、频率、字节上限、日流量、超时、空闲判定）；目标白名单/黑名单（拒绝 link-local、loopback、RFC 1918、云元数据地址）；不跟随重定向；解析后校验最终 IP（防 DNS 重绑定）；**禁止跳过 TLS 校验**；Path ID 校验；宿主身份；API 版本；敏感数据脱敏；历史数据最小化；日志默认不记录目标与凭据；取消语义；未通过验证的路径不得被推荐为可用。

**闸门**：安全相关单测全绿（越界目标被拒绝且可观测、预算超限被拒绝且可观测、取消生效）；脱敏生效（测试断言日志中无目标与凭据）。

**回退**：若某项安全控制需要新依赖 → 先评估标准库是否足够；确需引入则按依赖审计要求记录，并同步 `docs/THIRD_PARTY.md`。

#### 6.3.9 Phase 3 产出物与闸门

**产出物**：新增/修改的 Go 代码与单测；`$PHLOGO_WORK/evidence/w3*.log`；每波次的锁登记与释放记录；偏差台账更新。

**闸门**：

| 闸门 | 通过标准 |
|---|---|
| G3-1 | 七波次全部完成且各自局部回归通过 |
| G3-2 | 全量 `gofmt -l .` 为空、`go vet ./...`、`go build ./...`、`go test ./...`、`go test -race ./...` 全绿（基线 `PRE-EXISTING` 失败除外，且必须逐项列出） |
| G3-3 | `CORE_CLEAN`（Core 不依赖 adapters） |
| G3-4 | `ewma-v1` golden fixtures 校验通过且数值未变 |
| G3-5 | 四态语义在类型与测试中均可断言（无 `0` 冒充未知） |
| G3-6 | 未实现能力均已标 `DEFER` / `INVESTIGATE` 并写明触发条件或补证方法，无占位实现 |
| G3-7 | 无新增未审计依赖；`go.mod` / `go.sum` 变更已留证并说明理由 |

**失败回退**：任一波次无法通过闸门 → 回滚该波次（用 §3.3 的 `backup/` 还原 + 原子替换），保留证据，记偏差，重新评估是缩小范围（`DEFER`）还是补证据（`INVESTIGATE`）。

---

### Phase 4：Adapter 实现（= 草案 Phase D）

**输入**：Phase 3 完成的 Core 与 Engine Contract；Phase 2 的 D13/D14 边界。

**硬约束**：`adapters/` 必须实际存在并含可运行实现；**不得实现正式 Mihomo / Xray / sing-box 适配器，不得创建其空壳目录，不得提前引入其依赖**；Adapter 不得重实现评分与选择算法；Core 不得反向导入 Adapter。

#### 6.4.1 W4.1 `adapters/generic`

**必须实现**（草案 §10.2）：使用 PHLOGO 自己定义的 Engine Contract；不依赖任何特定代理软件；接收宿主提供的路径目录；为不同 Path 提供不同 Dial 能力；执行真实的指定 Path 探测；把测量结果提交给 Core；获取 Recommendation；把选择结果返回给调用者；处理配置代际与路径失效；处理取消、错误与资源释放；优先用 `net.Conn` / `net.PacketConn` / `context.Context`；**不得成为巨大的通用框架**。

**测试必须验证**（草案 §17.4）：能否正确注册 Path、能否使用指定 Dial、**是否真正通过指定路径执行测量**（必须能证明探测流量走的是指定 Path，例如通过本地可控测试服务器区分不同 Path 的响应特征）、能否提交结果、能否取得推荐、能否处理路径变化、能否正确释放资源。**不得仅通过接口编译宣称 Adapter 完成。**

**闸门**：`go test ./adapters/generic/...` 与 `-race` 全绿；「指定 Path 探测」有可证伪的测试；`go list -deps` 确认 `adapters/generic` 只依赖 Core 与标准库。

#### 6.4.2 W4.2 `adapters/standalone`（Reference Host）

**必须实现**（草案 §10.3）：能独立启动；能配置多个候选 Path；能执行真实网络探测；能展示不同 Path 的测量结果；能展示评分与排序；能展示最终 Recommendation；能展示选择原因；能观察路径质量变化；能验证切换阈值与滞回机制；能处理 Path 故障与恢复。

**硬约束**：必须有真实的网络执行路径；不得仅用固定延迟、随机数或 Mock 作为最终演示（测试专用 Mock 可存在但必须明确标注）；若示例宿主只能使用直接网络连接，**必须明确它验证的是直连路径，不得宣称已验证代理隧道端到端质量**。

**闸门**：可独立启动并跑通一次完整流程（测量 → 排序 → 推荐 → 理由 → 切换/不切换判定）；输出中能看出滞回与驻留生效；故障与恢复路径可观察。

**降级分支**（环境不满足时）：若无法构造多条真实不同路径 → 用「直连 + 不同目标 + 不同本地地址族/网卡」构造真实差异，并在输出与文档中显式声明验证范围仅为直连路径；**不得伪造代理隧道端到端结论**。

#### 6.4.3 W4.3 演示程序、示例与文档

**必须交付**：

- `cmd/phlogo-demo/`：可运行命令。
- `examples/config/`：示例配置（含一套本地可复现演示场景 + 一套真实网络环境可用测试配置）。
- `examples/integrations/`：接入示例（不实现正式宿主集成）。
- `adapters/README.md`：目录定位、边界、如何接入。
- `docs/adapters/`：`README.md`、`GENERIC-ADAPTER.md`、`STANDALONE-ADAPTER.md`、`ADAPTER-DEVELOPMENT.md`、`HOST-CAPABILITY-MAPPING.md`。
- 常见错误说明、运行输出示例、测试目标说明。

**可试用性闸门**：开发者应能在**不修改 Core** 的情况下运行示例；文档给出从零到成功运行的完整步骤。

#### 6.4.4 Phase 4 闸门

| 闸门 | 通过标准 |
|---|---|
| G4-1 | `adapters/` 实际存在且含可运行实现（非空目录、非计划列表） |
| G4-2 | Generic Adapter 全部要求满足，且「指定 Path 探测」有可证伪测试 |
| G4-3 | Standalone Adapter 可独立启动并展示测量/排序/推荐/理由/故障恢复 |
| G4-4 | 演示使用真实网络执行路径；任何 Mock 均已明确标注且非最终演示 |
| G4-5 | `adapters/mihomo`、`adapters/sing-box`、`adapters/xray` **不存在** |
| G4-6 | Core 不依赖 adapters（`CORE_CLEAN` 复检） |
| G4-7 | 开发者文档可照做跑通（至少由一个 agent 按文档实际跑一遍并留证） |

**失败回退**：若 Generic Adapter 膨胀为「通用框架」→ 按 §5.29 与草案 §10.2 收缩到最小必要接口，记偏差。若演示无法真实运行 → 缩小演示范围并显式声明限制，**不得用 Mock 顶替**。

---

### Phase 5：验证与优化（= 草案 Phase E）

**输入**：Phase 3 + Phase 4 全部代码；Phase 0 基线。

#### 6.5.1 测试矩阵（草案 §17）

| 类别 | 必须覆盖 | 命令 |
|---|---|---|
| Unit | Path Identity、Path Revision、Catalog Snapshot、Measurement Normalization、Unknown、Failed、Unsupported、EWMA、Percentile、Jitter、Packet Loss、Candidate Filtering、Workload Policy、Hysteresis、Cold Start、Failure / Recovery、Recommendation Explanation | `go test ./...` |
| Network（本地可控测试服务器） | TCP Connect、HTTP、TLS、DNS、RTT、TTFB、上传、下载、持续吞吐、并发、超时、取消、UDP、STUN、GeoIP Mock、IPv4、IPv6、部分失败、网络变化 | `go test ./... -run 'Network|Probe|Measure'`（以实际测试命名为准） |
| Scheduler | 并发限制、超时、取消、重试、重复任务、资源预算、Path 失效、配置代际变化、Goroutine 泄漏、连接泄漏 | `go test ./scheduler/... -race` |
| Adapter | 注册 Path、指定 Dial、**真正通过指定路径测量**、提交结果、取得推荐、处理路径变化、释放资源 | `go test ./adapters/... -race` |

#### 6.5.2 竞态、模糊、基准

```bash
# 用途：竞态检测
# 判读：出现 DATA RACE 即失败，必须修
ev p5-race go test -race ./...

# 用途：模糊测试（保留现有 FuzzComputeIdentity，按需新增）
# 判读：崩溃即失败；新增 fuzz 目标需在 TEST-STRATEGY.md 记录目标与不变量
ev p5-fuzz go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain

# 用途：基准（必须真实运行并记录结果）
# 判读：输出写入 BENCHMARKS.md；不得只写「已运行」而无数据
ev p5-bench go test -run '^$' -bench . -benchmem ./...
```

#### 6.5.3 网络模拟（`tc netem`）

**前置**：Linux 或 WSL2 且可 root；否则标 `DEFER` 并记录限制。**不得**在没有清理步骤的情况下修改宿主机网络。

```bash
# 用途：在独立 network namespace + veth 上注入延迟/抖动/丢包，避免影响宿主机网络
# 判读：ip netns list 出现 phlogo-test；清理命令必须执行
sudo ip netns add phlogo-test
sudo ip link add veth-host type veth peer name veth-test
sudo ip link set veth-test netns phlogo-test
sudo ip addr add 10.200.0.1/24 dev veth-host
sudo ip link set veth-host up
sudo ip netns exec phlogo-test ip addr add 10.200.0.2/24 dev veth-test
sudo ip netns exec phlogo-test ip link set veth-test up

# 用途：注入不同 RTT / Jitter / 丢包 / 带宽上限 / 突发丢包
# 判读：tc -s qdisc show 输出中可见配置与统计
sudo ip netns exec phlogo-test tc qdisc add dev veth-test root netem delay 50ms 10ms loss 1%
sudo ip netns exec phlogo-test tc qdisc show dev veth-test

# 用途：清理（必须执行）
sudo ip netns exec phlogo-test tc qdisc del dev veth-test root
sudo ip link del veth-host
sudo ip netns del phlogo-test
```

**必须构造的场景**（草案 §17.5）：不同 RTT、不同 Jitter、Packet Loss、Burst Loss、吞吐上限、临时断网、恢复、延迟突变、带宽突变；并验证算法是否真正做出合理选择（不只是「跑通」）。

#### 6.5.4 基准对比（可选，草案 §17.6）

对比对象：PHLOGO、sing-box URLTest、Xray Observatory / leastPing、Mihomo url-test。

**要求**：使用相同路径、目标与测量条件；**不能只比较分数**，需比较测量开销、实际响应、稳定性与切换行为；缺乏可比真实环境时**明确记录限制，不得伪造结果**。对比结果写入 `docs/implementation/BENCHMARKS.md`，每项标注证据等级（`Released` / `Open PR` / `Unverified` 等）。

#### 6.5.5 资源、依赖与安全审计

```bash
# 用途：确认无新增未审计依赖
# 判读：与 Phase 0/Phase 1 的依赖清单对比；新增项必须逐项说明
ev p5-deps bash -c "go list -m all; echo '----'; go mod why -m all"

# 用途：许可证核查输入
# 判读：新增依赖的许可证必须逐项确认并同步 docs/THIRD_PARTY.md
ev p5-license bash -c "cat docs/THIRD_PARTY.md"
```

**资源验证**：提供真实 Benchmark 与资源使用证据（空闲 CPU、活跃 CPU、内存、磁盘写入、探测流量、并发数、启动时间）；主动测速不得无限制占用带宽；不得为提升测试数量破坏宿主正常业务。

**安全审计清单**：越界目标被拒绝、字节上限生效、总超时生效、并发上限生效、速率限制生效、日流量上限生效、取消生效、TLS 校验未被跳过、凭据不出现在接口与日志、Path ID 校验生效、未通过验证的路径不被推荐为可用。

#### 6.5.6 Phase 5 闸门

| 闸门 | 通过标准 |
|---|---|
| G5-1 | Unit / Network / Scheduler / Adapter 四类测试全绿 |
| G5-2 | `go test -race ./...` 无 DATA RACE |
| G5-3 | Fuzz 有实际结果并记录；Benchmark 有实际数据并写入 `BENCHMARKS.md` |
| G5-4 | netem 场景已执行并记录结论，或已标 `DEFER` 并写明限制 |
| G5-5 | 资源预算与安全边界逐项验证通过（越界被拒绝且可观测） |
| G5-6 | 依赖与许可证审计完成，`docs/THIRD_PARTY.md` 已同步 |
| G5-7 | 无 TODO / 占位符 / 虚假测试结果；未实现项均已显式标注 |

**失败回退**：出现回归 → 回滚到上一波次状态（`backup/` + 原子替换），记偏差；出现无法在本次修复的缺陷 → 缩小能力范围并标 `DEFER`，在 `ROADMAP.md` 记录触发条件。

---

### Phase 6：文档与交付（= 草案 Phase F）

**输入**：Phase 3–5 全部产出；Phase 1/2 的裁决与定稿。

**性质**：文档同步是正式交付内容，不是可选收尾。

#### 6.6.1 必须新增/更新的文档

`docs/architecture/`（19 份）：`PRODUCT-BOUNDARY.md`、`SYSTEM-ARCHITECTURE.md`、`DESIGN-PRINCIPLES.md`、`PATH-MODEL.md`、`DOMAIN-MODEL.md`、`ENGINE-CONTRACT.md`、`MEASUREMENT-ENGINE.md`、`MEASUREMENT-CATALOG.md`、`MACRO-EXECUTION.md`、`DECISION-ENGINE.md`、`HOST-INTEGRATION-API.md`、`CONNECTION-LIFECYCLE.md`、`STORAGE.md`、`SCHEDULER.md`、`SECURITY.md`、`PERFORMANCE.md`、`DEPENDENCY-BOUNDARIES.md`、`LICENSING.md`、`REFERENCE-RESEARCH.md`。

`docs/adapters/`（5 份）：`README.md`、`GENERIC-ADAPTER.md`、`STANDALONE-ADAPTER.md`、`ADAPTER-DEVELOPMENT.md`、`HOST-CAPABILITY-MAPPING.md`。

`docs/implementation/`（5 份）：`ROADMAP.md`、`MIGRATION.md`、`TEST-STRATEGY.md`、`BENCHMARKS.md`、`IMPLEMENTATION-REPORT.md`。

`docs/refactor/`（8 份，见 §9 骨架）：`CURRENT-ARCHITECTURE.md`、`CODE-INVENTORY.md`、`DEPENDENCY-GRAPH.md`、`TRIM-DECISIONS.md`、`REMOVED-FEATURES.md`、`PRESERVED-COMPONENTS.md`、`DATA-MIGRATION.md`、`POST-TRIM-ARCHITECTURE.md`。

同步项：根 `README.md`、`docs/architecture/README.md`、`docs/refactor/README.md`、`docs/THIRD_PARTY.md`、现有依赖说明、CI 配置、示例配置、API 文档、Adapter 使用说明。

#### 6.6.2 文档准确性硬规则

- 历史文档必须区分：**历史实现 / 当前实现 / 已废弃设计 / 当前架构 / 尚未实现的计划**。
- **不得把计划写成实际能力**；`POST-TRIM-ARCHITECTURE.md` 只写实际存在的结构。
- **不得在 README 中宣称已支持 Mihomo、Xray 或 sing-box 集成**。
- 必须说明如何从 Core 开始编写自己的 Adapter，并给出从零到成功运行 Generic / Standalone Adapter 的完整步骤。
- 引用外部项目时必须带证据等级；`Open PR` / `Discussion-Issue` / `Marketing Claim` / `Unverified` 不得当作已实现能力。
- 调研包中涉及 Rust 路径的段落，引用时必须标注为「材料记载的旧快照」。

#### 6.6.3 CI 同步

保留现有有效检查（`gofmt` / `go vet` / `go build` / `go test` / `go test -race` / bench smoke / fuzz smoke），只补缺口：

- adapter 集成测试 job（或并入现有 job）。
- golden fixtures 校验（`ewma-v1`）。
- netem 场景（若环境支持；否则标 `DEFER` 并在 `TEST-STRATEGY.md` 说明）。
- 触发分支：现有 workflow 仅触发 `main`；若需要在其他分支验证，**先询问用户**再改，不得擅自扩大触发范围。

```bash
# 用途：确认 CI 改动后的实际内容
# 判读：与 Phase 0 记录的 CI 基线对比，差异逐条可解释
ev p6-ci bash -c "cat .github/workflows/*.yml"
```

#### 6.6.4 最终实施报告（草案 §23）

`docs/implementation/IMPLEMENTATION-REPORT.md` 必须记录 21 项：最终架构、现有代码复用情况、领域模型、Engine Contract、Matrix / Macro、完整测量能力映射、MiaoSpeed 参考成果、Scheduler、Storage、Scoring、Selection、Adapter 体系、Standalone 演示方法、删除/修改/新增的模块、Go 依赖变化、许可证与代码来源、单元测试与集成测试结果、Benchmark、资源开销、已知限制、未来宿主接入方式。

**每项功能必须标记**：`已完整实现并验证` / `已实现但存在限制` / `尚未实现`。**不能把未来计划当作已完成能力。**

#### 6.6.5 Phase 6 闸门

| 闸门 | 通过标准 |
|---|---|
| G6-1 | 三组文档（architecture 19 / adapters 5 / implementation 5）与 refactor 8 份全部到位且与代码一致 |
| G6-2 | 文档抽查通过：随机抽 5 处「当前架构」描述，均能在代码中找到对应文件与行号 |
| G6-3 | README 未宣称已支持 Mihomo / Xray / sing-box；给出了从 Core 写 Adapter 的路径与可运行步骤 |
| G6-4 | `docs/THIRD_PARTY.md` 已同步新增依赖与代码引用，许可证逐项标注 |
| G6-5 | CI 已同步且保留原有有效检查 |
| G6-6 | `IMPLEMENTATION-REPORT.md` 21 项齐备，每项带三态标记 |
| G6-7 | 最终报告（§10 模板）已填完，含「分支与远端」「执行偏差汇总」两节 |

**失败回退**：文档与代码不一致 → 以代码为准改文档；发现文档超前描述未实现能力 → 立即改为「尚未实现的计划」并记偏差。

---

## 7. 验收矩阵

> 每一行都必须实际执行并留证。**不通过时按「不通过处理」列执行，不得跳过、不得改判据**。

| # | 验收项 | 命令 | 通过标准 | 不通过处理 |
|---|---|---|---|---|
| A-01 | 远端 URL 正确且未猜测 | `git remote -v` | 记录到的 origin URL 与用户确认的一致；执行过程中未自行替换远端 | 停机，询问用户；不得自行改 remote |
| A-02 | `archive` 未被改动 | `git rev-parse archive`；与 Phase 0 记录的 SHA 比对 | SHA 完全一致；`archive` 上无本次新增提交 | 立即停止；查明是谁改了 `archive`；必要时由主控裁决回滚（**不得 force**） |
| A-03 | 本次改动只在新 `main` | `git branch --contains HEAD`；`git log --oneline archive..main` | `HEAD` 只属于 `main`；`archive..main` 的提交全部为本次任务产生 | 停机核对；不得把改动提交到 `archive` |
| A-04 | 无 force push | `git reflog` / `git log --oneline --all --graph -n 30`；远端 `git ls-remote` 与本地 SHA 对比 | 无重写历史的痕迹；远端分支为本地快进 | 停机交主控裁决 |
| A-05 | 工作区状态可解释 | `git status --porcelain=v1 -uall` | 为空，或剩余项已在偏差台账中逐项说明 | 补说明或回滚未完成波次 |
| A-06 | 格式检查 | `gofmt -l .` | 输出为空 | 修格式（`gofmt -w`）后重跑 |
| A-07 | 静态检查 | `go vet ./...` | 退出码 0 | 修复后重跑；不得用 `//nolint` 掩盖真实问题 |
| A-08 | 构建 | `go build ./...` | 退出码 0 | 修复后重跑 |
| A-09 | 单元测试 | `go test ./...` | 退出码 0；`PRE-EXISTING` 失败已逐项列出且非本次引入 | 修复回归；不得 skip / 删除测试来通过 |
| A-10 | 竞态检测 | `go test -race ./...` | 无 `DATA RACE` | 修复并发问题；不得改为非 race 运行 |
| A-11 | 基准 smoke | `go test -run '^$' -bench . -benchtime=1x ./...` | 退出码 0 | 修复；记录失败原因 |
| A-12 | 模糊 smoke | `go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain` | 无崩溃 | 修复；记录失败用例 |
| A-13 | `ewma-v1` golden 兼容 | 运行 golden fixtures 相关测试（路径以 Phase 1 确认为准） | 全部通过且**期望数值未改动** | 回滚 W3.6 的相关改动；**不得修改 golden 期望值** |
| A-14 | Core 不依赖 adapters | `go list -deps ./domain ./engine ./measurement ./scheduler ./storage ./scoring ./selection ./config ./observability \| grep adapters` | 无输出（`CORE_CLEAN`） | 修正导入方向；不得在 Core 里 import adapters |
| A-15 | 未创建正式宿主适配器目录 | `ls adapters` | 只有 `README.md`、`generic/`、`standalone/`（及实际新增的非宿主目录）；**不存在** `mihomo` / `sing-box` / `xray` | 删除空壳目录并记偏差 |
| A-16 | Generic Adapter 真实指定 Path 探测 | `go test ./adapters/generic/... -run <指定路径探测测试> -v` | 测试能证明探测流量走的是指定 Path（可证伪） | 补测试或修实现；**不得用接口编译通过代替** |
| A-17 | Standalone 演示可运行 | 按 `docs/adapters/STANDALONE-ADAPTER.md` 的命令实际运行一次 | 能看到测量、排序、Recommendation、理由；滞回与驻留可观察 | 修实现或修文档；降级时必须显式声明验证范围 |
| A-18 | 演示非 Mock | 检查演示配置与代码路径 | 最终演示使用真实网络执行路径；任何 Mock 均有明确标注 | 改用真实路径，或显式声明限制并记偏差 |
| A-19 | 未知不被当作 0 | 相关单测（Unknown / Failed / Unsupported） | 断言通过；无 `0` 冒充未知 | 修类型与序列化；补断言 |
| A-20 | 未测量不被当作健康 | 决策相关单测（cold start / 置信度） | 未测量候选不进入正式排序 | 修决策流水线 |
| A-21 | 端到端语义不被节点延迟冒充 | 测量 provenance 相关单测 | 每条样本都带测量范围与 `observer`；节点延迟未写成端到端 RTT | 修 provenance 字段与文档 |
| A-22 | 安全边界生效 | 安全相关单测 | 越界目标、字节上限、超时、并发上限、速率限制、日流量上限、取消全部生效且可观测；TLS 校验未跳过 | 修实现；不得放宽校验来让测试通过 |
| A-23 | 凭据不外泄 | `grep -rIn -E 'password|secret|private_key|token' --include='*.go' .`（人工判读）+ 脱敏测试 | 接口与日志中无凭据；只返回不透明 `path_id` | 修脱敏与接口；同步文档 |
| A-24 | 资源预算 | 资源相关单测 + Benchmark | 并发、字节、时间、频率上限均生效；Benchmark 有实际数据 | 修实现或收紧默认配置并记录 |
| A-25 | 无 Goroutine / 连接泄漏 | `go test ./scheduler/... -race`（含泄漏断言） | 泄漏断言通过 | 修复；不得删除断言 |
| A-26 | 存储可重启且不删数据 | 存储相关单测 | 重启后数据可读；过期与清理可配置；默认不自动删用户数据 | 修实现；不得以「清理」为名删数据 |
| A-27 | 依赖与许可证 | `go list -m all`；`cat docs/THIRD_PARTY.md` | 无未审计新增依赖；许可证逐项标注；`THIRD_PARTY.md` 已同步 | 补审计或移除依赖 |
| A-28 | 文档与代码一致 | 随机抽 5 处「当前架构」描述，定位对应文件与行号 | 5/5 可定位 | 以代码为准改文档 |
| A-29 | README 未夸大 | `cat README.md` | 未宣称已支持 Mihomo / Xray / sing-box；给出从 Core 写 Adapter 的路径与可运行步骤 | 改 README |
| A-30 | 无「已执行/已完成」式虚报 | 通读 `docs/implementation/IMPLEMENTATION-REPORT.md` 与最终报告 | 每项功能带三态标记；未实现项未被写成已实现 | 改正并记偏差 |
| A-31 | netem 场景 | §6.5.3 命令 + 场景测试 | 场景已执行并记录结论；或已标 `DEFER` 并写明限制 | 补执行或补限制说明 |
| A-32 | 基准对比 | §6.5.4 | 有对比结论与证据等级；或明确记录缺乏可比环境的限制 | 补记录；**不得伪造结果** |
| A-33 | 偏差台账完整 | `cat $PHLOGO_WORK/deviations.md` | 每条含 9 个字段；最终报告已汇总 | 补全台账 |
| A-34 | 锁与备份可追溯 | `ls $PHLOGO_WORK/locks $PHLOGO_WORK/backup` | 波次锁已释放；备份存在 | 补记录；未释放的锁必须说明 |

---

## 8. `docs/refactor/` 八份文档骨架

> **重要**：`docs/refactor/` 在仓库中已存在同名文件（公开观察，2026-12-10，至少 12 个条目）。本次动作是**审计并更新/对齐**，不是新建。更新时必须保留原有历史内容与审计证据，**不得删除历史文档与 `_evidence/`**；内容不再适用时归档并标注。旧计划文件 `docs/refactor/PhlogoGnosis-审计与裁剪-执行计划.md` 必须保留。

每份文档统一在开头加「状态与证据」块：

```markdown
> 状态：<历史记录 | 当前实现 | 已废弃设计 | 当前架构 | 尚未实现的计划>
> 证据基准：<commit SHA>（<日期>）
> 证据规则：每条结论可回指「文件路径:行号」或命令输出；证据不足标 INVESTIGATE。
```

### 8.1 `CURRENT-ARCHITECTURE.md`

必含：
1. 状态与证据块。
2. 仓库与模块身份：仓库名、远端 URL（实测值）、`go.mod` module 路径、Go 版本、分支口径（`main` / `archive` / `rust-core`）。
3. 目录树（实际，命令 `find . -type f -name '*.go' | sort` 的结果整理）。
4. 包职责表：`包 | 职责 | 关键类型/接口 | 依赖 | 证据（路径:行号）`。
5. 依赖方向图（ASCII 或表格）：`adapters → engine → Core → scheduler → storage` 的实际形态。
6. 数据流：宿主提供路径 → 调度 → 测量 → 存储 → 评分 → 决策 → 推荐输出 → 宿主回报。
7. 现有能力清单（已实现 / 部分实现 / 未实现）。
8. 已知技术债清单。
9. 与「裁剪前」的差异摘要（指向 `REMOVED-FEATURES.md`，不重复展开）。

### 8.2 `CODE-INVENTORY.md`

必含：
1. 状态与证据块。
2. 清单表：`路径 | 包 | 类型/函数 | 职责 | 裁决 | 证据（路径:行号） | 备注`。
3. 裁决汇总：按七类裁决计数。
4. `MISSING` 清单：计划/草案提到但仓库中不存在的对象。
5. `INVESTIGATE` 清单：缺什么证据、如何补。
6. 复用判定：哪些代码直接复用、哪些需修、哪些新增。

### 8.3 `DEPENDENCY-GRAPH.md`

必含：
1. 状态与证据块。
2. 包级依赖表：`包 | 导入（内部） | 导入（外部） | 是否合规 | 证据`。
3. 外部依赖表：`模块 | 版本 | 用途 | 为什么标准库不够 | 维护状态 | 许可证 | 资源成本 | 可替代性`。
4. 依赖方向校验命令与结果（`CORE_CLEAN` 证据）。
5. 违规与待修项清单。
6. 许可证与 `docs/THIRD_PARTY.md` 的对应关系。

### 8.4 `TRIM-DECISIONS.md`

必含：
1. 状态与证据块。
2. 裁剪范围与时间线（已完成部分，**保留原历史内容**）。
3. 裁决明细表：`ID | 对象 | 裁决 | 理由 | 证据 | 回退方式`。
4. 本次新增裁决（与旧裁决分开标注）。
5. 取舍理由：与旧计划/调研包建议不一致之处及原因。
6. 未决项：`DEFER` / `INVESTIGATE` 及其触发条件。

### 8.5 `REMOVED-FEATURES.md`

必含：
1. 状态与证据块。
2. 已移除功能表：`功能 | 原位置 | 移除原因 | 证据 | 是否可恢复 | 归档位置`。
3. 移除的外部服务依赖（PostgreSQL / Apalis / 订阅分发 / Web 面板 / 管理 API 等，以实际为准）。
4. 历史文档与证据的归档位置（**不删除**，只标注）。
5. 移除对现有用户数据的影响说明（指向 `DATA-MIGRATION.md`）。

### 8.6 `PRESERVED-COMPONENTS.md`

必含：
1. 状态与证据块。
2. 保留组件表：`组件 | 路径 | 保留理由 | 依赖 | 风险 | 证据`。
3. `ewma-v1` 专项：位置、语义、golden fixtures 路径与数值、兼容策略。
4. Engine Contract 专项：现有可选接口清单与能力语义。
5. Matrix / Macro 专项：现状与保留范围。
6. 需解耦保留（`KEEP AND DECOUPLE`）项与解耦方式。

### 8.7 `DATA-MIGRATION.md`

必含：
1. 状态与证据块。
2. 数据模型变更表：`旧结构 | 新结构 | 兼容策略 | 迁移是否必需 | 证据`。
3. 历史数据处理原则：**不自动删除用户数据**；保留策略可配置；过期与清理行为说明。
4. 重启与恢复语义。
5. 迁移验证方法与测试。
6. 回滚方案（数据层回滚必须无损）。

### 8.8 `POST-TRIM-ARCHITECTURE.md`

**只写实际存在的结构。** 必含：
1. 状态与证据块。
2. 裁剪后目录树（实测）。
3. 包职责与依赖方向（实测）。
4. 实际存在的能力清单（**不得写入计划中的能力**）。
5. 与 `CURRENT-ARCHITECTURE.md` 的差异（若两者相同需说明原因）。
6. 未实现能力清单（明确标注「尚未实现」，并指向 `docs/implementation/ROADMAP.md`）。

**填写规则**：每一条「实际存在」都必须能定位到文件与行号；无法定位的条目必须删掉或移入「尚未实现」。

---

## 9. 最终报告模板

> 交付时填入 `docs/implementation/IMPLEMENTATION-REPORT.md`（草案 §23 的 21 项内容见 §6.6.4），并把下面这份「9 问 + 两节」作为**最终汇报正文**（可作为 `IMPLEMENTATION-REPORT.md` 的开头或独立章节）。
> 填空规则：每一问都必须给出**可核查证据**（文件路径 + 行号，或命令输出）；无法回答的写「未完成 / 证据不足」并说明原因，**不得留空、不得用「基本完成」这类模糊表述**。

```markdown
# PhlogoGnosis 后续改造 · 最终报告

## 0. 基本信息
- 执行时间：<起止日期，含时区>
- 执行 agent：<名称/数量>
- 基线 commit：<SHA>
- 结束 commit：<SHA>
- 机器与波次：<逻辑核/内存/并行上限>

## 1. 删除了什么
- 已删除模块/文件：<逐项列出，带原路径与证据>
- 本次新增删除：<逐项>
- 未删除但已归档标注：<逐项>
- 证据：<路径:行号 或 命令输出>

## 2. 保留了什么
- 保留组件：<逐项，带保留理由与证据>
- 关键保留：`ewma-v1`（位置 / golden fixtures 路径与数值 / 校验结果）、Engine Contract、Matrix/Macro、Scheduler 语义、Storage 数据结构
- 证据：<路径:行号>

## 3. 拆分了什么
- 拆分/解耦项：<原位置 → 新位置，理由，证据>
- 依赖方向变化：<之前 → 之后>
- 证据：<路径:行号 或 `CORE_CLEAN` 校验输出>

## 4. 哪些代码最值得进入下一阶段
- 候选清单：<逐项 + 理由 + 依赖 + 预估工作量>
- 排序依据：<可复用性 / 测试覆盖 / 与目标架构契合度>
- 证据：<路径:行号>

## 5. workspace / 模块剩多少
> 口径说明：原问题的「workspace 剩多少 crate」属 Rust 时代口径；仓库已完成 Rust → Go 迁移，本次以 **Go package 数量与目录清单** 回答，并保留历史口径说明。
- Go package 数量：<数值>（`go list ./... | wc -l`）
- 目录清单：<实测>
- 直接依赖数：<数值>（`go list -m all` 中的直接依赖）
- 历史口径：Rust 时代 workspace / crate 数量为 <数值或「以 docs/refactor 历史记录为准」>
- 证据：<命令输出>

## 6. 删了哪些外部服务依赖
- 已移除：<逐项，例如 PostgreSQL / Apalis / 订阅分发 / Web 面板 / 管理 API 等，以实际为准>
- 本次新增移除：<逐项>
- 仍保留的外部依赖：<逐项 + 用途 + 许可证>
- 证据：<路径:行号 或 依赖清单输出>

## 7. 是否真正摆脱旧产品核心架构
- 判定：<是 / 部分 / 否>
- 判据逐条：<节点收集、测速、评分、订阅分发、管理 API、Web 面板、PostgreSQL-Apalis 等逐项对照>
- 残留：<仍存在的旧架构痕迹及原因>
- 证据：<路径:行号>

## 8. 还有什么技术债
- 清单：<逐项 + 影响 + 触发条件 + 建议处理时机>
- 已知限制：<逐项>
- 未实现能力（`DEFER`）：<逐项 + 触发条件>
- 证据不足项（`INVESTIGATE`）：<逐项 + 缺什么 + 怎么补>
- 证据：<路径:行号>

## 9. 下一阶段如何改造
- 建议顺序：<1..n，每项含目标、依赖、验收方式>
- 与本次的衔接点：<哪些接口/类型可直接复用>
- 风险：<逐项>
- 明确不做：<逐项>

## 10. 分支与远端
- 仓库名（实测）：<…>
- 远端 URL（`git remote -v` 实测）：<…>
- `go.mod` module 路径：<…>
- 分支清单：<main / archive / rust-core / 其他，含各自 SHA>
- `archive` 与 `main` 的关系：<祖先关系结论>
- `archive` 是否被改动：<否 / 说明>
- 冻结步骤：<已执行 / 已确认现状已完成而跳过>
- 是否发生过 force push：<必须为「否」>
- 证据：<$PHLOGO_WORK/evidence/p0-*.log 关键行>

## 11. 执行偏差汇总
> 完整台账见 `$PHLOGO_WORK/deviations.md`；此处必须列出全部条目（含已解决）。
| ID | 发现时间 | 计划条目 | 实际情况 | 证据 | 采取动作 | 影响范围 | 是否需回滚 | 状态 |
|---|---|---|---|---|---|---|---|---|
| D-001 | | | | | | | | |

- 偏差总数：<n>；已解决：<n>；待定：<n>；阻塞：<n>
- 计划修订类偏差：<逐条 + 取舍理由>
- 因环境限制而降级/DEFER 的项：<逐条 + 限制说明>
- 未使用的计划条目：<逐条 + 原因>

## 12. 验收矩阵结果
- 通过：<n>/34；未通过：<逐项 + 处理>
- `PRE-EXISTING` 基线失败：<逐项>

## 13. 功能三态标记（草案 §23 要求）
| 功能 | 状态（已完整实现并验证 / 已实现但存在限制 / 尚未实现） | 证据 | 限制说明 |
|---|---|---|---|
| <逐项，覆盖最终架构、代码复用、领域模型、Engine Contract、Matrix/Macro、测量能力映射、MiaoSpeed 参考成果、Scheduler、Storage、Scoring、Selection、Adapter 体系、Standalone 演示、模块增删改、依赖变化、许可证与代码来源、测试结果、Benchmark、资源开销、已知限制、未来宿主接入方式> | | | |
```

---

## 10. 交付物清单与收尾

### 10.1 本计划任务本身的交付物

- 本文件 `PhlogoGnosis-后续改造-详细执行计划.md`（唯一交付物）。

### 10.2 执行 agent 的交付物（由执行 agent 产出，本计划不代为产出）

| 类别 | 交付物 |
|---|---|
| 代码 | `domain/`、`engine/`、`measurement/`、`scheduler/`、`storage/`、`scoring/`、`selection/`、`config/`、`observability/` 的新增/修改；`adapters/{generic,standalone,README.md}`；`cmd/phlogo-demo/`；`examples/{config,integrations}` |
| 测试 | Unit / Network / Scheduler / Adapter 测试；`-race`；fuzz；bench；netem 场景（可 `DEFER`） |
| 文档 | `docs/architecture/` 19 份、`docs/adapters/` 5 份、`docs/implementation/` 5 份、`docs/refactor/` 8 份（更新）、根 `README.md`、`docs/architecture/README.md`、`docs/refactor/README.md`、`docs/THIRD_PARTY.md` |
| CI | 保留现有检查 + 补 adapter 集成、golden fixtures、（可选）netem |
| 报告 | `docs/implementation/IMPLEMENTATION-REPORT.md`（21 项 + 三态标记）+ §9 模板填写的最终报告 |
| 证据 | `$PHLOGO_WORK/evidence/*.log`、`$PHLOGO_WORK/deviations.md`、`$PHLOGO_WORK/locks/OWNERS.tsv`、`$PHLOGO_WORK/wave-plan.md`；精选摘要同步到 `docs/refactor/_evidence/` |

### 10.3 收尾动作

```bash
# 用途：确认锁已全部释放、临时文件已清理、备份保留
# 判读：locks 下无残留 .lock（OWNERS.tsv 保留）；tmp 为空；backup 非空
ls -1 "$PHLOGO_WORK/locks"
ls -1 "$PHLOGO_WORK/tmp"
ls -1 "$PHLOGO_WORK/backup" | head

# 用途：最终一致性检查（不改动仓库）
# 判读：工作区状态可解释；远端与本地 SHA 对应
ev final-status git status --porcelain=v1 -uall
ev final-lsremote git ls-remote --heads origin
```

**收尾纪律**：
- 不推送未与用户确认的分支改动。
- 不发布 issue / PR。
- 不删除任何历史文档与审计证据。
- 偏差台账与最终报告必须完整交付。

---

## 11. 附录

### 11.1 术语对照（用户草案 ↔ 调研包 ↔ 本计划）

| 用户草案术语 | 调研包术语 | 本计划采用 |
|---|---|---|
| Path（拓扑） | PathTemplate | PathTemplate |
| Candidate / PathInstance | PathInstance | PathInstance（候选） |
| 测量样本 | Observation | Observation |
| Hop | element（路径元素） | Hop（元素） |
| Node | 既有 `domain.Node` | 保持不变，**不改写语义** |
| Workload | workload | Workload（可扩展策略注册） |
| Target | target_scope | Target / target_scope（入 `path_id`） |
| 配置代际 | revision / generation | Revision / Generation |
| 推荐 | recommendation（集合 + 权重 + 理由） | Recommendation（Top-N + 权重 + 理由 + `excluded_by[]`） |

### 11.2 命令速查

```bash
# 基线
git remote -v; git branch -vv --all; git ls-remote --heads origin
git status --porcelain=v1 -uall; git rev-parse HEAD
go version; cat go.mod; go list ./...
gofmt -l .; go vet ./...; go build ./...; go test ./...; go test -race ./...
go test -run '^$' -bench . -benchtime=1x ./...
go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain

# 依赖
go mod graph; go mod why -m all; go list -deps ./... | sort -u

# 依赖方向
go list -deps ./domain ./engine ./measurement ./scheduler ./storage ./scoring ./selection ./config ./observability | grep -E '(^|/)adapters(/|$)' && echo VIOLATION || echo CORE_CLEAN

# 证据与锁
ev <name> <cmd...>; lock <file> <owner>; unlock <file>; bak <file>; atom <src> <dst>
```

### 11.3 证据等级标签（引用外部资料时必须标注）

`Released` / `Merged` / `Open PR` / `Discussion-Issue` / `Research-Standard` / `Marketing Claim` / `Unverified`。**不得混用**；`Open PR` 与 `Discussion-Issue` 不得当作已实现能力；`Marketing Claim` 不得进入能力清单。

### 11.4 本计划的已知不确定项（执行时必须复测）

1. 仓库是否已更名为 `PhlogoGnosis`（公开观察为 404，**不得据此断言未改名**）。
2. `archive` / `rust-core` 的确切语义与冻结是否已完成。
3. `docs/research/` 是否在仓库内。
4. `adapters/`、`cmd/`、`examples/` 是否已存在（公开观察为不存在）。
5. `ewma-v1` golden fixtures 的实际位置与数值。
6. 现有 Engine Contract 是否已包含被动遥测 / 网络变化通知 / 真实 Path Probe 能力。
7. CI 是否已覆盖 adapter / golden / netem。
8. 执行环境是否可 root、可用 `tc`、可用 WSL2、可访问外网。

> 以上每一项在 Phase 0 都有对应命令与闸门；**任何一项的实测结果与本计划记载不符，都必须记入偏差台账并以实测为准。**
