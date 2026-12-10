# Host Capability Mapping

> 状态：当前实现
> 证据基准：working tree 2026-12-11

This page maps the engine capability names from `engine/contract.go` to what the
generic adapter and the standalone reference host actually support, then maps
measurement matrices to the decision contract. It also states the limits that
must not be papered over.

## Capability support

`engine.Capability` names are engine-wide. "No" in the generic column means the
adapter package does not implement that engine interface; a particular host may
still implement it on its own.

| Capability | Engine interface | `adapters/generic` | `adapters/standalone` | Notes |
|---|---|---|---|---|
| `catalog` | `CatalogSource` | No | No | Node catalog (`domain.CatalogSnapshot`) is not part of the path adapter; the adapter's `Snapshot` returns a `PathSnapshot`. |
| `stream_dial` | `StreamDialer` | No | No | Node-level dial. Path probes must use `path_stream_dial`. |
| `packet_dial` | `PacketDialer` | No | No | Node-level packet dial. Path probes must use `path_packet_dial`. |
| `optimization` | `OptimizationSink` / `TargetProvider` | No | No | No node optimization target provider; the standalone host only records a path selection. |
| `config_revision` | `ConfigRevision` | No | No | Host `Generation`/revision feed `PathSnapshot`; the engine `ConfigRevision` interface is not implemented. |
| `path_catalog` | `PathCatalog` | Yes | Yes | The adapter implements `Paths` over `Host.Paths`; the host must return a valid, same-generation catalog. |
| `path_stream_dial` | `PathStreamDialer` | Yes | Yes | The adapter always advertises it; the host's `DialStream` must route through the requested path. `Session.Measure` gates stream matrices on the host's declaration. |
| `path_packet_dial` | `PathPacketDialer` | Yes | Yes | Same for `DialPacket`; the host must return a real `net.PacketConn` or `ErrCapabilityUnsupported`. |
| `path_probe` | `PathProbe` | No | No | Active measurement uses matrices and path dialers. The generic session forwards a per-path `path_probe` flag but never calls a native `ProbePath`. |
| `passive_telemetry` | `PassiveTelemetry` | Consumed | No | `Session.IngestPassive` / `ConsumePassive` stores host samples under separate `passive.*` names; it never merges them into active probes. A host feed is still required. |
| `network_change` | `NetworkChangeSource` | Consumed | No | `Session.ConsumeNetworkEvents` invalidates cached paths on interface/route changes or offline events. |
| `selection_status` | `SelectionStatusSource` | No | No | The standalone host has a plain `Selection(targetID)` accessor for the demo, not the engine interface. |
| `selection_feedback` | `SelectionFeedbackSink` | Local record only | No | `Session.Apply` writes a `storage.FeedbackRecord` when a store is configured; it does not expose the engine feedback sink. |
| `path_change_feed` | `PathChangeSource` | Consumed | No | `Session.ConsumePathChanges` applies adds/updates and invalidates removals; `Session.Refresh` remains the polling fallback. |

### How capability claims are interpreted

- `Adapter.Capabilities` copies the host map and then forces `path_catalog`,
  `path_stream_dial` and `path_packet_dial` to true, because the adapter
  implements those interfaces. The host's declarations remain authoritative for
  measurement gating.
- `Session.Measure` sets `stream` from the host's `path_stream_dial` declaration
  and `packet` from `path_packet_dial`. If the host omits a declaration, the
  corresponding matrices are recorded as `unsupported` even though the adapter
  advertises the path capability.
- Per-path flags live in `PathInstance.Capabilities`. `path_probe` and
  `passive_telemetry` are copied into the measurement capability map. An explicit
  per-path `stream`/`packet` value narrows the host-level declaration: `false`
  makes the corresponding matrices `unsupported` for that path. Absent flags keep
  the host-level value.
- A capability that is not implemented must return
  `engine.ErrCapabilityUnsupported` from the corresponding interface. A fake
  success is a contract violation.
- Node-era capabilities (`catalog`, `stream_dial`, `packet_dial`, `optimization`,
  `config_revision`) are outside this adapter. A host may declare them for
  another caller, but this adapter cannot serve their interfaces.

## MiaoSpeed-style metric mapping

The matrix IDs look like MiaoSpeed metric names, but Core defines their
semantics and executes them locally. Core does not implement the MiaoSpeed
WebSocket protocol or a remote-agent protocol.

| Matrix ID | Meaning | Decision metric | Unit | Built-in policy use |
|---|---|---|---|---|
| `TEST_PING_P50_RTT` | Median RTT over repeats. | `rtt.p50_ms` | ms | Web constraint + weight; online-game/voice/video constraints; voice/video/download/general-VPN rank key. |
| `TEST_PING_P95_RTT` | P95 RTT over repeats. | `rtt.p95_ms` | ms | Web rank key; online-game rank key. |
| `TEST_PING_JITTER` | Mean absolute RTT difference. | `rtt.jitter_ms` | ms | Voice rank key + constraint; online-game constraint/rank; general-VPN rank. |
| `TEST_PING_LOSS` | Failed probes / probes. | `loss.rate` | ratio 0..1 | Constraint and rank in game/voice/video/download/web; rank in general-VPN; also derives `reachability`. |
| `TEST_TTFB_P95` | P95 time to first byte. | `ttfb.p95_ms` | ms | Web rank key. |
| `TEST_PING_RTT` | Average measured RTT. | `rtt.avg_ms` | ms | Mapped, but not a rank key or constraint in the built-in policies. |
| `SPEED_DOWNLOAD_AVG`, `SPEED_AVERAGE` | Average download speed. | `throughput.download_bps` | bytes/s | Video/download constraint + rank + weight. |
| `SPEED_DOWNLOAD_MAX` | Maximum per-second download speed. | `throughput.download_max_bps` | bytes/s | Mapped, not used by the built-in policies. |
| `SPEED_UPLOAD_AVG` | Average upload speed. | `throughput.upload_bps` | bytes/s | Mapped, not used by the built-in policies. |

The mapping is implemented by `generic.DecisionMetric` in
`adapters/generic/session.go`. The policy usage column reflects
`selection.BuiltinPolicies` in `selection/policy.go`.

### Reachability

`reachability` is a derived decision metric, not a matrix:

- `TEST_PING_LOSS` value `>= 1` -> reachability `0`, state `measured`;
- `TEST_PING_LOSS` state `failed` or `unsupported` -> reachability `0` with
  that state and no value;
- `TEST_PING_LOSS` state without a value -> the same state and no value;
- otherwise -> reachability `1`.

The decision engine's failure threshold reads reachability first, then loss, to
decide whether a path outcome was a failure. Do not synthesize reachability from
node connectivity or from a different matrix.

### Not mapped

Matrices without a decision mapping are persisted to history when a store is
configured, but they do not enter selection. Examples from the default catalog:

- `TEST_HTTP_CODE`, `TEST_PING_SUCCESS_RATE`, `TEST_PING_FAILURE_RATE`
- `TEST_PING_CONN`, `TEST_PING_MAX_RTT`, `TEST_PING_TOTAL_RTT`, `TEST_PING_SD_RTT`
- `TEST_TLS_HANDSHAKE_AVG`, `TEST_TTFB_AVG`
- `SPEED_DOWNLOAD_BYTES`, `SPEED_UPLOAD_BYTES`, `SPEED_DOWNLOAD_DURATION`
- `UDP_*`, `STUN_*`, `GEOIP_*`, `IPSTACK_*`, `SCRIPT_RESULT`

If you need one of these to influence a decision, extend the adapter's mapping
and add a test; otherwise it remains evidence, not a ranking input. The decision
engine also reports missing rank-key metrics explicitly; it does not replace
them with zero.

## Node latency is not path end-to-end latency

**A node-level latency must never be reported as end-to-end path latency.**
`domain.MeasurementScope` separates `node_connectivity`, `node_entry`,
`node_exit`, `path_end_to_end` and `application`. `domain.Provenance.Validate`
requires a path ID for `path_end_to_end` and `application` samples.

The generic session always sets `ScopePathEndToEnd`, the path ID and revision,
and the path target. Its dial closures are bound to one path ID, so the HTTP and
speed matrices open sockets through that path. A node-level dialer used in place
of a path dialer would send every probe over the same network path and would
make the end-to-end label false. `engine.PathStreamDialer` explicitly forbids
reusing a node-level dialer for path probes.

Consequences:

- A host that only exposes node latency can report `node_connectivity`,
  `node_entry` or `node_exit`, but not path end-to-end.
- A proxy host must carry the probe target through the proxy/tunnel to earn the
  end-to-end label. Dialing the target directly and calling it a proxy path is a
  contract violation.
- The standalone host's results are real end-to-end measurements of **direct**
  paths. They say nothing about a proxy tunnel.

## Limitations

| Limitation | Why it exists | What the output shows |
|---|---|---|
| Connected-only NAT probes cannot classify NAT | NAT classification (`udp_mode=stun_nat`) needs an unconnected packet socket (`MacroInput.DialPacket`) plus an alternate STUN endpoint. The generic path session supplies connected, address-aware dialers (`DialStreamAddr` / `DialPacketAddr`) only; the standalone `DialPacket` is also a connected UDP socket. | In NAT mode with a connected-only path, `udpSTUNNAT` reports `stun.binding_success=false` with an error, and NAT mapping/filtering/type stay `unknown` with an explicit reason (`stun.nat_unknown_reason`). A basic STUN binding probe without NAT mode can still report a binding result, but it is not a NAT classification. Do not infer a NAT type. |
| No proxy-tunnel validation in `standalone` | Every standalone path is direct; `entry: host:<name>` and `entry: interface:<name>` are identity labels, not tunnels or interface bindings. | Direct path measurements only. No tunnel quality, no exit identity, no proxy correctness. |
| `local_ip` and `network` are path identity in the standalone host | `NewHost` adds both to `PathConstraints`, which are part of the structural fingerprint. | Paths that differ only in source address or family get distinct path IDs. Other hosts must put connection-affecting dial parameters into entry/hops/transport/constraints themselves. |
| Host-specific adapters live outside Core | `adapters/mihomo` and `adapters/xray` are production selection agents; they import Core, never the reverse. | Embedded hosts still implement `generic.Host` in their own package/repository. |
| Event feed support is consumer-side | `Session.ConsumeNetworkEvents` / `ConsumePathChanges` / `ConsumePassive` are implemented; a host must still supply the feed. `selection_status` is absent. | Without host feeds, catalog changes require polling `Refresh` and re-measuring. |
| Fixed metric mapping | `generic.DecisionMetric` is a closed switch; unmapped matrices are persisted but not scored. | Only the mapped metrics in the table above can influence a recommendation. |
| Per-path `stream`/`packet` flags can narrow host capabilities | `Session.Measure` starts from the host declaration, then applies an explicit per-path `false`. | Setting `"stream": false` on one path records stream matrices as `unsupported` for that path (tested in `TestPerPathCapabilityCanDisableStream`). |
| `path_probe` flag has no built-in consumer | No built-in matrix declares `path_probe` as `RequiredCapability`, and the generic session does not call `ProbePath`. | Forwarded `path_probe` flags do not change measurements. |
| Selection is record-only in `standalone` | `ApplyPathSelection` stores `targetID -> pathID`; it does not alter OS routes or firewall state. | `host selection` shows what the host recorded, not a routed system state. |
| Persistence is best-effort | `Session` ignores storage errors for runs, recommendations and feedback. | A store failure does not fail the measurement or the decision; history may be incomplete. |
| IPv6 may legitimately fail | The public demo has a real `tcp6` direct path; not every host/network has IPv6 connectivity. | The IPv6 path can be degraded or excluded; that is a valid path result, not an adapter failure. |
| No MiaoSpeed protocol | Only metric-name mapping exists; there is no remote agent or WebSocket client. | All probes run locally through the supplied dialers. |

## What a host must implement to claim a capability

| Claim | Minimum implementation |
|---|---|
| `path_catalog` | Return validated `PathInstance` values with one generation. |
| `path_stream_dial` | `DialStream` carries the requested address through the requested path; errors are real failures. |
| `path_packet_dial` | `DialPacket` returns a real `net.PacketConn` through the requested path or `ErrCapabilityUnsupported`. |
| `path_probe` | Implement `engine.PathProbe`; the generic adapter will not call it today. |
| `passive_telemetry` | Implement `engine.PassiveTelemetry` and keep active/passive samples separate. |
| `network_change` | Implement `NetworkChangeSource` with context-canceled channel closure. |
| `path_change_feed` | Implement `PathChangeSource`; alternatively let callers poll `Refresh`. |
| `selection_status` | Implement `SelectionStatusSource`; a convenience accessor is not the interface. |
| `selection_feedback` | Implement `SelectionFeedbackSink`; a local storage record is not host feedback. |
| `catalog`, `stream_dial`, `packet_dial`, `optimization`, `config_revision` | Implement the corresponding node-era interfaces; they are outside this adapter. |

Any unclaimed or unimplemented capability must fail with
`engine.ErrCapabilityUnsupported`; do not fabricate a successful result. Missing
required capabilities are recorded as `unsupported`, and a real `ErrCapabilityUnsupported`
is never a measured zero.

## References

- `engine/contract.go` — capability names and interfaces.
- `adapters/generic/generic.go` — capability copying, path validation, dial
  gate.
- `adapters/generic/session.go` — capability map for measurements, metric
  mapping, reachability derivation, persistence.
- `adapters/standalone/host.go` — reference host capabilities and direct dials.
- `measurement/defaults/registry.go` — matrix definitions and required
  capabilities.
- `measurement/netmacro/stun.go` — NAT classification conditions.
- `selection/policy.go` — built-in policy rank keys and constraints.
- `domain/observation.go` — metric states, scopes and provenance rules.
