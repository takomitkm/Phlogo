# PhlogoGnosis Architecture

> 状态：当前架构
> 证据基准：working tree 2026-12-11

This directory describes the **current** PhlogoGnosis Core design. Historical
`docs/refactor/` (Rust trim), `docs/golang-port/` (Rust→Go port), `docs/archive/`
(legacy product) and `docs/research/` (upstream research notes) are records, not
current architecture.

## Reading order

1. [PRODUCT-BOUNDARY.md](PRODUCT-BOUNDARY.md) — what PhlogoGnosis is and is not.
2. [DESIGN-PRINCIPLES.md](DESIGN-PRINCIPLES.md) — rules and non-goals.
3. [SYSTEM-ARCHITECTURE.md](SYSTEM-ARCHITECTURE.md) — packages and dependency direction.
4. [PATH-MODEL.md](PATH-MODEL.md) — PathTemplate / PathInstance / Observation.
5. [DOMAIN-MODEL.md](DOMAIN-MODEL.md) — nodes, paths, observations.
6. [IDENTITY-AND-CATALOG.md](IDENTITY-AND-CATALOG.md) — identity and generations.
7. [ENGINE-CONTRACT.md](ENGINE-CONTRACT.md) — host interfaces and capabilities.
8. [HOST-INTEGRATION-API.md](HOST-INTEGRATION-API.md) — embedded flow and future daemon sketch.
9. [MEASUREMENT-ENGINE.md](MEASUREMENT-ENGINE.md) — measurement semantics.
10. [MEASUREMENT-CATALOG.md](MEASUREMENT-CATALOG.md) — matrix catalog.
11. [MACRO-EXECUTION.md](MACRO-EXECUTION.md) — macro details and limits.
12. [DECISION-ENGINE.md](DECISION-ENGINE.md) — constraints, ranking, hysteresis.
13. [SCORING-AND-SELECTION.md](SCORING-AND-SELECTION.md) — `ewma-v1`, summaries, legacy selector.
14. [CONNECTION-LIFECYCLE.md](CONNECTION-LIFECYCLE.md) — new vs existing connections.
15. [SCHEDULER.md](SCHEDULER.md) — budgets, periodic/lazy/idle.
16. [STORAGE.md](STORAGE.md) — local records and retention.
17. [SECURITY.md](SECURITY.md) — target guard, privacy, IPC posture.
18. [PERFORMANCE.md](PERFORMANCE.md) — budgets and measured evidence.
19. [DEPENDENCY-BOUNDARIES.md](DEPENDENCY-BOUNDARIES.md) — import rules and external deps.
20. [LICENSING.md](LICENSING.md) — AGPL and third-party notes.
21. [REFERENCE-RESEARCH.md](REFERENCE-RESEARCH.md) — upstream evidence levels.
22. [LIFECYCLE-AND-CONSISTENCY.md](LIFECYCLE-AND-CONSISTENCY.md) — generation and lifecycle.
23. [MEASUREMENT-ARCHITECTURE.md](MEASUREMENT-ARCHITECTURE.md) — short entry page pointing to the authoritative measurement docs.
24. [IMPLEMENTATION-REPORT.md](IMPLEMENTATION-REPORT.md) — pointer to the authoritative implementation report.

## Current package map

| Package | Role |
|---|---|
| `domain/` | Node + path + observation model, identity, generations |
| `engine/` | Host contract (node-era and path-era optional interfaces) |
| `measurement/` | Matrix/Macro registry, executor, states, budgets |
| `measurement/netmacro/` | HTTP/speed/UDP/STUN/GeoIP/IP-stack macros |
| `measurement/scriptmacro/` | Restricted arithmetic DSL |
| `measurement/defaults/` | Default matrix catalog |
| `scheduler/` | Jobs, heavy/light budgets, periodic/adaptive/lazy/idle |
| `storage/` | Local JSON runs, paths, recommendations, feedback |
| `scoring/` | `ewma-v1` + metric summaries + multi-metric scoring |
| `selection/` | Workload policies, decision engine, legacy selector |
| `security/` | Probe target validation / SSRF guard |
| `config/` | JSON runtime configuration |
| `observability/` | JSON logging + redaction |
| `adapters/generic/` | Host-neutral adapter + session |
| `adapters/mihomo/` | Mihomo/Clash-API selection agent |
| `adapters/xray/` | Xray balancer selection agent |
| `adapters/standalone/` | Reference direct-path host |
| `cmd/phlogognosis-demo/` | Runnable direct-path demo |
| `cmd/phlogo-e2e/` | Real-proxy validation harness |
| `cmd/phlogognosis-agent/` | Production selection agent (Mihomo/sing-box/Xray) |

No Mihomo, Xray, sing-box, MiaoSpeed client or WebSocket protocol is part of Core.
Tests may contain fakes; they are not production adapters.