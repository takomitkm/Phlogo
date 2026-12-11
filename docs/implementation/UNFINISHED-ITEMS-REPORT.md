# 未完项实现报告（2026-12-11）

> 依据：`docs/plans/PhlogoGnosis-未完项计划/`（用户 2026-12-11 裁决版）。
> 范围：执行主文件夹 03、04、07、10、11、12；`不符合嵌入式定位-暂缓/` 全部不实现（01、02、05、06、08、09）。

## 1. 结论

- 主文件夹 6 项全部处理完毕：04、11、03、07、12 已实现并通过 CI；10 完成数据审计与基线评估，ML 判定 **no-go**，帕累托层作为默认关闭的可选实现交付。
- 全部编译与测试在 GitHub Actions 完成（本机未安装 Go）；真实代理用户级测试在校机与 102 完成。
- 未发现需要用户裁决的互斥冲突；唯一环境限制是两台执行机均无全局 IPv6，IPv6 STUN 真实部署记 `ENV-BLOCKED`。

## 2. 改了什么

| 项 | 变更 | 测试/证据 |
|---|---|---|
| 04 IPv6 STUN/NAT | `stun.ip_family` + `stun.ipv6_nat_class`（no_nat/nat66/unknown）；无 alternate 强制 unknown；IPv6 解码与 loopback 分类测试 | `measurement/netmacro/stun.go`、`stun_test.go`、`measurement/defaults/registry.go`；`docs/evidence/04/` |
| 11 低功耗档位 | `engine.PowerState`/`PowerStateSource`/`CapPowerState`；profiles + 滞回；interval/fresh/budget/heavy 门控；`PowerConfig` 默认关闭 | `scheduler/power.go`、`power_test.go`、`config/config.go`、`config_test.go`；`docs/evidence/11/` |
| 03 QUIC 握手 | `PathQUICDialer`/`CapQUICProbe`；`quic_probe` 宏与失败分类；**不引入 quic-go**，缺宿主能力为 unsupported | `measurement/quicprobe/`、`engine/contract.go`、`measurement/defaults/registry.go`；`docs/evidence/03/` |
| 07 多跳 | 逐跳 provenance 字段与校验、链身份、`CapMultiHop`、假 dialer 内部测试；不做链级拨号 | `domain/observation.go`、`domain/path.go`、`domain/multihop_test.go`、`testing/multihop/`；`docs/evidence/07/` |
| 12 ICMP/PMTU | ROADMAP 补行；`CapICMP`/`CapPMTU` 分离；RFC 8899 UDP 填充 PMTU 搜索 + 宏；ICMP raw deferred | `measurement/pmtu/`、`pmtu_test.go`、`testing/pmtu/`；`docs/evidence/12/` |
| 10 帕累托/ML | 数据审计（0 真实记录/0 标签）→ ML no-go；可选 Pareto 预筛默认关闭，禁用时逐位不变 | `selection/pareto.go`、`pareto_test.go`、`docs/evidence/10/` |
| CI | `go-verify.yml` 新增 tagged / windows-unit / compile-only matrix；`e2e-build.yml` 增 feature 测试二进制 | `docs/evidence/CI-RUNS-2026-12-11.md` |

## 3. 证据路径

- CI：`docs/evidence/CI-RUNS-2026-12-11.md`（run 48664118973 / 48667164061 / 48670014068 / 48670576469）
- 用户级真实代理测试：`docs/evidence/user-tests-2026-12-11.md`（校机 + 102，配置未入库）
- IPv6：`docs/evidence/04/ipv6-run.md`（ENV-BLOCKED）
- PMTU：`docs/evidence/12/run.md`（102 user namespace，MTU 1300 → 1300，9 轮）
- 依赖：`docs/evidence/03/deps-licenses.md`（不引入 quic-go）

## 4. 未验证 / 未实现

- IPv6 STUN 真实部署：**ENV-BLOCKED**（校机/102 无全局 IPv6）。
- QUIC 真实握手：需要宿主自带 QUIC 栈；本库无 quic-go，未做真实握手。
- 低功耗真机：无 Android/iOS 宿主，未做真机验证。
- 多跳真实链：按决议仅 fake dialer 内部测试。
- ICMP raw socket：按决议 deferred，未实现。
- 10 的 ML：无真实数据，no-go；Pareto 层未在真实数据上评估收益。

## 5. 偏差与冲突

- 未发现代码与计划互斥冲突；`00` §11.3 关于 02/08“可保留为内部测试工具”与用户“暂缓文件夹不实现”的范围表述按用户本次指令处理为**不实现**（如需保留内部工具，另开任务）。
- `docs/plans/` 内文档原文的“禁止推送、禁止改远端”是计划编写时的约束；本次按用户“先上传 + 用 GitHub Actions 编译”的明确指令执行，已推送分支/PR，仅用于 CI 与评审。
- 计划文档要求“本地提交、不推送”与本次用户指令冲突，按用户当次指令执行（推送到 `plan/embedded-unfinished` / PR #1）。

## 6. 需要用户裁决

无阻塞项。可选后续：是否把 02/08 的内部测试工具按 `00` §11.3 作为可选 build tag 保留；是否需要开启 Pareto 层（需先提供真实历史数据）。
