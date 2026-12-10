# Performance and Resource Budget

> 状态：当前实现（含实测数据）
> 证据基准：working tree 2026-12-11

## Design targets

PhlogoGnosis targets low-resource, embedded use: idle CPU near zero when probing is
suspended, bounded active CPU/memory, bounded probe traffic, and no background
work that the host did not ask for.

## Default budgets

| Resource | Default | Where |
|---|---|---|
| Global job concurrency | 8 | `config.Default().Scheduler.GlobalLimit` |
| Per-path concurrency | 2 | `PerPathLimit` |
| Per-node concurrency | 2 | `PerNodeLimit` |
| Heavy (throughput) concurrency | 1 | `HeavyLimit` |
| Default job timeout | 5 s | `DefaultTimeoutSeconds` |
| Throughput byte cap | 256 KiB per transfer | `MeasureConfig.MaxBytes` |
| Throughput duration cap | 4000 ms | `MeasureConfig.MaxDurationMS` |
| Active probe budget | 50 MiB/day global, 8 MiB/day per path | `BudgetConfig` |
| Observation freshness | 3 min default, policy may tighten | `DecisionConfig.MaxAge` |
| Idle suspension | 900 s without demand | `Scheduler.IdleTimeoutSeconds` |
| Lazy freshness | 60 s | `Scheduler.FreshForSeconds` |
| Adaptive interval ceiling | 600 s | `Scheduler.MaxIntervalSeconds` |
| History retention | 90 days / 500k runs; aux 90 days / 100k | `StorageConfig` |

Heavy jobs acquire the heavy slot before the global slot, guaranteeing that at
least `GlobalLimit-HeavyLimit` slots remain for latency probes.

## Measured evidence (local WSL, 2026-12-11)

Environment: AMD Ryzen 7 8845HS, 16 logical processors, 20 GiB available,
go1.26.8 linux/amd64.

Benchmark (full `-bench` run, not `-benchtime=1x`; two samples show load variance):

```text
BenchmarkComputeMulti-16    3757549    327.2 ns/op    192 B/op    2 allocs/op
BenchmarkComputeMulti-16    1917795    719.3 ns/op    192 B/op    2 allocs/op   (second run, higher load)
```

Fuzz smoke (`FuzzComputeIdentity`, 3 s): 211,283 executions, PASS.

Test suite: all 18 packages pass in under ~1 s except scheduler and adapter
packages (0.2–0.4 s each); `go test -race ./...` passes in ~1.5 s per package.
These are functional runs, not a load test.

Demo resource behavior: `go run ./cmd/phlogognosis-demo -local` performs 2 paths × N
cycles × 2 repeats of real loopback HTTP requests; the 20-cycle run produced 80
recorded dials and completed in a few seconds. No fixed sleeps are used as
measurements; server-side delays are controlled by the demo server.

## What is not measured yet

- No CPU/heap profile of a long-running embedded process.
- No benchmark of the JSON store at 500k records (whole-file rewrite cost is O(n)).
- No comparison against sing-box/Xray/Mihomo; no comparable environment was
  constructed, and no numbers are fabricated. See
  `docs/implementation/BENCHMARKS.md`.
- No netem-based impairment benchmark in this environment (no root/tc).

## Known cost centres

1. **JSON store**: every save rewrites the document. Acceptable for small local
   history; measure write volume before replacing it.
2. **HTTP probes**: each probe opens a connection with keep-alives disabled by
   design (clean per-probe latency); this costs a handshake per probe.
3. **STUN NAT classification**: several UDP transactions with short timeouts;
   it is a heavier macro and should be scheduled as `light` but low-frequency.
4. **Throughput probes**: bounded by bytes/duration and the heavy slot; never
   saturate the host by design.

## Guidance

- Schedule latency probes frequently (60 s+ baseline) and throughput probes
  rarely; use `Cost: heavy` for the latter.
- Keep `FreshFor` aligned with the decision TTL to avoid duplicate probes.
- Use `SetDemand(false)` when the host is idle; probing resumes on demand.
- Tighten `DecisionConfig.MaxAge` for tests/demos; production defaults are
  deliberately conservative.