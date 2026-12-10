# Product Boundary

> 状态：当前架构
> 证据基准：working tree 2026-12-11（HEAD `b046512` + 未提交改造）

PhlogoGnosis is an **engine-independent network path measurement and optimization
backend**. It answers "which path should be used for this workload and target,
and why" and never carries user traffic itself.

## What PhlogoGnosis does

- Owns the domain model: paths, hops, targets, workloads, observations and
  decisions (`domain/path.go`, `domain/observation.go`).
- Executes real measurements over caller-provided path dialers
  (`measurement/netmacro`), with explicit failure and unsupported states.
- Persists history, recommendations and host feedback locally
  (`storage/store.go`, `storage/records.go`).
- Produces explainable recommendations: an ordered set with weights, exclusion
  reasons, missing metrics, freshness, confidence, policy ID, validity window and
  re-evaluation conditions (`selection/decision.go`).
- Exposes a small host contract; adapters map host objects onto it
  (`engine/contract.go`, `adapters/`).

## What PhlogoGnosis does not do

- **No data plane.** It does not forward, encrypt, tunnel or terminate user
  traffic. It does not implement proxy protocols.
- **No routing changes by default.** It outputs a recommendation. The host decides
  whether and how to apply it (`selection/decision.go`, `engine.OptimizationSink`).
- **No existing-connection migration.** Selecting a path for new connections says
  nothing about existing TCP/QUIC/UDP flows. See `CONNECTION-LIFECYCLE.md`.
- **Host adapters live outside Core.** Production selection agents exist for
  Mihomo, sing-box and Xray under `adapters/`; Core does not import engine code
  and no proxy engine is linked into the library.
- **No shared daemon required.** The supported integration is an embedded library
  plus the production agent; the agents expose a loopback control API. A shared
  daemon/UDS is deferred (see `docs/implementation/ROADMAP.md`).
- **No ML / reinforcement-learning selection, no fixed universal weight formula,
  no Pareto selection in v1.** Policies are explicit hard constraints plus
  lexicographic rank keys.
- **No cross-user aggregation.** Storage is local and per embedding application.

## Recommendation semantics

A recommendation is a **set + weights + reasons**, not a single opaque best path:

- Hard constraints exclude ineligible paths with explicit `excluded_by` reasons.
- Confidence gates route cold or low-confidence data into a bounded exploration
  set; unmeasured is not healthy.
- Ranking is lexicographic by workload policy, not a weighted sum of everything.
- Relative hysteresis, minimum dwell, cooldown and confirmations prevent
  oscillation; failure degradation and a stricter recovery threshold prevent
  flapping.
- `ewma-v1` remains a long-term node profile and is not a real-time ranking key.

## Measurement scope honesty

A node's connect latency is not a path's end-to-end latency. Every observation
carries `Provenance.Scope` (`node_connectivity`, `node_entry`, `node_exit`,
`path_end_to_end`, `application`) and an `Observer` (`local` or `remote:<id>`).
End-to-end observations must name a path ID. Adapters that cannot offer a real
path probe must say so; they must not relabel node latency as end-to-end.

## Evidence levels

External comparisons must carry an evidence level (`Released`, `Merged`,
`Open PR`, `Discussion-Issue`, `Research-Standard`, `Marketing Claim`,
`Unverified`). Open PRs and discussions are design references, never shipped
capabilities. See `REFERENCE-RESEARCH.md`.