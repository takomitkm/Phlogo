# Identity and Catalog

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Node identity algorithm

`domain.ComputeIdentity` hashes a canonical JSON object:

```json
{
  "protocol": "trojan",
  "host": "node.example",
  "port": 443,
  "identity_key": "<adapter-supplied stable non-sensitive key>",
  "attributes": {"cipher": "aes-256-gcm"}
}
```

SHA-256, first 16 bytes as lowercase hex. Version is `IdentityVersion1`.
Display name, external reference and source are excluded. The adapter's
`IdentityKey` must be stable and non-sensitive (for example a hash over its
credential-bearing config); raw credentials never enter Core.

## Node ID

`domain.NodeIDFromIdentity` derives `uuid.NewSHA1(uuid.NameSpaceOID, identity.Hash)`.
Renaming a node or changing its source does not change its node ID.

## Path identity

`domain/path.go` mirrors the same discipline:

- `ComputeHopIdentity` hashes protocol, endpoint, identity key and attributes with
  a domain-separation marker; role/name/reference are excluded.
- `ComputeEndpointIdentity` hashes a host/port pair.
- `ComputePathFingerprint` hashes entry interface, ordered hop identities, transport
  (kind + attributes), target scope and constraints.
- `PathIDFromFingerprint` derives an opaque UUIDv5 from the fingerprint.

Renaming a path or changing its host reference does not change `PathID`; changing
the entry, a hop, the transport, the target or a constraint does. The same exit to
a different target is a different path. There is no cross-type collision between
node and hop hashes because the hop material includes a `kind` marker.

## Catalog and path snapshots

- `CatalogSnapshot`: non-zero generation, optional revision, TTL/expiry,
  `DiffCatalog` over node identity/attributes.
- `PathSnapshot`: same shape for paths, `DiffPaths` over path ID/revision/
  generation/validation. A `ttl <= 0` snapshot does not expire by time.
- A generation change invalidates old jobs/results/decisions. Path generation must
  equal the host/snapshot generation (`adapters/generic.Refresh`,
  `scheduler.SubmitPath`).

## Target identity

`domain.OptimizationTarget` (node era) carries candidate `NodeID`s of one
snapshot; `selection.Selector.Validate` enforces membership and generation.
Path decisions carry `TargetScope` inside the path identity and a decision
generation in `selection.Recommendation`; a stale generation is rejected.

## Credentials

Neither the node identity material nor the path identity material contains a
credential. Adapters resolve credentials internally and hand Core only opaque IDs
and non-sensitive identity keys.