# Generic Adapter

> 状态：当前实现
> 证据基准：working tree 2026-12-11

`adapters/generic` is the host-neutral adapter. A host supplies a path catalog,
per-path dialers and an optional selection applier; `generic.Adapter` maps that
surface onto `engine.PathCatalog`, `engine.PathStreamDialer` and
`engine.PathPacketDialer`; `generic.Session` runs measurement and decision work.

The package is defined in `adapters/generic/generic.go` (contract, adapter) and
`adapters/generic/session.go` (session, observation ingestion, metric mapping).
It never imports a proxy engine and never falls back to local direct dialing.

## Host contract

`generic.Host` is deliberately small. A host implements it, then the adapter
does the Core-facing translation.

| Method | Required | Contract | What the adapter does |
|---|---|---|---|
| `Identity() engine.Identity` | Yes | Non-empty `Name`; `Version` is descriptive. | `New` rejects a nil host or an empty identity name. `Adapter.Identity` returns it unchanged. |
| `Capabilities() engine.Capabilities` | Yes | Only capabilities the host really serves. | Copies the map and forces `path_catalog`, `path_stream_dial`, `path_packet_dial` to true. |
| `Generation(ctx) (uint64, string, error)` | Yes | Current host configuration generation and an opaque revision. Generation must be non-zero. | Called at the start of every `Refresh`; used to build the path snapshot and to bind decisions. |
| `Paths(ctx) ([]domain.PathInstance, error)` | Yes | Current candidate paths. Every path must carry the same generation returned by `Generation`. | Called after `Generation`; every path is validated; generation mismatch, invalid structure and duplicate path IDs are errors. |
| `DialStream(ctx, pathID, network, address) (net.Conn, error)` | Yes | Dial `address` **through the requested path**. Returning a direct connection while claiming a proxy path is a contract violation. | Validates the path first (malformed, unknown, invalid, expired), defaults an empty `network` to `tcp`, then calls the host. No fallback. |
| `DialPacket(ctx, pathID, network, address) (net.PacketConn, error)` | Yes | Same, for UDP-like packet traffic. | Validates the path first, defaults an empty `network` to `udp`, then calls the host. No fallback. |
| `ApplyPathSelection(ctx, targetID, pathID, generation) error` | Optional | `generic.SelectionApplier`. Applies a recommendation if the host can. | `Session.Apply` calls it when implemented; otherwise returns `engine.ErrCapabilityUnsupported`. |

`Capabilities` nuance: `Adapter.Capabilities` always advertises the three
path-level capabilities, because the adapter implements those interfaces. The
host's own declarations still matter: `Session.Measure` enables `stream` and
`packet` matrices only when the **host** declares `path_stream_dial` /
`path_packet_dial`. A host that cannot packet-dial should not declare
`path_packet_dial` and should return `engine.ErrCapabilityUnsupported` from
`DialPacket`; it must not return a fake successful connection.

## Adapter surface

| Method | Semantics |
|---|---|
| `New(host)` | Validates host presence and identity name; does not contact the host. |
| `Refresh(ctx)` | Calls `Generation` and `Paths`, validates the catalog, builds a snapshot, computes `domain.PathDiff` against the previous snapshot, and swaps the cache. Removed paths remain available through `Previous`. |
| `Snapshot(ctx)` | `Refresh` and return the new snapshot. |
| `Paths(ctx)` | `engine.PathCatalog`: refresh and return the snapshot's paths. |
| `Cached()` | Last snapshot, no host call. |
| `Previous()` | Snapshot before the last refresh; used for removal invalidation. |
| `Path(id)` | One path from the dial-gate cache, no host call. |
| `DialPathStream` / `DialPathPacket` | Path validation plus the host dialer. |
| `MarkValidated(id, now)` / `MarkInvalid(id, reason, now)` | Update a cached path's validation state in both the dial cache and the cached snapshot. |

`MarkValidated` and `MarkInvalid` update the `paths` map used by
`Path`/`checkPath` **and** the matching entry in the cached snapshot, so the next
`Session.Recommend` sees the new validation without a full `Refresh`. The host
catalog remains the source of truth; the next `Refresh` replaces the snapshot with
host-published state.

## Session surface

`NewSession(adapter, executor, decisions, SessionOptions)` requires all three
objects. `SessionOptions` carries `TargetID` (default `default`), an optional
`Store`, an optional `Guard`, an optional `Budget` and an `Observer` (default
`local`).

| Method | Semantics |
|---|---|
| `Measure(ctx, pathID, matrices, params)` | Runs matrices through that path's dialers; ingests and optionally persists the run. |
| `Observe(run)` | Maps a `RunResult` into the decision series. Exported for custom executors. |
| `Recommend(ctx, workload)` | Builds candidates from the cached snapshot and calls the decision engine; optionally persists the recommendation. |
| `Apply(ctx, rec)` | Calls the host `SelectionApplier` if present; optionally persists feedback. |
| `Refresh(ctx)` | Refreshes the catalog and persists added/changed paths and removed-path invalidations. |
| `Series(pathID)` | Returns a copy of one path's observation series. |
| `ResetSeries()` | Drops the in-memory observation window. It is intended for controlled demos; the current `cmd/phlogognosis-demo` does not call it and relies on observation age. |
| `DecisionMetric(matrixID)` | Maps a matrix ID to the decision metric name; returns false for unmapped matrices. |

## Lifecycle

The intended order is `Refresh -> Measure -> Recommend -> Apply`, with another
`Refresh` whenever the host configuration changes.

```text
host config
    │
    ├─ generic.New(host)
    ├─ generic.NewSession(adapter, executor, decisionEngine, options)
    │
    ├─ Session.Refresh / Adapter.Refresh ──► validated PathSnapshot + PathDiff
    │
    ├─ Session.Measure(pathID, matrices, params) per path
    │       └─ measurement.Executor ──► path dialer ──► MatrixResults
    │       └─ Session.Observe + optional storage persistence
    │
    ├─ Session.Recommend(workload) ──► selection.DecisionEngine ──► Recommendation
    │
    └─ Session.Apply(recommendation)
            ├─ host SelectionApplier (optional)
            └─ optional storage.FeedbackRecord
```

### Refresh

`Adapter.Refresh` is all-or-nothing: on any error the previous snapshot and dial
cache are left untouched. On success it:

1. reads `Generation` and `Paths`;
2. validates every path with `PathInstance.Validate`;
3. requires `path.Generation == host generation`;
4. builds a `domain.PathSnapshot` (rejects duplicate path IDs and a zero
   generation);
5. computes `domain.DiffPaths(previous, current)`;
6. swaps the snapshot and the `PathID -> PathInstance` dial cache.

`Session.Refresh` adds persistence when a `storage.Store` is configured:

- every `diff.Removed` path from the previous snapshot is upserted as invalid
  with `domain.InvalidationPathRemoved`;
- every added or changed path is upserted as current.

Storage writes are best-effort: the session ignores their errors and still
returns the diff.

### Measure

`Session.Measure(ctx, pathID, matrices, params)`:

1. looks up the path in the adapter cache; if absent, performs one `Refresh` and
   looks again; still absent is `ErrUnknownPath`;
2. builds a `measurement.Request` bound to that path:
   - `PathID`, `PathRevision`, `Generation`, `Target` come from the path;
   - `Scope` is `domain.ScopePathEndToEnd`;
   - `Protocol` is `path.Transport.Kind`;
   - `ProbeMethod` is `path_active_probe`;
   - `Observer` defaults to `local`;
   - `DialStreamAddr` / `DialPacketAddr` close over the specific path ID, so
     every matrix dial goes through `Adapter.DialPathStream` /
     `DialPathPacket` for that path;
3. passes the capability map derived from the host declaration and the path's
   `path_probe` / `passive_telemetry` flags;
4. runs the matrices through `measurement.Executor`;
5. if the run contains results, ingests them with `Observe` and persists them
   when a store is configured.

`Measure` itself only checks path presence. Validation is enforced at dial time:
an invalid or expired path makes the matrix dial fail, and the matrix records
the resulting probe failure. It is never redirected to another path.

### Recommend

`Session.Recommend(ctx, workload)` builds one `selection.PathCandidate` per path
in the cached snapshot, copies the session's observation series into each
candidate, and calls `selection.DecisionEngine.Decide` with the snapshot's
generation. The recommendation is persisted when a store is configured.

The cached snapshot is used as-is. If the host catalog changed since the last
refresh, call `Session.Refresh` first; `Recommend` only refreshes when the cache
has generation zero.

### Apply

`Session.Apply(ctx, rec)`:

1. checks whether the host implements `generic.SelectionApplier`; otherwise
   returns `engine.ErrCapabilityUnsupported`;
2. requires `rec.Selected != nil`;
3. calls `ApplyPathSelection(rec.TargetID, rec.Selected.Path.ID, rec.Generation)`;
4. when a store is configured, records `storage.FeedbackRecord` with
   `Source: "generic-adapter"` and `Applied: err == nil`.

The generic session does not re-check the recommendation generation against the
current host generation. A host that applies selection should validate the
generation and the path ID itself; the standalone host validates the path and
ignores the generation because it only records the selection.

## Generation and validation handling

| Check | Where | Behavior on failure |
|---|---|---|
| Non-zero host generation | `NewPathSnapshot` during `Refresh` | `Refresh` returns an error; cache unchanged. |
| Path structure and identity | `PathInstance.Validate` in `Refresh` | `generic: invalid path <id>: <reason>`. |
| Path generation equals host generation | `Refresh` | `generic: path <id> generation <p> != host generation <h>`. |
| Unique path IDs within the snapshot | `NewPathSnapshot` | `domain: duplicate path id <id>`. |
| Path ID is a UUID | `domain.ParsePathID` in `checkPath` | domain parse error (not `ErrUnknownPath`). |
| Path exists in the dial cache | `checkPath` | `generic: unknown path: <id>` (`errors.Is(err, ErrUnknownPath)`). |
| Path is not invalid/expired | `checkPath` | `generic: path <id> is <state> (<reason>)`. |
| Selected path present (with a host applier) | `Session.Apply` | `generic: recommendation has no selected path`. |
| Host implements the applier | `Session.Apply` | `engine.ErrCapabilityUnsupported`. |

Additional rules:

- `PathInstance.Validate` checks the path ID against the structural
  fingerprint, the revision, the validation state, the invalidation reason and
  the fingerprint itself. A path with `valid` state must carry
  `LastValidatedAt`; a path with `invalid` state must carry a reason.
- `PathID` is derived from the structural fingerprint (entry, hops, transport,
  target scope, constraints). Renaming a path does not change its ID; changing
  its structure does.
- Generation is not part of the fingerprint. Bumping the host generation keeps
  the same path ID when the structure is unchanged, and `DiffPaths` marks the
  path as `Changed`.
- A stale-generation path is also rejected by `selection.DecisionEngine`, which
  adds a `stale generation: path X != target Y` exclusion reason. The adapter
  refresh check is the earlier, catalog-level guard.
- Removing a path from the host catalog removes it from the dial cache on the
  next `Refresh`. A later dial for that ID is `ErrUnknownPath`. The previous
  snapshot still lets `Session.Refresh` write the invalidation record.
- `ValidationUnknown` paths are dialable. `ValidationInvalid` and
  `ValidationExpired` paths are not.

## Error semantics

`ErrUnknownPath` is defined in `adapters/generic/generic.go` and wrapped with
the path ID. Typical errors:

| Condition | Error text (shape) |
|---|---|
| Nil host | `generic: host is required` |
| Empty host identity name | `generic: host identity name is required` |
| Missing constructor dependency | `generic: adapter, executor and decision engine are required` |
| Malformed path ID | `domain: invalid path id "<value>": ...` |
| Path not in catalog | `generic: unknown path: <id>` |
| Invalid/expired path | `generic: path <id> is <state> (<reason>)` |
| Structural validation failure | `generic: invalid path <id>: <reason>` |
| Generation mismatch | `generic: path <id> generation <p> != host generation <h>` |
| Duplicate structural paths | `domain: duplicate path id <id>` |
| Apply without host applier | `engine: capability unsupported` |
| Apply without a selected path | `generic: recommendation has no selected path` |

`Session.Measure` does not parse the path ID itself: a malformed ID fails the
catalog lookup and is returned as `ErrUnknownPath`.

There is **no direct-dial fallback**. If the host dialer fails, the error is
returned to the measurement macro and becomes a measurement failure (for
example, a failed probe with a loss value, or a failed matrix result). The
adapter does not try another path, another network, or a local direct
connection. `TestUnknownPathAndNoDirectFallback` asserts that the host dial
method is never called for an unknown path.

## Observation contract

`Session.Observe` turns `measurement.MatrixResult` values into
`domain.Observation` entries. Only matrices with a decision mapping enter the
decision series; all results are still persisted when a store is configured.

### Matrix to decision metric

`generic.DecisionMetric` is the authoritative mapping:

| Matrix ID | Decision metric | Unit | Notes |
|---|---|---|---|
| `TEST_PING_P50_RTT` | `rtt.p50_ms` | ms | Median RTT. |
| `TEST_PING_P95_RTT` | `rtt.p95_ms` | ms | P95 RTT. |
| `TEST_PING_JITTER` | `rtt.jitter_ms` | ms | Mean absolute RTT difference. |
| `TEST_PING_LOSS` | `loss.rate` | ratio (0..1) | Also derives `reachability`. |
| `TEST_TTFB_P95` | `ttfb.p95_ms` | ms | P95 time to first byte. |
| `TEST_PING_RTT` | `rtt.avg_ms` | ms | Mapped, but not a rank key in the built-in policies. |
| `SPEED_DOWNLOAD_AVG`, `SPEED_AVERAGE` | `throughput.download_bps` | bytes/s | Both IDs map to the same metric. |
| `SPEED_DOWNLOAD_MAX` | `throughput.download_max_bps` | bytes/s | Mapped, not a built-in policy rank key. |
| `SPEED_UPLOAD_AVG` | `throughput.upload_bps` | bytes/s | Mapped, not a built-in policy rank key. |

`selection.MetricReachability` (`reachability`) is not a separate matrix. It is
derived in `Session.Observe` from `TEST_PING_LOSS`:

- loss value `>= 1` -> reachability `0` with state `measured`;
- loss state `failed` or `unsupported` -> reachability `0` with that state;
- loss state without a value -> the same state, no value;
- otherwise -> reachability `1`.

Matrices without a mapping, for example `TEST_HTTP_CODE`,
`TEST_PING_SUCCESS_RATE`, `TEST_PING_CONN`, STUN, GeoIP and IP-stack matrices,
are persisted to history but do not enter selection. They cannot influence a
recommendation through the generic session.

### State discipline

- `measured` and `zero` carry a numeric value; `failed`, `unsupported` and
  `unknown` do not.
- Observation timestamps are UTC; `ValidUntil` and the decision engine's maximum
  observation age decide freshness.
- Every observation carries provenance. `Session.Measure` sets the
  `path_end_to_end` scope, path ID and revision, target scope and transport
  kind; `Session.Observe` adds the matrix ID as `MeasurementType`.
- The in-memory series is bounded to 256 observations per metric.

Persistence is best-effort: `Session` ignores storage errors for runs,
recommendations and feedback.

## Path-specific dial proof

The generic test proves the routing contract causally, not by inspecting code:

- `TestPathSpecificDialProvesRouting` creates two HTTP test servers: A answers
  `200` quickly, B answers `201` slowly.
- Two paths are built with different entries (`direct` and `host:host-b`), the
  same generation and the same target scope.
- The host maps path A to server A's listener and path B to server B's listener.
- The **same probe URL** (server A's URL) is measured on both paths with two
  repeats.
- The test asserts server A and server B each received 2 hits. If the host
  ignored the path ID, all 4 hits would land on server A.
- The host dial audit has 4 entries: path A dials server A's address and path B
  dials the same requested address, but the host routes it to server B. This
  demonstrates that Core passes the target address unchanged and the host owns
  path routing.

The same test then recommends the faster path A, applies it, verifies the host
recorded the apply, and verifies recommendation/feedback persistence. It then
bumps the host generation, removes path B and asserts that:

- the refresh diff reports path B removed;
- the stored path B record becomes invalid with reason `path_removed`;
- the next recommendation selects path A with no exclusions.

`TestInvalidPathGenerationIsRejected` sets host generation 2 with a path still
at generation 1 and asserts that `Refresh` fails.

## Minimal wiring

Excerpt from `examples/integrations/generic_host.go` (unexported audit fields
and comments trimmed). The example dials directly; replace the dial bodies with
the host engine's path-aware dialer so traffic really traverses the path.

```go
type DirectHost struct {
	ConfigGeneration uint64
	Catalog          []domain.PathInstance
	Revision         string
}

func (h *DirectHost) Identity() engine.Identity {
	return engine.Identity{Name: "example-direct-host", Version: "1"}
}

func (h *DirectHost) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		engine.CapPathCatalog: true, engine.CapPathStreamDial: true,
		engine.CapPathPacketDial: true,
	}
}

func (h *DirectHost) Generation(context.Context) (uint64, string, error) {
	return h.ConfigGeneration, h.Revision, nil
}

func (h *DirectHost) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.Catalog...), nil
}

func (h *DirectHost) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	if err := h.check(pathID); err != nil {
		return nil, err
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
}
```

Construction follows the shape used by the tests:

```go
adapter, err := generic.New(host)
session, err := generic.NewSession(
	adapter,
	measurement.NewExecutor(registry),
	decisions,
	generic.SessionOptions{TargetID: "t", Store: store},
)
```

`registry` is the matrix registry used by the measurement executor, for example
`defaults.New(nil)`; `decisions` is a `selection.DecisionEngine` with a policy
registry.

## Running the generic tests

```bash
go test ./adapters/generic -v
go test ./adapters/generic -run TestPathSpecificDialProvesRouting -v
go test ./adapters/generic -run 'TestUnknownPathAndNoDirectFallback|TestInvalidPathGenerationIsRejected' -v
go test ./adapters/...
```

The first command runs the path-specific routing proof, the unknown-path/no-
fallback proof and the generation-mismatch proof. The tests use real local HTTP
servers and real sockets; they do not mock the dial path.
