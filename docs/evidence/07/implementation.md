# 07 实现说明：多跳编排（仅 provenance + 链身份）

按 `00-未完项清单与总则.md` §11.4：**链级拨号降级为内部测试，必须使用假 dialer、不发真实网络；库本身只保留逐跳 provenance 数据结构与单元测试，不实现链级拨号**。

## 变更

1. `domain/observation.go`
   - `HopLevel`（`per_hop` / `chain`）；
   - `Provenance` 新增 `ChainID`、`HopLevel`、`HopIndex`、`HopIdentity`、`HopRole`；
   - 校验：per-hop 必须带 chain id / 非负 index / hop identity / 合法 role；chain-level 必须 `HopIndex=-1` 且不带 hop identity；空 HopLevel 保持旧行为。
2. `domain/path.go`
   - `ComputeChainIdentity(hops)`：对有序 role+hop-identity 做域分离 SHA-256；显示名/外部引用/目录顺序不影响，跳序改变会改变身份；
   - `PathInstance.ChainIdentity()`。
3. `engine/contract.go`：`CapMultiHop` 能力位。
4. `scheduler/scheduler.go`：path 能力映射在 host 声明 `CapMultiHop` 时带 `multi_hop`。
5. `testing/multihop/chain_test.go`（`-tags multihop`）：假 dialer 记录跳序；per-hop 与 chain-level provenance 不混写；hop 失败与 chain 失败分别保留各自 level。

## 未做 / 边界

- **不实现**链级拨号、failover、重路由（需另行确认，`SCOPE-EXPAND`）。
- 内部测试不是真实多跳网络验证；未做真实链路验证。
- 无新依赖。
