# 10 基线评估（字典序 + hysteresis）

## 现有确定性基线

`selection` 的默认路径是：硬约束 → 置信度门槛 → 工作负载字典序排序 → 相对 hysteresis / MinDwell / Cooldown / 确认数 → Top-N 权重。已有测试覆盖策略差异、硬约束排除、相对 hysteresis、dwell/cooldown/确认、失败降级与恢复、冷启动探索、`ewma-v1` 仅解释不参与排序（`TestEWMAProfileDoesNotAffectRanking`）。

## 数据驱动的不足证据

- 工作树无真实观测/反馈记录（见 `data-audit.md`），无法计算切换频率、抖动、错误切换率或收益。
- 因此没有“字典序不足”的**可复现证据**；不能凭印象判定需要 ML。
- 帕累托层可以在无监督数据的情况下提供确定性、可解释的候选裁剪，但它是否改变结果只能在有数据后评估；本项只交付默认关闭的实现与单测，不声称线上收益。

## 基线命令

```bash
go test -count=1 ./selection/... ./scoring/...
go test -count=1 -run 'TestEWMAProfileDoesNotAffectRanking' ./...
```

CI：`go-verify.yml` 的 `ewma golden fixture` 步骤单独跑 `TestEWMABaselineFixture`；`TestEWMAProfileDoesNotAffectRanking` 在 `go test ./...` 内。
