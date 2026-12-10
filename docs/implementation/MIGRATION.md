# Migration Guide

> 状态：当前实现
> 证据基准：working tree 2026-12-11（HEAD b046512ecf2eee5ce5609d7169ca9f2dc8c6627a）

This document covers the additive path/decision layer relative to the
node-era Core: storage compatibility, API compatibility, retention changes,
rollback behavior and verification. It does not describe a database migration;
PhlogoGnosis Core has no external database.

## 1. Storage compatibility

### 1.1 Existing files load unchanged

`storage.Open` decodes the single JSON document into `storeData`
(`storage/store.go`). An existing file of the form

```json
{"runs":[{"node_id":"n1","matrix_id":"m","value":1,"timestamp":"2026-01-01T00:00:00Z"}]}
```

still loads. This exact shape is asserted by
`TestStoreLoadsLegacyRunsOnlyFile` in `storage/store_test.go`: one run is read
and `Paths()` is empty.

### 1.2 New keys are additive

`storeData` now has four collections:

| JSON key | Go type | Status |
|---|---|---|
| `runs` | `[]RunRecord` | Existing; unchanged key name |
| `paths` | `[]PathRecord` | Additive; `omitempty` |
| `recommendations` | `[]RecommendationRecord` | Additive; `omitempty` |
| `feedback` | `[]FeedbackRecord` | Additive; `omitempty` |

Empty auxiliary collections are omitted when the store is written, so a legacy
file is rewritten as `{"runs":[...]}` until new records exist. No renaming or
re-keying of `runs` occurs.

### 1.3 `RunRecord` field compatibility

Legacy field names are kept exactly: `id`, `task_id`, `node_id`, `matrix_id`,
`generation`, `value`, `error`, `timestamp`, `metadata`. New optional fields are
added with `omitempty`: `path_id`, `path_revision`, `state`, `confidence`,
`valid_until`, `provenance`.

Two behavioral extensions are intentional:

- `Save` now accepts a record with `PathID` set and `NodeID` empty; the old
  validation required a non-empty `NodeID`. Existing node-only calls keep
  working.
- `State` records the four-state measurement result. A writer that predates the
  four-state model leaves `state` absent.

### 1.4 Empty `state` means legacy, not zero

An empty `RunRecord.State` means "this record was written before the four-state
model" — it does **not** mean `zero`. Consumers must treat it as unrecorded /
unknown. `MetricZero` is a successful measurement whose value is exactly `0` and
is always written explicitly by the current executor/session path. Do not map
empty state to `domain.MetricZero` or to a numeric zero in trend calculations.

## 2. Node-era API remains

The path API is additive. The following node-era surfaces are unchanged and
still tested:

- `domain.Node`, `domain.NewNode`, `domain.ComputeIdentity`,
  `domain.CatalogSnapshot`, `domain.DiffCatalog` (`domain/node.go`,
  `domain/catalog.go`, `domain/state.go`; tests in `domain/domain_test.go`).
- `selection.Selector` and its decision semantics (`selection/selection.go`,
  `selection/selection_test.go`). `selection.DecisionEngine` is a separate path
  engine; it does not replace or mutate the legacy selector.
- `engine.StreamDialer`, `engine.PacketDialer`, `engine.NetworkStreamDialer`,
  `engine.CatalogSource`, `engine.OptimizationSink` and the node-era
  `SelectionDecision`. Path-era interfaces are added beside them.

Callers that only use nodes do not need to construct paths, policies or a
decision engine. Callers that adopt paths should use `domain.PathInstance` and
the path-era interfaces; mixing a node-level dialer into a path measurement is
explicitly rejected by the contract design (`engine/contract.go` comments).

## 3. Data retention changes

Configuration defaults changed in `config/config.go` `Default()`:

| Setting | Previous default | Current default |
|---|---|---|
| `storage.max_age_minutes` | `14 * 24 * 60` (14 days) | `90 * 24 * 60` (90 days) |
| `storage.max_records` | `100000` | `500000` |
| `storage.aux_max_age_minutes` | — (did not exist) | `90 * 24 * 60` (90 days) |
| `storage.aux_max_records` | — (did not exist) | `100000` |
| `scheduler.global_limit` | `16` | `8` |
| `scheduler.per_path_limit` | — (did not exist) | `2` |
| `scheduler.heavy_limit` | — (did not exist) | `1` |

Rules:

- **Zero disables pruning.** `max_age_minutes: 0` disables run age pruning;
  `max_records: 0` disables run count pruning; `aux_max_age_minutes: 0` and
  `aux_max_records: 0` disable auxiliary pruning. This is the conservative
  escape hatch.
- **No automatic deletion of user databases.** The store never deletes the JSON
  file. It only removes individual records inside the document it manages when a
  configured retention limit is positive, during the next save.
- **Existing explicit configs win.** `config.Load` starts from `Default()` and
  then unmarshals the file, so an existing file that explicitly sets
  `max_age_minutes` (for example `examples/config/local-demo.json` sets `1440`)
  keeps that value. Missing new keys inherit the new defaults.
- **Auxiliary retention** applies to path metadata, recommendation records and
  feedback records via `Store.WithAuxRetention`; it is not applied to `runs`.

If a deployment used the old 14-day default implicitly (no explicit value), its
retention window becomes 90 days after upgrading. This is a longer retention
window, not a deletion event. Set `max_age_minutes` explicitly to keep the old
behavior.

## 4. Rollback

### 4.1 Read compatibility (source-level conclusion)

Old code at `HEAD` (`f183754`) decoded the document with
`json.Unmarshal(raw, &s.data)` into `storeData` containing only
`Runs []RunRecord json:"runs"`. Go's `encoding/json` ignores unknown object keys
by default, so an old binary can read a new file: `paths`, `recommendations` and
`feedback` are ignored, and unknown new `RunRecord` fields are ignored.

This is a **source-level conclusion** from reading `storage/store.go` at `HEAD`
and Go's documented `encoding/json` behavior. We did not build and run the old
commit as part of this documentation pass; the runtime rollback behavior is
therefore **未核实** (not reproduced with an old binary).

### 4.2 Rollback caveats

Rolling the code back is read-safe, but not write-transparent:

- The old binary re-marshals only its own `storeData`. Its next `Save`/`SaveMany`
  will rewrite the JSON file **without** `paths`, `recommendations` and
  `feedback`, and without the new `RunRecord` fields. Back up the data file
  before running an old binary if those records matter.
- The old `Save` required a non-empty `NodeID`; a path-only run record would be
  rejected by the old writer (`storage: node and matrix are required`). This
  affects new writes, not reads.
- The new `cmd/phlogognosis-demo` and `examples/` are new in this working tree; an old
  tree has no demo binary to roll back to. Rolling back the library does not
  preserve the demo.
- Config files: the old loader also ignores unknown JSON keys and applies its own
  defaults. New keys such as `storage.aux_*`, `scheduler.per_path_limit`,
  `scheduler.heavy_limit`, `security`, `budget` and `decision` are silently
  ignored by the old binary. Required old fields must still be present.

### 4.3 Recommended rollback procedure

1. Stop all writers of the JSON store (single-process writer assumption; see
   `docs/architecture/STORAGE.md`).
2. Copy the current JSON file to a backup path outside the repository runtime
   directory.
3. Roll back the code/build to the previous revision.
4. Verify the old binary reads the backup copy (or the original) and that
   `runs` are intact.
5. If auxiliary records must be preserved, do not let the old binary write to
   the original file; keep it read-only and use a separate path for old-binary
   writes.

## 5. Verification commands

Run from the repository root (the benchmark/test commands below were executed in
WSL2 Ubuntu with go1.26.8 linux/amd64):

```bash
gofmt -l .
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -run '^$' -bench . -benchmem ./...
go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain
go run ./cmd/phlogognosis-demo -local -cycles 20 -interval 350ms
```

Observed on 2026-12-11 in the working tree:

- `gofmt -l .` — no output.
- `go vet ./...` — no output, success.
- `go build ./...` — success.
- `go test -count=1 ./...` — 18 packages total; 14 `ok`; 4 `[no test files]`
  (`cmd/phlogognosis-demo`, `examples/integrations`, `measurement/defaults`,
  `observability`).
- `go test -race -count=1 ./...` — all test-bearing packages `ok`, no race
  failure.
- Benchmark and full command output are recorded in
  `docs/implementation/BENCHMARKS.md`.

For migrations, a focused storage check is:

```bash
go test -run 'TestStoreLoadsLegacyRunsOnlyFile|TestStorePersistsPathsRecommendationsAndFeedback|TestStoreAuxRetention' ./storage
```

which exercises legacy loading, additive collections after reopen and auxiliary
retention.