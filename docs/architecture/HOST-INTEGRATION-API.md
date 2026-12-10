# Host Integration API

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The supported integration is an **embedded library**. The host implements a small
contract, embeds Core, and decides whether/how to apply recommendations. A local
daemon is deferred (`docs/implementation/ROADMAP.md`).

## What a host may provide

| Capability | Interface | Required for |
|---|---|---|
| Identity/capabilities | `engine.Engine` | Everything |
| Node catalog | `engine.CatalogSource` | Node-era measurement |
| Node stream/packet dial | `engine.StreamDialer`, `engine.PacketDialer` | Node-era probes |
| Config revision | `engine.ConfigRevision` | Change detection |
| Path catalog | `engine.PathCatalog` | Path decisions |
| Path stream/packet dial | `engine.PathStreamDialer`, `engine.PathPacketDialer` | Path probes |
| Native end-to-end probe | `engine.PathProbe` | Optional, higher-fidelity path data |
| Passive telemetry | `engine.PassiveTelemetry` | Optional context/constraints |
| Network change feed | `engine.NetworkChangeSource` | Invalidation |
| Path change feed | `engine.PathChangeSource` | Invalidation |
| Selection status | `engine.SelectionStatusSource` | Truthful current state |
| Selection feedback | `engine.SelectionFeedbackSink` | Switch failure reporting |

None of these is mandatory except the base identity/capability surface and the
interfaces needed for the operations the host actually calls.

## Production selection agent

`cmd/phlogognosis-agent` is the first production integration. For Mihomo it
derives a dedicated measurement Selector group and SOCKS listener from a real
YAML; for sing-box it derives live/measure selectors, two SOCKS inbounds and a
Clash API from the old converter output; for Xray it derives per-node SOCKS
measurement inbounds, a live SOCKS balancer and the `RoutingService` API from the
old converter's `v2ray` URI list, then applies the choice with `xray api bo`.
Each agent measures through the dedicated measurement surface and applies the
recommendation to the live selection. A failed cycle leaves the live selection
untouched (fail-open).

The optional local API (`internal/agentapi`) is loopback-only with a Bearer
token. It exposes `GET /v1/health`, `GET /v1/paths`, `GET /v1/recommend` and
`POST /v1/observe` (host-pushed observations/passive samples). `POST /v1/paths`
is not applicable to agent mode because the path catalog is derived from the host
configuration; embedded hosts register paths through the generic Host contract.

## Embedded flow

```text
host.New PathInstances (same generation)
        │
        ▼
generic.New(host) ──► Adapter.Refresh ──► validated PathSnapshot + diff
        │
        ▼
generic.NewSession(adapter, executor, decisionEngine)
        │
        ├── Session.Measure(ctx, pathID, matrices, params)   (real probes)
        ├── Session.Recommend(ctx, workload)                 (decision)
        └── Session.Apply(ctx, rec)                          (optional host apply)
```

- The host must route `DialStream`/`DialPacket` through the requested path. A host
  that ignores the path ID fails the causal adapter tests.
- The host must report one generation and build every path with that generation.
- `Session.Measure` rejects unknown paths and never falls back to direct dialing.
- `Session.Recommend` produces `selection.Recommendation` with ordered paths,
  weights, exclusion reasons and validity.
- `Session.Apply` uses the optional `generic.SelectionApplier`. The reference host
  records the selection only; it does not change OS routes.

## Config generation and invalidation

- A generation change invalidates jobs/decisions bound to the old generation.
- Removed paths are reported by `Refresh` (`domain.PathDiff.Removed`) and stored
  with `ValidationInvalid` + `InvalidationPathRemoved`.
- Network changes can be mapped to `domain.InvalidationNetworkChanged`; the host
  may also let observation age expire results.
- Old observations are bounded by `DecisionConfig.MaxAge` and policy `MaxAge`
  (the tighter bound wins).

## Fail-open requirement

A host must be able to continue forwarding traffic if PhlogoGnosis is unavailable or
returns no recommendation. Core never owns the data plane, so the host's default
path/selection must remain usable; recommendation failure is not a traffic outage.

## Agent local API and future daemon surface

The production agents expose `internal/agentapi` on loopback with a mandatory
Bearer token: `GET /v1/health`, `GET /v1/paths`, `GET /v1/recommend` and
`POST /v1/observe`. It is an agent-scoped control surface, not a shared daemon;
`POST /v1/paths` is not applicable because agent paths are derived from host
configuration.

If a shared local daemon is introduced, the broader protocol sketch is:

- `GET /v1/paths`
- `POST /v1/paths` (host registration)
- `POST /v1/observe`
- `GET /v1/recommend?workload=&target=`
- `GET /v1/health` including `api_version` and `capabilities[]`

IPC security (UDS `0600` + peer credentials, Named Pipe DACL, or local HTTP with a
mandatory Bearer token) is required; `127.0.0.1` alone is not authorization. The
shared daemon / UDS / Named Pipe part remains deferred.

## What is intentionally absent

No proxy config parser in Core, no subscription handling, no admin UI, no remote
control plane, no shared daemon or UDS/Named Pipe.