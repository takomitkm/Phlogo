# Phlogo Architecture

This directory describes the **current** Phlogo Core design. The historical
`docs/refactor/` (Rust trim) and `docs/golang-port/` (Rust→Go language port) are
historical records, not current architecture.

## Reading order

1. [DESIGN-PRINCIPLES.md](DESIGN-PRINCIPLES.md) — boundaries and non-goals.
2. [SYSTEM-ARCHITECTURE.md](SYSTEM-ARCHITECTURE.md) — layers and dependency direction.
3. [ENGINE-CONTRACT.md](ENGINE-CONTRACT.md) — the only adapter contract.
4. [DOMAIN-MODEL.md](DOMAIN-MODEL.md) / [IDENTITY-AND-CATALOG.md](IDENTITY-AND-CATALOG.md).
5. [MEASUREMENT-ARCHITECTURE.md](MEASUREMENT-ARCHITECTURE.md) / [MEASUREMENT-CATALOG.md](MEASUREMENT-CATALOG.md) / [MACRO-EXECUTION.md](MACRO-EXECUTION.md).
6. [SCHEDULER.md](SCHEDULER.md) / [STORAGE.md](STORAGE.md) / [SCORING-AND-SELECTION.md](SCORING-AND-SELECTION.md).
7. [LIFECYCLE-AND-CONSISTENCY.md](LIFECYCLE-AND-CONSISTENCY.md) / [DEPENDENCY-BOUNDARIES.md](DEPENDENCY-BOUNDARIES.md).
8. [REFERENCE-RESEARCH.md](REFERENCE-RESEARCH.md) / [LICENSING.md](LICENSING.md) / [IMPLEMENTATION-REPORT.md](IMPLEMENTATION-REPORT.md).

## Current package map

| Package | Role |
|---|---|
| `domain/` | Phlogo-owned node identity, catalog snapshot, targets, lifecycle |
| `engine/` | Engine Contract (small optional interfaces, no engine implementation) |
| `measurement/` | Matrix/Macro registry, executor, matrix catalog, macro implementations |
| `scheduler/` | Jobs, concurrency budgets, retry, cancellation, progress |
| `storage/` | Local JSON measurement history and retention |
| `scoring/` | `ewma-v1` baseline + multi-metric explainable scoring |
| `selection/` | Hard filters, soft score, hysteresis, cooldown, stale-decision guard |
| `config/` | Core runtime configuration |
| `observability/` | JSON logging + secret/DSN URL redaction |

No Mihomo, Xray, sing-box, MiaoSpeed client, or WebSocket protocol is part of
Core. Fake engines exist only in tests.
