# Engine Contract

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The contract lives in `engine/contract.go`. It is split into small optional
interfaces; an adapter implements only what it can do, and
`ErrCapabilityUnsupported` is the only valid way to say "not supported". Faking
success is forbidden.

## Node-era interfaces (kept)

| Interface | Method(s) | Used for |
|---|---|---|
| `Engine` | `Identity()`, `Capabilities()` | All adapters |
| `CatalogSource` | `Snapshot(ctx) (domain.CatalogSnapshot, error)` | Node measurement |
| `StreamDialer` | `DialStream(ctx, nodeID) (net.Conn, error)` | Node TCP/HTTP/speed |
| `NetworkStreamDialer` | `DialStreamNetwork(ctx, nodeID, family)` | Per-family node probes |
| `PacketDialer` | `DialPacket(ctx, nodeID) (net.PacketConn, error)` | Node UDP/STUN |
| `ConfigRevision` | `ConfigRevision(ctx)` | Change detection |
| `TargetProvider` | `Targets(ctx)` | Node optimization targets |
| `OptimizationSink` | `Current`, `Apply(SelectionDecision)` | Node selection application |

## Path-era interfaces (additive)

| Interface | Method(s) | Semantics |
|---|---|---|
| `PathCatalog` | `Paths(ctx) ([]domain.PathInstance, error)` | Candidate paths for decisions |
| `PathStreamDialer` | `DialPathStream(ctx, pathID, network, address)` | Dial a target **through the requested path** |
| `PathPacketDialer` | `DialPathPacket(ctx, pathID, network, address)` | UDP through the requested path |
| `PathProbe` | `ProbePath(ctx, PathProbeRequest)` | Optional host-native end-to-end probe |
| `PassiveTelemetry` | `PassiveSamples(ctx) (<-chan domain.PassiveSample, error)` | Host business telemetry stream |
| `NetworkChangeSource` | `NetworkEvents(ctx)` | Interface/route/online/offline events |
| `PathChangeSource` | `PathChanges(ctx)` | Host path add/update/remove feed |
| `SelectionStatusSource` | `SelectionStatus(ctx, targetID)` | Host's actual current selection |
| `SelectionFeedbackSink` | `ReportSelection(ctx, feedback)` | Apply/switch outcome back to Core |
| `PathQUICDialer` | `DialPathQUIC(ctx, QUICProbeRequest)` | Host-owned QUIC handshake metadata (no Core QUIC library) |
| `PMTUProber` | `ProbePMTU(ctx, PMTUProbeRequest)` | Host-owned DF-capable UDP payload probe for the RFC 8899 search |
| `PowerStateSource` | `PowerState(ctx)` | Host-reported battery/radio/metered snapshot |

Capability names: `path_catalog`, `path_stream_dial`, `path_packet_dial`,
`path_probe`, `passive_telemetry`, `network_change`, `path_change_feed`,
`selection_status`, `selection_feedback`, next to the node-era
`catalog`, `stream_dial`, `packet_dial`, `optimization`, `config_revision`.
The embedded observation features use `quic_probe`, `multi_hop`, `pmtu` and
`power_state`; `icmp` is reserved for hosts that provide their own privileged ICMP
capability (Core has no raw-socket implementation).

## Hard rules

1. **No default direct dial.** Path probes must use the requested path's dialer.
   Reusing a node-level dialer for every path would send all probes over one
   network path and is not allowed.
2. **No fallback.** Unknown, malformed, invalid or expired path IDs are rejected
   (`adapters/generic` returns `ErrUnknownPath` / validation errors), never
   silently replaced by a direct connection.
3. **No fake capability.** A missing capability returns
   `ErrCapabilityUnsupported`; measurement then records `unsupported`, not a
   zero or a success.
4. **Generation binding.** Decisions and jobs carry a generation. Adapters and the
   scheduler reject stale generations (`SelectionDecision.CatalogGeneration`,
   `scheduler.SubmitPath`).
5. **Credentials stay with the host.** Dialers take opaque IDs; Core never sees
   proxy credentials or private keys.

## Selection output

Node-era `engine.SelectionDecision` carries a node ID. Path-era
`engine.PathSelectionDecision` carries the target, workload, selected path,
revision, generation, ranked set with weights, exclusion reasons, explanation and
validity window. Applying it is a separate, validated step; the host may refuse.

## Test-only fakes

`engine/contract_test.go` contains fakes implementing the capability shape and
deliberately refusing dials. They are not production adapters and are not
exported as usable engines.