# Lifecycle and Consistency

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Generation model

- `domain.CatalogSnapshot.Generation` is the authoritative node catalog version;
  every node carries the generation that produced it.
- `domain.PathSnapshot.Generation` is the authoritative path catalog version;
  every `PathInstance.Generation` must equal it.
- `domain.OptimizationTarget.Generation` binds a node target to a snapshot.
- `engine.SelectionDecision.CatalogGeneration` binds a node decision; path
  recommendations carry `Recommendation.Generation`.
- `scheduler.SubmitPath` requires the job generation to match both the snapshot and
  the path; the executor re-checks the path at run time.
- `selection.Selector.Validate` rejects a stale node decision; the path decision
  engine rejects a candidate whose path generation differs from the target
  generation.

## Change handling

`domain.DiffCatalog` detects node added/removed/changed by identity and connection
attributes. `domain.DiffPaths` detects path added/removed/changed by path ID,
revision, generation and validation state. A rename is not a change; a structural
path change produces a new path ID and a new revision.

## Path validity lifecycle

```text
unknown ──(probe/host validates)──► valid ──(structure/network/reference lost)──► invalid
   ▲                                  │
   └──────────(new path)──────────────┴──(age/expiry)──► expired
```

- `ValidSince`, `LastValidatedAt`, `Validation` and `InvalidationReason` are
  explicit fields.
- `InvalidationReason` is separate from quality: `probe_failed` or
  `network_changed` invalidates a path; high latency does not.
- Removed paths are persisted as invalid by `generic.Session.Refresh`
  (`InvalidationPathRemoved`) so old results are not silently reattached.

## Old results

Measurement records carry generation, path ID and path revision. Consumers must
not mix records from a different revision/generation for the same decision.
Observation age is bounded by `DecisionConfig.MaxAge` and the policy `MaxAge`
(tighter wins).

## Node removal/reappearance

A node ID is derived from identity. If the same identity reappears later, its ID is
stable while generation/timestamps change. If identity material changes, it is a
different node and old history must not be silently attached. The same rule holds
for paths: same structure → same path ID; changed structure → new ID.

## Known limits

- The store does not enforce generation filtering on read; callers compare
  `RunRecord.Generation`/`PathRevision` with the active snapshot.
- There is no background reaper for expired snapshots; `Expired(now)` is the
  check exposed to callers.
- Network-change and path-change feeds are optional host interfaces
  (`engine.NetworkChangeSource`, `engine.PathChangeSource`); without them, the host
  must invalidate paths explicitly or rely on observation age.