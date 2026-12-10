# Adapter Development

> 状态：当前实现
> 证据基准：working tree 2026-12-11

This guide is for building a new host adapter on top of PhlogoGnosis Core. The
recommended path is to implement `generic.Host` and let `adapters/generic` do
the Core-facing translation. A host that needs a different contract shape can
implement the engine interfaces directly, but it must preserve the same
semantics: path-scoped dialing, honest capabilities and generation binding.

Do not put host-specific behavior in Core. Core never imports an adapter.

## Step 1: decide what a path is

A path is a structural object, not a label. Build it with
`domain.NewPathInstance`; do not mint `PathID` values yourself.

| Input | What it is | Identity? |
|---|---|---|
| `EntryInterface` | Where the path enters: `direct`, `interface:<name>`, `host:<name>`. | Yes |
| `Hops` | Entry/middle/exit elements. `IdentityKey` must be a stable, non-sensitive token; raw credentials never enter Core. | Yes, by hop identity |
| `Transport` | Coarse transport label and non-sensitive attributes. | Yes |
| `TargetScope` | Endpoint, ASN+port or category the path is for. | Yes |
| `PathConstraints` | Host-neutral requirements, for example `require_udp=true`. | Yes |
| `HostRef`, `DisplayName` | Host bookkeeping and UI text. | No |
| `Generation` | Configuration version. | No (separate from the fingerprint) |

Rules:

- If two configurations differ in a way that changes routing, they must differ
  in the structural inputs, not only in display names. Put source address, IP
  family or interface binding into `entry`/hops/transport or constraints; the
  reference host adds `network` and `local_ip` to the path constraints so they
  enter the fingerprint.
- A structural change produces a new `PathID`; a rename does not. Do not expect
  measurement history to carry across a structural change.
- `IdentityKey` is not a password, token or key. Use a hash or another stable
  non-sensitive token.
- Build the path once per catalog refresh and return copies; do not mutate a
  `PathInstance` shared with a caller.

## Step 2: implement `generic.Host`

| Method | Implement it like this | Do not |
|---|---|---|
| `Identity` | Stable host name and version. | Return an empty name; `generic.New` rejects it. |
| `Capabilities` | Declare only what the host really serves. | Declare a capability to make a measurement succeed. |
| `Generation` | Return the current generation and an opaque revision under a lock. | Return zero generation or a generation that changes between `Generation` and `Paths`. |
| `Paths` | Return a copy of the current path slice, all carrying the generation from `Generation`. | Reuse stale paths, return a shared slice, or mix generations. |
| `DialStream` | Validate the path ID, then route the address through that path. | Fall back to a direct dial or a different path. |
| `DialPacket` | Same, for packet traffic. | Return a connected TCP socket or fake success. |
| `ApplyPathSelection` (optional) | Validate the path and generation, then apply or record the selection as the host supports. | Claim success without doing anything the host can enforce. |

`generic.New` does not contact the host; it validates the host pointer and the
identity name. `generic.Adapter.Refresh` is the first call that contacts the
host. A host may lazily initialize in `Generation`/`Paths`, but it must be
thread-safe: measurements can run concurrently.

## Step 3: declare capabilities honestly

| Capability | Declare when | Notes |
|---|---|---|
| `path_catalog` | You implement `Paths`. | The generic adapter always advertises this because it implements `PathCatalog`. |
| `path_stream_dial` | `DialStream` really routes through the requested path. | `Session.Measure` enables `stream` matrices from this host-level declaration. |
| `path_packet_dial` | `DialPacket` really routes through the requested path. | `Session.Measure` enables `packet` matrices from this host-level declaration. |
| `path_probe` | You implement `engine.PathProbe`. | The generic session does not call it; per-path `path_probe` flags are forwarded only. |
| `passive_telemetry` | You implement `engine.PassiveTelemetry`. | `Session.ConsumePassive` ingests samples under separate `passive.*` names; it never treats them as active probes. |
| `network_change`, `path_change_feed` | You implement the corresponding stream and close it on context cancellation. | `Session.ConsumeNetworkEvents` / `ConsumePathChanges` consume them; polling `Refresh` remains the fallback. |
| `selection_status`, `selection_feedback` | You implement the corresponding engine interfaces. | `Session.Apply` persists local feedback but does not expose the engine sink. |
| `catalog`, `stream_dial`, `packet_dial`, `optimization`, `config_revision` | You implement the node-era engine interfaces. | These are not part of the path adapter surface. |

If a call cannot be served, return `engine.ErrCapabilityUnsupported`. Never
return a zero value, an empty result or a successful fake connection in place of
an unsupported capability. Callers can then distinguish "unsupported" from a
real measured value; missing required capabilities are recorded as `unsupported`
by the executor.

Caution: `generic.Adapter.Capabilities` force-sets the three path capabilities
because the adapter implements those interfaces. That does not make a host's
dialers real. A host that cannot packet-dial should omit `path_packet_dial` and
return `ErrCapabilityUnsupported`; do not rely on the adapter's advertised set
as permission to fake traffic.

## Step 4: map dialers to path semantics

`DialStream(ctx, pathID, network, address)` and `DialPacket(...)` receive the
target address chosen by the measurement macro. The host decides how to reach
it:

| Host kind | Correct implementation | Incorrect implementation |
|---|---|---|
| Direct path | Dial `address` directly; optionally bind a local source address and honor `network` (`tcp`/`tcp4`/`tcp6`). | Dial a fixed node address, ignoring the requested target. |
| Proxy/tunnel path | Open or reuse the host's connection through the proxy/tunnel identified by `pathID`, then carry the stream or packets to `address`. | Dial the target directly, or dial the proxy's entry node without the target. |
| Node-level engine | Build a path-scoped dialer; the node dialer is not a path dialer. | Reuse one node-level dial for every path; all probes then share one network path. |

Requirements:

- Honor `ctx` in the dial. Use `DialContext` or an engine API that accepts a
  context.
- Return the real error; do not wrap it in a success or silently retry another
  path. The adapter's error becomes a measurement failure.
- Do not close a connection after returning it successfully. The measurement
  macro owns it and closes it. On error, close any partially created resource.
- For packet dials, verify that the result implements `net.PacketConn`; close it
  and return an error if it does not.
- Respect the requested network family. Empty means the adapter default
  (`tcp`/`udp`); an explicit `tcp4`/`tcp6` must not be silently replaced.
- Keep per-path state (credentials, locks, connection pools) keyed by the
  path ID, not by a display name.

The generic test `TestPathSpecificDialProvesRouting` is the model: the same
probe URL must reach two different servers because the two paths dial
differently. If your host ignores the path ID, that test fails.

## Step 5: build the session

```go
// Inside a function returning error. store, guard and budget are optional and
// constructed by the caller.
registry, err := defaults.New(nil) // real HTTP, speed, UDP/STUN, GeoIP, IP-stack, script macros
if err != nil {
	return err
}
executor := measurement.NewExecutor(registry)
decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), selection.DefaultDecisionConfig())

adapter, err := generic.New(host)
if err != nil {
	return err
}
session, err := generic.NewSession(adapter, executor, decisions, generic.SessionOptions{
	TargetID: "my-target",
	Store:    store,   // optional JSON history
	Guard:    guard,   // optional target policy; macros validate probe URLs when set
	Budget:   budget,  // optional byte budget
	Observer: "local",
})
if err != nil {
	return err
}
```

- `TargetID` is the decision identity. Keep it stable for the same target;
  `Apply` and feedback records use it.
- `Store` is optional. Without it, measurement, recommendation and feedback are
  not persisted.
- `Guard` is passed into the measurement request and then into
  `MacroInput.Guard`. Supply one for any probe target that is not fully trusted.
- `Budget` limits probe traffic per path and per day.
- `Observer` defaults to `local`.

Per cycle:

1. `session.Measure(ctx, pathID, matrices, params)` for every candidate path.
2. `session.Recommend(ctx, workload)`.
3. `session.Apply(ctx, rec)` or return the recommendation to the host.

The demo uses `TEST_PING_P50_RTT`, `TEST_PING_P95_RTT`, `TEST_PING_JITTER`,
`TEST_PING_LOSS` and `TEST_TTFB_P95`. Speed matrices need download/upload URLs
and byte limits in `params`; without them the speed macro produces no values.

## Step 6: map measurement results to decision observations

If you use `generic.Session`, this mapping is already implemented; your job is
to produce real `MatrixResult` values through real dialers. If you implement a
different adapter, replicate the built-in mapping exactly.

| Matrix ID | Decision metric | Unit |
|---|---|---|
| `TEST_PING_P50_RTT` | `rtt.p50_ms` | ms |
| `TEST_PING_P95_RTT` | `rtt.p95_ms` | ms |
| `TEST_PING_JITTER` | `rtt.jitter_ms` | ms |
| `TEST_PING_LOSS` | `loss.rate` | ratio 0..1 |
| `TEST_TTFB_P95` | `ttfb.p95_ms` | ms |
| `TEST_PING_RTT` | `rtt.avg_ms` | ms |
| `SPEED_DOWNLOAD_AVG`, `SPEED_AVERAGE` | `throughput.download_bps` | bytes/s |
| `SPEED_DOWNLOAD_MAX` | `throughput.download_max_bps` | bytes/s |
| `SPEED_UPLOAD_AVG` | `throughput.upload_bps` | bytes/s |

`reachability` is derived from `TEST_PING_LOSS`: a loss value of 1 or more, or
a failed/unsupported loss measurement, yields reachability 0; a successful loss
below 1 yields 1; an unknown loss state yields unknown with no value. Do not
invent a reachability observation from node connectivity.

State discipline:

- `measured` and `zero` carry a value; `failed`, `unsupported` and `unknown` do
  not. Missing data is not zero.
- Units must match the decision contract. A speed value in bytes/s must not be
  supplied as bits/s or as a normalized ratio.
- Preserve confidence, `ValidUntil` and UTC timestamps; the decision engine
  filters by observation age.
- `Session.Observe` is exported if you need to ingest results from your own
  executor. It applies the same mapping and reachability rule.
- To add a new matrix mapping, extend `generic.DecisionMetric` and add a test.
  An unmapped matrix is persisted to history but has no effect on selection.

## Step 7: handle generation changes and path removal

- Bump the host generation whenever the configuration changes. Every path must
  carry the new generation in the same `Refresh` call. A path still at the old
  generation makes `Refresh` fail; the adapter does not partially update.
- `Refresh` computes `Added`, `Removed` and `Changed`. A generation bump marks
  every surviving path `Changed` even when its structure is unchanged.
- `Session.Refresh` writes removed paths as invalid with reason
  `path_removed` when a store is configured. Removed paths are dropped from the
  dial cache, so a later dial is `ErrUnknownPath`.
- The decision engine also excludes paths whose generation differs from the
  target generation, so a stale catalog cannot silently win.
- A path removed and later re-added with the same structure has the same
  `PathID`. Old observations keyed by that ID remain in the session's in-memory
  series (bounded to 256 per metric); the decision engine's maximum observation
  age keeps stale samples from influencing a decision. `ResetSeries` is a
  demo-oriented API, not a production lifecycle mechanism.
- `MarkValidated` / `MarkInvalid` are local hints for the dial gate. They do not
  rewrite the snapshot that `Recommend` reads. Publish validation changes
  through the host catalog and `Refresh` when a decision must see them.
- When applying a selection, validate the path ID and generation against your
  current state. The generic session passes the recommendation generation; the
  host is the last line of defense against a stale apply.

## Step 8: cancellation and resource release

- Pass the caller's context to every dial, DNS lookup, engine call and event
  feed. Do not spawn a goroutine that outlives the call without a cancellation
  path.
- Close connections and packet connections on every error path. Do not close
  them after a successful return; ownership transfers to the macro.
- Do not hold a host lock while dialing. Snapshot the needed state under the
  lock, release it, then dial. This avoids blocking `Paths`/`Generation` behind
  a slow network operation.
- Return copies of slices and maps. Callers must not be able to mutate host
  state through a returned `PathInstance` slice.
- If you implement event feeds (`NetworkEvents`, `PathChanges`,
  `PassiveSamples`), close the channel when the context is canceled and stop
  the producer. `Session.Consume*` methods are the consumers.
- Bound audit trails. The standalone host keeps the last 500 dial records; an
  unbounded trail becomes a memory leak in a long-running host.
- Multiple matrices can run concurrently and a caller can measure several paths
  concurrently. Make the host safe for concurrent dials and refreshes.

## Step 9: enforce the security guard

`generic.SessionOptions.Guard` flows into `measurement.Request.Guard`, then into
`MacroInput.Guard`. The built-in HTTP, speed and GeoIP macros call `CheckURL` or
`Resolve` when a guard is present. The actual dial still goes through the path
dialer, so a host-native probe must validate its target separately.

- Supply a guard for any host that can be pointed at arbitrary targets.
- If you implement a host-native `PathProbe`, validate the target with the same
  policy (`security.Guard.CheckURL` / `CheckIP` / `DialContext`) before probing.
  A native probe must not bypass the Core guard.
- Never put credentials in `IdentityKey`, path attributes, provenance or logs.
  The contract carries opaque IDs and non-sensitive identity material only.
- Treat local and remote addresses in provenance as sensitive context and
  redact them before user-facing output.
- The embedded local demo sets `AllowLoopback` because it probes loopback; a
  production host should keep the default deny policy unless it has a specific
  reason.

## Testing checklist

| Check | What to assert | Reference |
|---|---|---|
| Registration | `generic.New(nil)` and an empty identity name are rejected. | `adapters/generic` constructor tests / `New` behavior |
| Specified dial | Malformed path IDs are rejected; an unknown path returns `ErrUnknownPath`; a host dial is not called for an unknown path. | `TestUnknownPathAndNoDirectFallback` |
| Real path proof | The same probe URL reaches different servers/endpoints per path; the dial audit records the requested path ID. | `TestPathSpecificDialProvesRouting` |
| Recommendation | The better path wins; `Apply` reaches the host; recommendation and feedback are persisted when a store is configured. | `TestPathSpecificDialProvesRouting`, `TestStandaloneDirectPathsAndRecommendation` |
| Path change | A generation bump and path removal produce the expected diff; the removed path is invalidated in storage; the next recommendation has no stale exclusions. | `TestPathSpecificDialProvesRouting` |
| Real bind / family | A path bound to a local address really uses it; both paths see real traffic. | `TestStandaloneDirectPathsAndRecommendation` |
| Config validation | Missing generation, empty path list, missing name/target, bad entry, bad network and bad `local_ip` are rejected by `Config.Validate`. | `Config.Validate`; `TestConfigValidationAndLoad` covers the empty config and an invalid entry. |
| Cleanup | Canceled contexts return; connections are closed; audit trails are bounded. | Code review plus a canceled-context test you add for your adapter. |
| Race | The package passes the race detector. | `go test -race ./adapters/...` |

Commands:

```bash
gofmt -l .
go vet ./...
go test ./adapters/... -v
go test -race ./adapters/...
go build ./...
```

If you add a new adapter package, put its tests beside it and run them with the
same commands. The repository CI runs the full suite, so a local subset is not
sufficient before merging.

## Common mistakes

| Mistake | Symptom | Correct approach |
|---|---|---|
| Falling back to a direct dial when the path dial fails | A broken proxy path looks healthy; the user believes traffic traversed the path. | Return the path dial error. Let the matrix record failure. |
| Reusing a node-level dialer for every path | All paths show nearly identical measurements; the path-specific test fails. | Build a path-scoped dialer keyed by `pathID`. |
| Claiming a capability that is not implemented | Matrices run and produce fake success or meaningless zeros. | Omit the capability and return `ErrCapabilityUnsupported`. |
| Forgetting to bump the generation on config change | `Refresh` rejects the catalog, or stale paths remain eligible. | Bump the generation with the config change and return matching paths. |
| Returning zero for a missing measurement | A failed probe looks like a perfect 0 ms or 0 loss path. | Use `unknown`/`failed`/`unsupported` without a value. Zero is only for a real measured zero. |
| Omitting routing parameters from path identity | Two different paths share a `PathID`; `Refresh` fails with a duplicate path ID. | Put the routing difference into the structural inputs, or give distinct entry labels/hops. |
| Ignoring `network` or `local_ip` | Both IP families or source addresses use the default; the standalone bind test fails. | Honor the requested family and bind the configured source in the dialer. |
| Using a display name as identity | Renaming breaks history; two hosts with the same name collide. | Use the structural `PathID`; names are display only. |
| Applying a recommendation without validation | A stale or unknown path is selected; the host state is inconsistent. | Validate path existence and generation before applying. |
| Blocking calls without context | Cancellation hangs; the demo or a caller cannot stop. | Use context-aware dials and return promptly on cancellation. |
| Mutating a returned path slice | Data races and corrupted snapshots. | Return copies; guard host state with a mutex. |
| Bypassing the security guard in a native probe | Probes reach denied targets (loopback, metadata, private ranges). | Run the same guard checks as the Core macros. |
| Putting credentials in identity material | Secrets leak into history, logs or decisions. | Use a stable non-sensitive token. |

## Reference material

- `adapters/generic/generic.go` — host contract and adapter.
- `adapters/generic/session.go` — session lifecycle, observation mapping,
  persistence.
- `adapters/generic/generic_test.go` — path routing, unknown-path and generation
  proofs.
- `adapters/standalone/host.go` — reference host implementation.
- `adapters/standalone/host_test.go` — real bound-source traffic and selection
  recording.
- `examples/integrations/generic_host.go` — minimal compilable host.
- [HOST-CAPABILITY-MAPPING.md](HOST-CAPABILITY-MAPPING.md) — capability and
  metric mapping, scope rules and limitations.
