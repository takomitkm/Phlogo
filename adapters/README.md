# adapters/

Adapters are the boundary between Phlogo Core and a host. They translate host
paths into the engine contract, dial through the **requested** path, feed
observations into Core and return recommendations. They do not reimplement
scoring or selection, and Core never imports this directory.

This repository ships two adapters and no host-specific ones:

| Directory | Purpose |
|---|---|
| `generic/` | Host-neutral adapter: a host supplies a path catalog, per-path dialers and an optional selection applier. |
| `standalone/` | Reference host with real direct paths (local-address and IP-family variants). Used by `cmd/phlogognosis-demo`. |

There is intentionally **no** `mihomo/`, `xray/` or `sing-box/` directory. Those
hosts are out of scope for this version; creating empty shells would imply
integration that does not exist.

## Minimal integration

1. Implement `generic.Host`:
   - `Identity`, `Capabilities`, `Generation`
   - `Paths` returning `domain.PathInstance` values with the same generation
   - `DialStream(ctx, pathID, network, address)` and `DialPacket(...)` that route
     through the requested path. Never fall back to direct dialing.
2. Optionally implement `generic.SelectionApplier` to apply a recommendation.
3. Build a `generic.Adapter`, then a `generic.Session` with an executor and a
   `selection.DecisionEngine`.
4. Call `Session.Measure` per path, then `Session.Recommend` for a workload, then
   `Session.Apply` (or return the recommendation to the host).

`examples/integrations/generic_host.go` is a compilable starting point.

## Testing

The adapter tests prove path routing causally: the same probe URL reaches two
different local servers because each path dials its own target. A host that
ignores the path ID fails those tests. See `generic/generic_test.go` and
`standalone/host_test.go`.

## Documents

- `docs/adapters/README.md` — overview and boundary
- `docs/adapters/GENERIC-ADAPTER.md` — host contract and wiring
- `docs/adapters/STANDALONE-ADAPTER.md` — reference host and demo
- `docs/adapters/ADAPTER-DEVELOPMENT.md` — how to write a new adapter
- `docs/adapters/HOST-CAPABILITY-MAPPING.md` — capability mapping and limits