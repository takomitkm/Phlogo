# Path Model

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The path model is implemented in `domain/path.go`. The existing `domain.Node`
model is unchanged and remains valid for node-level measurement; paths are an
additive decision object.

## Three layers

| Layer | Type | Role |
|---|---|---|
| Static topology | `domain.PathTemplate` | Entry interface, hops, transport |
| Decision object | `domain.PathInstance` | Template + target scope + constraints + revision + validation |
| Decision input | `domain.Observation` | One metric sample with provenance (`domain/observation.go`) |

`PathTemplate` carries an opaque `ID`/`Name`; names are not identity.
`PathInstance` embeds the resolved topology rather than referencing mutable
template state, so a decision object is immutable enough to persist and compare.

## `path_id` composition

`ComputePathFingerprint` hashes a canonical JSON material containing:

1. `entry` — `EntryInterface{Kind, Name}` (`direct`, `interface`, `host`).
2. `elements[]` — ordered `{role, hop_identity_hash}`.
3. `transport` — `{kind, attributes}`.
4. `target_scope` — endpoint / ASN+port / category.
5. `constraints` — non-empty string map.

The fingerprint is 16 bytes of SHA-256 (hex). `PathIDFromFingerprint` derives an
opaque UUIDv5 path ID, so callers can use it as a stable external key without
exposing structure. `PathInstance.Validate` recomputes the fingerprint and rejects
a tampered instance.

Consequences:

- Renaming a path or changing its host reference does **not** change the ID.
- Changing the entry interface, any hop, the transport, the target or a
  constraint **does** change the ID; history is not silently reattached.
- The same exit to a different target is a different path.

## Hops and identity

`HopDescriptor` (protocol, endpoint, engine identity key, attributes) is hashed
into `HopIdentity` with a domain-separation marker, mirroring the node identity
algorithm. `HopIdentity` excludes role, display name and external reference.
`validateHopOrder` enforces: zero hops for a pure direct entry, one hop must be
`exit`, multi-hop must start with `entry`, end with `exit`, and use `middle` in
between; duplicate hop identities are rejected.

Endpoint identity is available through `ComputeEndpointIdentity`.

## Target scope

`TargetScopeKind` has three levels:

| Kind | Fields | Use |
|---|---|---|
| `endpoint` | `Endpoint` | A concrete host/port target |
| `asn_port` | `ASN`, `Port` | A region/service dimension without pinning a host |
| `category` | `Category` | A workload-defined label (for example `web`) |

Exactly the fields required by the kind must be present; mixing fields is
rejected. `TargetScope.Canonical()` is the log-safe rendering.

## Revision, generation and validity

- `PathInstance.Revision` equals the structural fingerprint. Any structural change
  produces a new revision (and a new path ID).
- `PathInstance.Generation` is the host configuration generation in which the
  path was registered. Adapter and scheduler reject a generation mismatch.
- `ValidSince`, `LastValidatedAt`, `Validation` (`unknown`, `valid`, `invalid`,
  `expired`) and `InvalidationReason` are explicit lifecycle fields.
- Invalidation reasons (`host_reference_lost`, `path_removed`,
  `structure_changed`, `network_changed`, `probe_failed`,
  `measurement_expired`, `config_generation_changed`) are separate from quality:
  a slow path is still valid; an invalid path must not be recommended regardless
  of historical latency.

`PathSnapshot` is a versioned set of instances with `DiffPaths`
(added/removed/changed) used by the generic adapter and scheduler. `ttl <= 0`
means the snapshot does not expire by time.

## Multi-hop

Multi-hop is **modelled, not orchestrated**. The hop roles and identity rules above
allow a multi-hop host to describe a chain; this version adds:

- `domain.ComputeChainIdentity` / `PathInstance.ChainIdentity`: a stable hash over
  the ordered role+hop-identity pairs, independent of display names and external
  references;
- `domain.Provenance` fields `ChainID`, `HopLevel` (`per_hop`/`chain`), `HopIndex`,
  `HopIdentity`, `HopRole`, with validation that keeps per-hop and chain-level
  samples distinct;
- `engine.CapMultiHop` for hosts that expose a chain-level view.

The library still does **not** dial a chain, schedule per-hop probing, fail over
or reroute; the host owns all chain dialing and connection lifecycle. The
repository-internal chain test uses a fake dialer only (`testing/multihop`, build
tag `multihop`); it is not a real-network validation.

## Node vs Path

`domain.Node` is a catalog entity used by node-level measurement, `scoring`,
`selection.Selector` and `engine.CatalogSource`. A path can reference hop
identities that were derived from node-like descriptors, but the two ID spaces are
separate and neither is rewritten. Adapters choose which model to publish; a host
that only exposes nodes can still use the legacy contract, and it must not label
those results as path end-to-end.