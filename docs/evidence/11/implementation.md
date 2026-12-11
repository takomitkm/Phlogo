# 11 实现说明：移动端低功耗档位

## 接口

- `engine.CapPowerState`：宿主声明能够上报电源状态。
- `engine.PowerStateSource.PowerState(ctx)` 返回 `engine.PowerState`：
  - `BatteryPercent *int`、`Charging *bool`、`LowPowerMode *bool`、`Metered *bool`
    用指针区分“未知”与真实的 0/false；`Radio` 为 `unknown/wifi/cellular/ethernet/none`；
  - `ReportedAt` 必填，过期状态视为未知。
- Core **不读取任何平台电源 API**，不引入移动端依赖。

## 档位与行为（`scheduler/power.go`）

| 档位 | 判定 | 周期倍率 | Fresh 窗口倍率 | 重探测 | 预算比例 |
|---|---|---|---|---|---|
| `normal` | 各项已知且健康 | 1 | 1 | 允许 | 1 |
| `metered` | `Metered=true` | 1.5 | 2 | 允许 | 0.5 |
| `low_power` | 低电量模式 / 电量 ≤ low 阈值 | 2 | 3 | 禁止 | 0.5 |
| `critical` | 未充电且电量 ≤ critical 阈值 | 4 | 6 | 禁止 | 0.25 |
| `offline` | 无线电关闭 | 4 | 6 | 禁止且暂停周期探测 | 0.25 |
| `unknown` | 状态缺失/过期/字段未知 | 保持当前档位 | — | — | — |

- 滞回：升级到 `critical`/`offline` 立即生效；其他切换需要连续 `Confirmations` 次一致上报。
- `PowerConfig.Enabled` 默认 `false`；关闭时行为与改动前完全一致。
- `measurement.Budget.SetScale` 只收紧、不放松既有限额；档位恢复时还原为 1。
- 未知/过期状态**不会**被当成健康或非计费网络。

## 测试

`scheduler/power_test.go`：
- `TestDerivePowerProfile`：11 个状态组合，含 unknown/stale/缺时间戳；
- `TestPowerProfileHysteresis`：critical 立即升级、恢复需三次确认、unknown 保持当前档位；
- `TestPowerPolicyMapping`：档位倍率/预算/重探测关系；
- `TestScaleSizeParamsNeverIncreases`：参数缩放只降不升；
- `TestBudgetScaleTightensHardLimit`：缩放后的硬限额；
- `TestSchedulerOfflineProfileSuspendsPeriodic`：offline 暂停周期探测并恢复；
- `TestSchedulerLowPowerRejectsHeavyJob`：低功耗拒绝重探测；
- `TestSchedulerPowerStateValidation`：非法状态被拒绝。

`config/config_test.go`：`TestPowerConfigValidationAndDefaultOff`。

## 未做 / 边界

- 无 Android/iOS 宿主与真机：真机验证记 `ENV-BLOCKED`；注入测试不能冒充真机结果。
- 档位只影响本库探测节奏，不改变宿主连接策略/保活。
