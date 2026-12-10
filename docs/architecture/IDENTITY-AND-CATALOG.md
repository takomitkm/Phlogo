# Identity and Catalog

## Identity algorithm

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

with SHA-256 and takes the first 16 bytes as lowercase hex. Version is
`IdentityVersion1`.

Why an adapter identity key: Core does not see credentials, but credentials do
affect node identity. The adapter must provide a stable token representing them
(for example a hash over its credential-bearing config), never the credential
itself.

## Node ID

`domain.NodeIDFromIdentity` derives `uuid.NewSHA1(uuid.NameSpaceOID, identity.Hash)`.
Renaming a node or changing its source does not change its node ID.

## Catalog snapshots

- Every snapshot has a non-zero `Generation` and optional `Revision`.
- `ExpiresAt` is set from a TTL; `Expired(now)` makes stale snapshots visible.
- `DiffCatalog` reports `Added`, `Removed`, `Changed` by identity/attributes, not
  by display name.
- A generation change invalidates old measurement results and old selection
  decisions; see [LIFECYCLE-AND-CONSISTENCY.md](LIFECYCLE-AND-CONSISTENCY.md).

## Target identity

`domain.OptimizationTarget.Candidates` contains `NodeID`s of the same snapshot.
A decision must reference a node from that candidate set and the same catalog
generation; `selection.Selector.Validate` enforces this.
