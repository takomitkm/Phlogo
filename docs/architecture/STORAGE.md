# Storage

`storage.Store` is a lightweight local history store.

## Format

- One JSON document (`runs` array) at `storage.path`.
- Atomic write: temp file in the same directory, `fsync`, rename.
- `Open` loads existing data; a missing file starts empty.
- No PostgreSQL, Redis, message queue, or external service.

## API

- `Save(RunRecord)` / `SaveMany([]RunRecord)`
- `History(nodeID, since)` — newest first
- `All()`
- `Prune(before)` / configured `maxAge` / `maxN`

`RunRecord`: task ID, node ID, matrix ID, generation, value/error, timestamp,
optional metadata.

## Trade-offs

- Simple and dependency-free, suitable for a local single-process core.
- Whole-file rewrite on every save is O(history); for very large history the
  store should be replaced by an embedded KV/SQLite implementation. This is a
  documented limitation, not a claim of infinite scale.
- Not a distributed store; multi-process writers are not coordinated.
