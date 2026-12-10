# System Architecture

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Responsibilities

PhlogoGnosis Core owns:

- the engine-independent domain model: nodes, paths, targets, workloads,
  observations (`domain/`);
- the host contract (`engine/`);
- Matrix/Macro measurement execution with real bytes and explicit states
  (`measurement/`);
- scheduling with heavy/light budgets, periodic/adaptive/lazy/idle behavior
  (`scheduler/`);
- local history, path metadata, recommendations and feedback (`storage/`);
- the frozen `ewma-v1` node profile and metric summaries (`scoring/`);
- the path decision pipeline (`selection/`);
- target guard, budgets, redaction and configuration (`security/`, `config/`,
  `observability/`).

Core does **not** implement proxy engines, proxy configuration parsing,
credentials, WebSocket measurement protocols, or production host adapters.

## Packages

| Package | Responsibility | Key files |
|---|---|---|
| `domain` | Node + path + observation model | `node.go`, `path.go`, `observation.go`, `workload.go` |
| `engine` | Host contract | `contract.go` |
| `measurement` | Matrix/Macro registry, executor, state classification, byte budget | `registry.go`, `executor.go`, `budget.go` |
| `measurement/netmacro` | HTTP/speed/UDP/STUN/GeoIP/IP-stack macros | `netmacro.go`, `stun.go` |
| `measurement/scriptmacro` | Restricted arithmetic DSL | `runner.go` |
| `measurement/defaults` | Default matrix catalog | `registry.go` |
| `scheduler` | Jobs, budgets, periodic/adaptive/lazy/idle | `scheduler.go`, `periodic.go` |
| `storage` | Local JSON persistence | `store.go`, `records.go` |
| `scoring` | `ewma-v1` + percentile/jitter/loss summaries | `engine.go`, `summary.go`, `multi.go` |
| `selection` | Legacy selector + workload policy + decision engine | `selection.go`, `policy.go`, `decision.go` |
| `security` | Target validation / SSRF guard | `guard.go` |
| `config` | JSON configuration | `config.go` |
| `observability` | slog JSON + redaction | `observability.go`, `redact/` |
| `adapters/generic` | Host-neutral adapter + session | `generic.go`, `session.go` |
| `adapters/standalone` | Reference direct-path host | `host.go` |
| `adapters/mihomo` | Production Mihomo/Clash-API selection agent | `client.go`, `host.go`, `agent.go` |
| `cmd/phlogognosis-demo` | Runnable demo | `main.go` |
| `cmd/phlogo-e2e` | Real-proxy validation harness | `main.go`, `mihomo.go`, `config.go` |
| `cmd/phlogognosis-agent` | Production selection agent | `main.go` |

## Dependency direction

```text
cmd/phlogognosis-demo ──► adapters/standalone ──► adapters/generic ──► engine ──► domain
       │                    │                      │
       ├──► selection ──────┼──────────────────────┘
       ├──► measurement ────┤
       ├──► storage         │
       └──► config          ▼
                     measurement / scheduler / storage / selection / security

cmd/phlogo-e2e ──► adapters/generic, measurement, selection, security

scheduler ──► measurement, storage, engine, security
selection ──► scoring, domain, engine
measurement ──► domain, security
storage ──► domain
config ──► security
```

`domain` imports no PhlogoGnosis package. Core packages never import `adapters/`; the
adapters import Core. `cmd/` composes everything.

## Runtime loop (path-centric)

1. A host adapter publishes `domain.PathInstance` values with one generation and
   honest per-path capabilities.
2. The scheduler or adapter selects a path explicitly and builds an
   address-aware dial function for that path.
3. Measurement executes matrices through that dialer; each result carries a
   four-state value and `domain.Provenance`.
4. Results are persisted and ingested as observations keyed by path ID.
5. The decision engine filters by hard constraints, gates by confidence, ranks
   lexicographically for the workload, then applies hysteresis/dwell/cooldown and
   failure/recovery state.
6. Core returns a recommendation (set + weights + reasons + validity). The host
   decides whether to apply it; feedback is persisted.
7. A generation change, path removal or network change invalidates old paths,
   jobs and decisions; old observations are bounded by age.

## Measurement data flow

`host path dialer → macro → MatrixResult{state,value,provenance} → executor →
storage.RunRecord / observation series → decision engine → Recommendation`

The default matrix catalog is in `measurement/defaults/registry.go`; the decision
metric names it maps onto are in `adapters/generic/session.go`
(`DecisionMetric`) and `selection/decision.go` (constants).

## Non-goals (this version)

No proxy config parser in Core, no old admin API, no PostgreSQL/Redis/message
queue, no MiaoSpeed client, no shared daemon, no multi-hop orchestration. The
Mihomo/sing-box/Xray production adapters live under `adapters/` and are external
to Core. See `PRODUCT-BOUNDARY.md` and `docs/implementation/ROADMAP.md`.