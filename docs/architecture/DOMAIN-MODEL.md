# Domain Model

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The domain package (`domain/`) is PhlogoGnosis-owned and engine-independent.

## Node model (unchanged)

- `Protocol` — coarse category (`http`, `socks5`, `vmess`, `vless`, `trojan`,
  `shadowsocks`, `hysteria2`, `tuic`, `wireguard`, `other`).
- `Endpoint` — `Host` + `Port`.
- `NodeID` — internal stable UUIDv5 derived from the identity hash.
- `Identity` — `Hash` + `IdentityVersion`.
- `Node` — internal ID, identity, external reference, display name, protocol,
  endpoint, attributes, source, generation, timestamps.
- `CatalogSnapshot` / `DiffCatalog` — versioned node catalog.
- `OptimizationTarget` — node-era target with candidate node IDs.
- `NodeState` / `Health` — persisted node health snapshot.

Node invariants: display name/source are not identity; a non-sensitive
`IdentityKey` is required; `Node.Validate` checks `NodeID ==
NodeIDFromIdentity(Identity)`; snapshot node IDs are unique.

## Path model (additive)

`domain/path.go` defines the decision object; see `PATH-MODEL.md`.

- `EntryInterface` — `direct` / named `interface` / opaque `host` entry.
- `Hop` — role (`entry`/`middle`/`exit`), `HopIdentity`, protocol, endpoint,
  external reference, display name, attributes.
- `Transport` — kind plus non-sensitive attributes.
- `TargetScope` — `endpoint`, `asn_port` or `category`.
- `PathConstraints` — string map participating in identity.
- `PathTemplate` — static topology (ID, name, entry, hops, transport).
- `PathInstance` — template + target + constraints, with `PathID`, fingerprint,
  revision, host generation, capabilities, validity lifecycle.
- `PathSnapshot` / `DiffPaths` — versioned path catalog.

`PathID` is an opaque UUID derived from the structural fingerprint; a rename does
not change it, a structural change does.

## Observation model

`domain/observation.go`:

- `MetricState` — `measured`, `zero`, `unknown`, `failed`, `unsupported`.
  `hasValue()` is true only for measured/zero. Zero is a real measured value;
  missing data is never encoded as `0`.
- `MeasurementScope` — `node_connectivity`, `node_entry`, `node_exit`,
  `path_end_to_end`, `application`. End-to-end/application observations must name
  a path ID.
- `MeasurementSource` — `active_probe`, `host_probe`, `passive_telemetry`,
  `remote_observer`. Passive samples never masquerade as active probes.
- `Provenance` — path ID/revision, measurement type, target, protocol, probe
  method, source, observer, interface, local/remote addresses, scope.
  Addresses must be redacted before display (`observability/redact`).
- `Observation` — metric, state, value pointer, unit, timestamp, confidence,
  valid-until, stale flag, reasons, provenance.
  `Validate` enforces state/value agreement and path ID presence for end-to-end.
- `PassiveSample` — host telemetry with `DemandActive`; no-demand low throughput
  must not be judged as a bad path.
- `NetworkEvent`, `PathChange` — host notifications.

## Workload

`domain/observation.go` defines `online_game`, `game_udp`, `voice`,
`voice_video`, `video`, `streaming`, `download`, `web`, `general_vpn`. Policy
behavior is not in the domain type: it lives in `selection/policy.go`, where
callers may register custom workloads.

## Invariants and non-goals

- Unknown is not zero, unmeasured is not healthy, node latency is not end-to-end
  path latency.
- Credentials and private keys never enter this package.
- The old `NormalizedNode`/credential/proxy-config model stays removed; proxy
  config parsing belongs to adapters.