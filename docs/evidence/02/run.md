# 02 运行记录（GitHub Actions，kernel-level）

- 工作流：`Netem scenarios`（可选、非阻塞）run **48680864159**，提交 `16f9d84`
- Runner：`ubuntu-latest`（root via passwordless sudo，安装 `iproute2`）
- 命令：`sudo env "PATH=$PATH" go test -count=1 -tags netem -v ./testing/netem/...`

```text
=== RUN   TestNetemScenarios/steady
    scenario=steady qdisc=[] sent=30 received=30 loss=0.00% p50=6.833µs
=== RUN   TestNetemScenarios/loss-10
    scenario=loss-10 qdisc=[loss 10%] sent=60 received=49 loss=18.33% p50=6.991µs
=== RUN   TestNetemScenarios/delay-30ms
    scenario=delay-30ms qdisc=[delay 30ms 5ms] sent=20 received=20 loss=0.00% p50=60.410628ms
=== RUN   TestNetemScenarios/correlated-loss
    scenario=correlated-loss qdisc=[loss 20% 50%] sent=60 received=58 loss=3.33% p50=6.318µs
=== RUN   TestNetemScenarios/rate-2mbit
    scenario=rate-2mbit qdisc=[rate 2mbit] sent=160 received=160 loss=0.00% p50=10.050236ms
--- PASS: TestNetemScenarios (4.48s)
    --- PASS: TestNetemScenarios/steady (0.00s)
    --- PASS: TestNetemScenarios/loss-10 (1.33s)
    --- PASS: TestNetemScenarios/delay-30ms (1.21s)
    --- PASS: TestNetemScenarios/correlated-loss (0.25s)
    --- PASS: TestNetemScenarios/rate-2mbit (1.61s)
PASS
ok  	github.com/takomitkm/PhlogoGnosis/testing/netem	4.487s
```

- 结论：五个场景均在真实 `tc netem` 内核 qdisc 下通过；`loss-10` 观测 18.33%（>2%，会被 `online_game` 约束排除）。
- 102（Debian 13）无 `tc`、无 sudo 密码：本地运行按设计 skip（`euid=1000` + `tc` 缺失），记 `ENV-BLOCKED`（见 `env.md`）。
- 默认 `go test ./...` 不编译本包；CI `Go verify` 不包含本 workflow，不阻塞普通 PR。
