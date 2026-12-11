# 02 harness 说明

- `testing/netem/netem_test.go`：
  - `requireNetem`：检查 `euid==0`、`tc` 可执行、`tc qdisc add dev lo root netem loss 0%` 成功后再删除；失败即 `t.Skip`。
  - `addQdisc` / `delQdisc`：独立执行 `tc qdisc ...`，错误带完整命令与 stderr。
  - `measureUDP`：本地 UDP echo（服务端 goroutine），按场景发送 N 个探针，统计 loss / p50 / elapsed。
  - `TestNetemScenarios`：逐场景执行并在 `t.Cleanup` 清理；结束后检查无 `netem` 残留。
- 仅使用标准库 + 系统 `tc`，不引入任何 Go 依赖；不修改产品代码。
- 运行：
  - CI：`sudo -E env "PATH=$PATH" go test -count=1 -tags netem -v ./testing/netem/...`
  - 手动 Linux root：同上（无 `sudo` 时直接 `go test`）。
  - 无权限环境：自动 skip，不把 skip 当通过。
