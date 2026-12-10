# Engine Contract

The contract lives in `engine/contract.go`. It is intentionally split into small
interfaces; an adapter implements only what it can do.

## Interfaces

| Interface | Method(s) | Required for |
|---|---|---|
| `Engine` | `Identity() Identity`, `Capabilities() Capabilities` | All adapters |
| `CatalogSource` | `Snapshot(ctx) (domain.CatalogSnapshot, error)` | Measurement/scoring |
| `StreamDialer` | `DialStream(ctx, nodeID) (net.Conn, error)` | TCP/HTTP/speed/TLS measurements |
| `PacketDialer` | `DialPacket(ctx, nodeID) (net.PacketConn, error)` | UDP/STUN measurements |
| `ConfigRevision` | `ConfigRevision(ctx) (string, error)` | Change detection |
| `TargetProvider` | `Targets(ctx) ([]domain.OptimizationTarget, error)` | Optimization targets |
| `OptimizationSink` | `Current(ctx, targetID)`, `Apply(ctx, decision)` | Selection application |

`ErrCapabilityUnsupported` is the only valid way to say an adapter does not
support an operation. Faking success is forbidden.

## Node references

`DialStream`/`DialPacket` take a `domain.NodeID`, not a proxy-engine config. The
adapter maps the ID to its own object internally; Core never receives credentials.

## Selection application

`engine.SelectionDecision` is defined in `engine/contract.go` and includes the
catalog generation. The adapter must reject a decision whose generation no longer
matches its current catalog. Core also validates with
`selection.Selector.Validate` before calling `Apply`.

## Fake implementation

`engine/contract_test.go` contains a test-only fake implementing the capability
shape. It is deliberately not a production adapter and is not exported as a
usable engine.
