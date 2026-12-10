# Storage

> 状态：当前架构
> 证据基准：working tree 2026-12-11

`storage.Store` is a lightweight, dependency-free local store.

## Format

- One JSON document at `storage.path`, written with a temp file in the same
  directory, `fsync`, then atomic rename (`store.go` `persistLocked`).
- Existing `{"runs":[...]}` files load unchanged. New collections
  (`paths`, `recommendations`, `feedback`) are additive and omitted when empty.
- No PostgreSQL, Redis, message queue or external service. No background writer.

## Records

| Type | Purpose | Key fields |
|---|---|---|
| `RunRecord` | One matrix result | task/node/path IDs, path revision, matrix, generation, value/error, state, confidence, valid-until, timestamp, provenance, metadata |
| `PathRecord` | Persisted path metadata | `domain.PathInstance`, first/last seen |
| `RecommendationRecord` | Decision history | target, workload, policy, selected/ranked path IDs, generation, decided/valid-until, details |
| `FeedbackRecord` | Host apply/switch feedback | target, path, applied, error, generation, source, timestamp |

An empty `RunRecord.State` means a legacy record written before the four-state
model; it must not be interpreted as `zero`.

## API

- Runs: `Save`, `SaveMany`, `History(nodeID, since)`, `All`, `Prune(before)`,
  `Trend(pathID, matrixID, since, until)`.
- Paths: `UpsertPath`, `Paths`, `Path(id)`; upsert preserves `FirstSeen`.
- Recommendations: `SaveRecommendation`, `Recommendations(targetID, limit)`.
- Feedback: `SaveFeedback`, `Feedback(targetID, limit)`.
- `Counts()` returns record counts per collection.

All reads return copies; writes are serialized by a mutex. The store is a
single-process writer; multi-process coordination is not provided.

## Retention

- Run records: `maxAge` / `maxN` from `Open` (default config: 90 days / 500k).
- Auxiliary records: `WithAuxRetention(maxAge, maxRecords)` (default config:
  90 days / 100k).
- Zero disables pruning. The defaults are conservative; the store never deletes a
  user database on its own beyond the configured retention.

## Restart and migration

`Open` reloads the document and preserves all collections. New fields decode to
zero values in old binaries that ignore unknown JSON keys; no destructive
migration step is required. See `docs/implementation/MIGRATION.md`.

## Trade-offs

- Whole-file rewrite per save is O(history). This is an explicit small-scale
  trade-off. If history size or write rate outgrows it, the replacement must be
  justified by measured write volume, disk usage and read latency before changing
  storage (`docs/implementation/ROADMAP.md`).
- Not a distributed store; no cross-user aggregation.