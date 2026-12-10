# Connection Lifecycle

> 状态：当前架构
> 证据基准：working tree 2026-12-11

PhlogoGnosis recommends paths. It does not own sockets, terminate connections, migrate
flows or change system routes. The host decides how a recommendation affects new
and existing traffic.

## Semantics that must stay distinct

| Concern | Meaning | Who decides |
|---|---|---|
| New connection selection | Which path a new flow uses | Host applies recommendation |
| Per-flow stickiness | One flow keeps its path | Host |
| Session affinity | Related flows share a path | Host |
| Existing connection interruption | Whether a switch may close live flows | Host policy |
| TCP connection migration | Moving an established TCP connection | Not supported by ordinary TCP; host-specific |
| QUIC connection migration | QUIC path migration | Host/QUIC stack |
| UDP flow switching | Re-binding a UDP flow | Host |
| MPTCP multi-path | Using multiple subflows | Host/kernel; out of scope |

Selecting a new path does **not** imply that existing connections can move without
loss. Core never claims otherwise.

## What this version implements

- A recommendation is bound to a target, workload, generation and validity window
  (`selection.Recommendation`), with `DecisionValidUntil` and
  `ReevaluateWhen`.
- `engine.SelectionFeedback` and `storage.FeedbackRecord` let a host report actual
  apply/switch outcomes and failures.
- `engine.SelectionStatusSource` lets a host report the current selection; the
  reference host records it (`standalone.Host.Selection`).
- The default behavior is advisory: `selection.DecisionEngine` returns a
  recommendation; applying it is a separate, validated step
  (`engine.OptimizationSink` for node-era, `generic.SelectionApplier` for paths).

## What this version does not implement

- No connection termination, migration or route mutation.
- No per-flow/session state machine; the host owns flow identity.
- No TCP/QUIC/UDP migration orchestration; no MPTCP.
- No guarantee that a recommended path is applied; the host may reject it and must
  report the failure.

## Reporting a switch failure

A host should report:

- target ID and selected path ID,
- generation used for the decision,
- whether it applied the selection,
- error text if it failed,
- timestamp.

`adapters/generic.Session.Apply` persists this as a `FeedbackRecord` when a store
is configured. If the host does not implement `SelectionApplier`, `Apply` returns
`engine.ErrCapabilityUnsupported`; it does not pretend to have switched.

## Guidance for hosts

1. Apply recommendations to **new connections** first; treat existing flows
   according to the host's own interruption policy.
2. Fail open: if no valid recommendation exists, keep the host's last known good
   behavior rather than dropping traffic.
3. Report actual selection and failures; silence makes the next decision blind.
4. Use generation and validity windows to reject stale recommendations.