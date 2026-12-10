# Adapters

> 状态：当前实现
> 证据基准：working tree 2026-12-11

`adapters/` is the host-facing edge of PhlogoGnosis Core. An adapter translates a
host's path catalog, per-path dialers and optional selection applier into the
engine contract, feeds real path measurements into Core, and returns Core's
recommendation to the caller. It does not score, rank or decide: those stay in
Core.

## Directory purpose

| Path | Purpose | Status |
|---|---|---|
| `adapters/generic/` | Host-neutral adapter. `Host` is the host contract; `Adapter` implements the path engine interfaces; `Session` runs measure/recommend/apply. | Implemented |
| `adapters/standalone/` | Reference host with real direct paths (local-address and IP-family variants). Also implements the optional selection applier. | Implemented, direct paths only |
| `cmd/phlogognosis-demo/` | Runnable demo: embedded loopback scenario or JSON-configured standalone host. | Implemented |
| `examples/integrations/generic_host.go` | Minimal, compilable `generic.Host` starting point. | Implemented |
| `examples/config/local-demo.json` | Config-driven demo against a local HTTP server on `127.0.0.1:8080`. | Implemented |
| `examples/config/public-demo.json` | Config-driven demo against `https://www.gstatic.com/generate_204` with IPv4/IPv6 direct paths. | Implemented |
| `adapters/generic/generic_test.go` | Path-specific dial proof, unknown-path rejection, generation mismatch. | Implemented |
| `adapters/standalone/host_test.go` | Real bound-local-address traffic, recommendation/apply, config validation. | Implemented |

## Boundary

```text
host (proxy engine, OS router, test rig)
  │ implements generic.Host
  │ optionally implements generic.SelectionApplier
  ▼
adapters/generic ──uses──► domain, engine, measurement, selection, storage, security
  ▲
  │ engine contract
PhlogoGnosis Core (measurement, scheduler, scoring, selection, storage)
```

Rules:

1. **Adapters depend on Core, never the reverse.** Core packages (`domain`,
   `engine`, `measurement`, `selection`, `storage`, `security`) know nothing
   about `adapters/`. `engine/contract.go` defines the interfaces; the generic
   adapter imports them. Adapters are outside the Core package list in
   `docs/architecture/DEPENDENCY-BOUNDARIES.md`.
2. **The host owns path mechanics and credentials.** Core sees opaque path IDs
   and non-sensitive identity keys only.
3. **No reimplementation of scoring or selection.** The adapter calls
   `selection.DecisionEngine`; it does not rank paths itself.
4. **No silent substitution.** A path dial either uses the requested path or
   fails. There is no direct-dial fallback and no node-level dialer reused for
   every path.
5. **No fake capability.** Unsupported surfaces return
   `engine.ErrCapabilityUnsupported`; missing required capabilities are recorded
   as `unsupported`. A missing measurement is never turned into a zero or a
   success.

## What is implemented

- Host-neutral host contract: `Identity`, `Capabilities`, `Generation`,
  `Paths`, `DialStream`, `DialPacket`.
- Path catalog refresh with validation, generation binding and a diff
  (`Added`, `Removed`, `Changed`).
- Path-scoped stream and packet dialing with malformed/unknown/invalid/expired
  path rejection.
- Measurement session: `Measure` (real matrices through the path's dialers),
  `Recommend` (decision engine), `Apply` (optional host applier plus feedback
  persistence), `Refresh` (catalog + invalidation persistence), `Series`,
  `ResetSeries`, `DecisionMetric`.
- Observation ingestion for the decision contract, including reachability
  derived from loss.
- Reference standalone host: JSON config, real direct dials, optional source
  address bind, IP-family selection, recorded selection, bounded dial audit.
- Demo with an embedded loopback scenario and two JSON configurations.
- Tests that prove routing causally and prove real bound-local-address traffic.

## What is intentionally absent

| Absent item | Consequence |
|---|---|
| Host-specific code in Core | Core has no proxy-engine import and no proxy config parser. |
| Standalone `sing-box/` adapter | sing-box is controlled through the Mihomo-compatible Clash API in `adapters/mihomo`; there is no separate Go package. |
| Direct-dial fallback | A broken or unknown path surfaces an error; it is never replaced by a direct connection. |
| Node-level dialer reuse for path probes | Probes would all share one network path; the contract forbids it. |
| Fake capabilities or placeholder metrics | Missing surfaces return `ErrCapabilityUnsupported`; missing metrics stay `unknown`/`unsupported`. |
| Proxy-tunnel validation in `standalone` | Every standalone path is direct; it cannot claim tunnel end-to-end quality. |
| Passive telemetry and event feeds | The generic adapter polls `Refresh`; it does not consume `PassiveSamples`, `NetworkEvents` or `PathChanges`. |
| OS route changes | `standalone` records a selection; it does not alter system routes. |
| MiaoSpeed WebSocket protocol | Only metric-name mapping exists; Core does not speak the remote-agent protocol. |

## Documents

- [GENERIC-ADAPTER.md](GENERIC-ADAPTER.md) — host contract, lifecycle, error
  semantics, metric mapping, path-specific dial proof, minimal wiring.
- [STANDALONE-ADAPTER.md](STANDALONE-ADAPTER.md) — reference host, full config
  reference, demo phases, commands, public-demo caveats, history location.
- [ADAPTER-DEVELOPMENT.md](ADAPTER-DEVELOPMENT.md) — step-by-step guide for a new
  adapter, testing checklist and common mistakes.
- [HOST-CAPABILITY-MAPPING.md](HOST-CAPABILITY-MAPPING.md) — engine capability
  support table, MiaoSpeed-style metric mapping, scope rules and limitations.
- [SELECTION-AGENT.md](SELECTION-AGENT.md) — production selection agent for
  Mihomo, sing-box and Xray (replaces native Selector/url-test or balancer logic).

## Verify

```bash
go test ./adapters/...
go test -race ./adapters/...
go build ./...
```

The repository CI additionally runs `gofmt`, `go vet`, the full test suite and a
race build (`.github/workflows/go-verify.yml`).
