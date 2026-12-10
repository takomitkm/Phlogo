# Lifecycle and Consistency

## Generation model

- `domain.CatalogSnapshot.Generation` is the authoritative catalog version.
- Every node carries the generation of the snapshot that produced it.
- `domain.OptimizationTarget.Generation` binds a target to a snapshot.
- `engine.SelectionDecision.CatalogGeneration` binds a decision to a generation.
- `selection.Validate` rejects a decision whose generation differs or whose node
  is not in the target/snapshot.

## Change handling

`domain.DiffCatalog` detects added/removed/changed nodes by identity and
connection attributes. A rename is not a change; a credential-key or attribute
change is.

## Old results

Old measurement records include their generation. Scoring/selection consumers
must not mix records from a different generation for the same target; the current
scheduler rejects jobs whose node generation differs from the submitted
snapshot.

## Node removal/reappearance

A node ID is derived from identity. If the same identity reappears in a later
generation, its ID is stable while its `Generation`/`LastSeen` change. If the
identity material changes, it is a different node and old history must not be
silently attached.

## Known limits

- The store does not currently enforce generation filtering on read; callers
  must compare `RunRecord.Generation` with the active snapshot.
- There is no background reaper for expired snapshots; `Snapshot.Expired` is the
  check exposed to callers.
