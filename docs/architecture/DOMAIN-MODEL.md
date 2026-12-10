# Domain Model

The domain package (`domain/`) is Phlogo-owned and engine-independent.

## Types

- `Protocol` — coarse category (`http`, `socks5`, `vmess`, `vless`, `trojan`,
  `shadowsocks`, `hysteria2`, `tuic`, `wireguard`, `other`). It is not an
  engine's protocol type.
- `Endpoint` — `Host` + `Port`.
- `NodeID` — internal stable ID derived from the identity hash (UUID v5), not an
  engine ID.
- `Identity` — `Hash` + `IdentityVersion`.
- `Node` — internal ID, identity, external reference, display name, protocol,
  endpoint, attributes, source, generation, timestamps.
- `CatalogSnapshot` — engine name, generation, revision, creation/expiry, nodes.
- `OptimizationTarget` — target ID, candidate node IDs, strategy, generation.
- `NodeHealth`, `NodeState` (state types used by scoring/selection inputs).

## Invariants

- Display name and source metadata are never identity.
- Different credentials or connection-affecting attributes must produce different
  identity; adapters supply a non-sensitive `IdentityKey`.
- `Node.Validate` checks that `NodeID == NodeIDFromIdentity(Identity)`.
- Snapshot node IDs are unique; `DiffCatalog` compares identity/attributes and
  reports added/removed/changed.

## Non-goals

The old `NormalizedNode`/credential/proxy-config model is intentionally removed.
Proxy configuration parsing belongs to future adapters, not Core.
