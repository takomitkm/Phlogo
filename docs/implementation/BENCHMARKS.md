# Benchmarks

> 状态：当前实现
> 证据基准：working tree 2026-12-11（HEAD b046512ecf2eee5ce5609d7169ca9f2dc8c6627a）

This document records the benchmarks that actually exist and the raw output of
running them on the working tree. It deliberately does not contain numbers for
sing-box, Xray or Mihomo.

## 1. Environment (verified)

| Item | Value | Source |
|---|---|---|
| OS / kernel | `Linux tkmnopc 6.18.58.1-microsoft-standard-WSL2 #1 SMP PREEMPT_DYNAMIC ... x86_64 GNU/Linux` | `uname -a` in WSL2 Ubuntu |
| Go | `go1.26.8 linux/amd64` | `go version` / benchmark header |
| CPU | `AMD Ryzen 7 8845HS w/ Radeon 780M Graphics` | benchmark header (`cpu:`) |
| Logical CPUs | 16 | `nproc`; benchmark suffix `-16` |
| Module | `github.com/takomitkm/PhlogoGnosis` | `go.mod` |
| Direct dependency | `github.com/google/uuid v1.6.0` | `go.mod` |

## 2. Benchmark inventory

Only one benchmark exists in the repository (`grep '^func Benchmark'`):

- `scoring/bench_test.go` `BenchmarkComputeMulti` — pure multi-metric scoring
  computation in `scoring.ComputeMulti`; no network, no I/O, no scheduler.

There is no end-to-end measurement benchmark (probe scheduling + sockets +
storage) in the working tree. Do not read the number below as a path-selection
or proxy-throughput benchmark.

## 3. Raw benchmark output

Command (from Windows Git Bash, as executed):

```bash
wsl.exe -d Ubuntu -e bash -lc 'cd /mnt/s/apps/llm/agentwork/PhlogoGnosis && go test -run "^$" -bench . -benchmem ./...'
```

Raw output:

```text
PASS
ok  	github.com/takomitkm/PhlogoGnosis/adapters/generic	0.010s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/adapters/standalone	0.011s
?   	github.com/takomitkm/PhlogoGnosis/cmd/phlogognosis-demo	[no test files]
PASS
ok  	github.com/takomitkm/PhlogoGnosis/config	0.007s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/domain	0.008s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/engine	0.007s
?   	github.com/takomitkm/PhlogoGnosis/examples/integrations	[no test files]
PASS
ok  	github.com/takomitkm/PhlogoGnosis/measurement	0.007s
?   	github.com/takomitkm/PhlogoGnosis/measurement/defaults	[no test files]
PASS
ok  	github.com/takomitkm/PhlogoGnosis/measurement/netmacro	0.010s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/measurement/scriptmacro	0.008s
?   	github.com/takomitkm/PhlogoGnosis/observability	[no test files]
PASS
ok  	github.com/takomitkm/PhlogoGnosis/observability/redact	0.008s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/scheduler	0.007s
goos: linux
goarch: amd64
pkg: github.com/takomitkm/PhlogoGnosis/scoring
cpu: AMD Ryzen 7 8845HS w/ Radeon 780M Graphics
BenchmarkComputeMulti-16    	 1917795	       719.3 ns/op	     192 B/op	       2 allocs/op
PASS
ok  	github.com/takomitkm/PhlogoGnosis/scoring	2.023s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/security	0.014s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/selection	0.014s
PASS
ok  	github.com/takomitkm/PhlogoGnosis/storage	0.016s
```

Interpretation:

- `BenchmarkComputeMulti-16` is a single sample from one run: about **719.3
  ns/op**, **192 B/op**, **2 allocs/op**, with 1,917,795 iterations.
- The suffix `-16` is GOMAXPROCS (16 logical CPUs). The benchmark itself is a
  pure function call; parallelism is not the subject of the benchmark.
- Benchmark numbers vary with machine load. Treat this as a reproducible command
  and an observed sample, not a stable SLA. Re-run on the target machine before
  comparing.
- Single-sample variance: another record in this working tree
  (`docs/implementation/IMPLEMENTATION-REPORT.md`) may contain a different
  single-run sample. Neither number is a stable baseline; only a same-command,
  same-machine rerun is comparable.

## 4. `go test ./...` package count and status

Command and actual output (WSL2, `-count=1` to avoid the build cache):

```bash
go test -count=1 ./...
```

```text
ok  	github.com/takomitkm/PhlogoGnosis/adapters/generic	0.296s
ok  	github.com/takomitkm/PhlogoGnosis/adapters/standalone	0.458s
?   	github.com/takomitkm/PhlogoGnosis/cmd/phlogognosis-demo	[no test files]
ok  	github.com/takomitkm/PhlogoGnosis/config	0.010s
ok  	github.com/takomitkm/PhlogoGnosis/domain	0.012s
ok  	github.com/takomitkm/PhlogoGnosis/engine	0.011s
?   	github.com/takomitkm/PhlogoGnosis/examples/integrations	[no test files]
ok  	github.com/takomitkm/PhlogoGnosis/measurement	0.334s
?   	github.com/takomitkm/PhlogoGnosis/measurement/defaults	[no test files]
ok  	github.com/takomitkm/PhlogoGnosis/measurement/netmacro	0.561s
ok  	github.com/takomitkm/PhlogoGnosis/measurement/scriptmacro	0.012s
?   	github.com/takomitkm/PhlogoGnosis/observability	[no test files]
ok  	github.com/takomitkm/PhlogoGnosis/observability/redact	0.015s
ok  	github.com/takomitkm/PhlogoGnosis/scheduler	0.434s
ok  	github.com/takomitkm/PhlogoGnosis/scoring	0.011s
ok  	github.com/takomitkm/PhlogoGnosis/security	0.196s
ok  	github.com/takomitkm/PhlogoGnosis/selection	0.014s
ok  	github.com/takomitkm/PhlogoGnosis/storage	0.015s
```

Summary: **18 packages**, **14 `ok`**, **4 `[no test files]`**
(`cmd/phlogognosis-demo`, `examples/integrations`, `measurement/defaults`,
`observability`). No failures.

Race run:

```bash
go test -race -count=1 ./...
```

Actual output: every test-bearing package `ok` (timings 1.031s–1.595s); no
`DATA RACE` and no failure. The four packages above still report
`[no test files]`.

Static checks executed on the same working tree:

```bash
gofmt -l .     # no output
go vet ./...   # success, no output
```

## 5. Comparison with sing-box / Xray / Mihomo

**Not performed.** There is no comparable environment in this working tree and
no fabricated numbers are provided. The following would be required for a fair
comparison:

1. **Same data-plane scope.** PhlogoGnosis Core in this repository does not forward
   user traffic; it measures and recommends paths. sing-box/Xray/Mihomo include
   full proxy runtimes. A fair comparison must separate Core measurement/scheduling
   overhead from proxy forwarding, or compare equivalent end-to-end workloads.
2. **Same host and build.** Same physical machine, OS (native Linux or the same
   WSL2 configuration), CPU governor, Go/tool versions, build flags and
   concurrency settings. Version and commit of every tool recorded.
3. **Same network vantage point and targets.** Same upstream servers, same
   baseline RTT/loss, same time window, same IPv4/IPv6 reachability. Internet
   measurements must include the baseline and be repeated.
4. **Same measurement contract.** Same matrices (p50/p95 RTT, jitter, loss, TTFB,
   download/upload throughput), repeat counts, probe sizes, timeouts, concurrency
   limits and byte budgets.
5. **Same metric definitions.** CPU time, peak RSS, bytes on the wire, probe
   scheduling overhead, recommendation latency (p50/p95/p99), decision validity
   and switch latency. For proxy throughput, the payload and protocol must match.
6. **Statistical method.** Warm-up, fixed repetition count, report distribution
   (not a single best run), confidence intervals or at least min/median/max, and
   a documented outlier policy.
7. **Reproducible harness.** A checked-in script that starts each tool with a
   recorded config, drives the same workload, and writes raw output. Until such a
   harness exists, any cross-project number would be unverifiable.

The only number this repository currently provides is the pure
`BenchmarkComputeMulti` sample in §3, which is not comparable to a proxy
forwarding benchmark.