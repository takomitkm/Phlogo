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
Clash API from the old converter output. It measures through the measurement
group and applies the recommendation to the live Selector. A failed cycle leaves
the live group untouched (fail-open). The optional local read-only API is
loopback-only with a Bearer token. Xray is not implemented.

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

## Future daemon surface (deferred)

If a local daemon is introduced, the minimum protocol sketch is:

- `GET /v1/paths`
- `POST /v1/paths`
- `POST /v1/observe`
- `GET /v1/recommend?workload=&target=`
- `GET /v1/health` including `api_version` and `capabilities[]`

IPC security (UDS `0600` + peer credentials, Named Pipe DACL, or local HTTP with a
mandatory Bearer token) is required; `127.0.0.1` alone is not authorization. This
protocol is **not implemented** in this version.

## What is intentionally absent

No Mihomo/Xray/sing-box adapter, no Clash API/gRPC integration, no proxy config
parsing, no subscription handling, no admin UI, no remote control plane.