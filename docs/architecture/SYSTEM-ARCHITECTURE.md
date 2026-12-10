# System Architecture

## Responsibilities

Phlogo Core owns:

- the engine-independent domain model and node identity;
- the Engine Contract that future adapters implement;
- Matrix/Macro measurement definition and execution;
- scheduling, timeouts, retries, cancellation and progress;
- local measurement history;
- multi-metric scoring and final path selection;
- configuration and lifecycle/generation consistency.

Phlogo Core does **not** implement proxy engines, proxy configuration parsing,
credentials, WebSocket measurement protocols, or production adapters.

## Dependency direction

```text
adapter (Mihomo/Xray/sing-box/other, future, outside Core)
    │ implements
    ▼
engine/  (small optional interfaces)
    ▲
    │ domain types
domain/ ◄── measurement/ ◄── scheduler/
    ▲            ▲
    │            └── storage/ (history)
    └── scoring/ ◄── selection/
```

`engine` may reference `domain`; `domain` references no other Phlogo package.
`measurement` references `domain` and `engine`; `scheduler` composes
`measurement`, `storage` and `engine`; `selection` composes `scoring` and
`domain`. Core never imports an adapter package.

## Runtime loop (conceptual)

1. An adapter publishes a `domain.CatalogSnapshot` (generation, nodes).
2. The scheduler receives jobs for nodes/matrices of that snapshot.
3. Measurement macros obtain connections only through the adapter dialers and
   produce Matrix results.
4. Results are persisted locally and fed to scoring.
5. Selection chooses a target node, binds the decision to the snapshot
   generation, and only then may submit it through `engine.OptimizationSink`.
6. A new snapshot generation invalidates old jobs/results/decisions.

## Non-goals (this phase)

No Mihomo/Xray/sing-box adapter, no proxy config parser, no old admin API,
no PostgreSQL/Redis/message queue, no compatibility layer for the legacy
MiaoSpeed client.
