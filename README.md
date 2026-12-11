New in https://github.com/takomitkm/PhlogoGnosis

<p align="center">
  <img src="assets/phlogognosis.png" alt="PhlogoGnosis" width="480">
</p>

# PhlogoGnosis

> **Universal Network Path Measurement and Optimization Backend**
>
> PhlogoGnosis is an engine-independent core for network path measurement, scoring and
> path selection. A host supplies candidate paths and path-aware dialers; PhlogoGnosis
> measures through them, decides explainably, and returns an ordered set with
> weights and reasons. PhlogoGnosis never carries user traffic.

## What is implemented

- **Path domain model** — `PathTemplate` / `PathInstance` / `Hop` / `TargetScope`
  with structural identity, revisions, generations and validation lifecycle
  (`domain/path.go`).
- **Observation model** — `measured` / `zero` / `unknown` / `failed` /
  `unsupported`, mandatory provenance and measurement scope
  (`domain/observation.go`).
- **Engine Contract** — small optional node-era and path-era interfaces in
  `engine/`; unsupported capabilities return `ErrCapabilityUnsupported`.
- **Measurement** — Matrix/Macro execution with shared macro runs, real HTTP,
  bounded throughput, UDP/STUN/NAT classification, GeoIP, IP stack and a
  restricted arithmetic script DSL (`measurement/`).
- **Scheduler** — heavy/light budgets, per-path concurrency, retries, cancellation,
  periodic/adaptive/lazy/idle probing and generation checks (`scheduler/`).
- **Storage** — local JSON runs, path metadata, recommendations and feedback
  (`storage/`).
- **Decision engine** — hard constraints → confidence/exploration → workload
  lexicographic ranking → relative hysteresis/dwell/cooldown/confirmations →
  failure degradation and recovery → Top-N + weights + reasons
  (`selection/`). The audited `ewma-v1` profile remains frozen and is not a
  real-time ranking key.
- **Adapters** — `adapters/generic` (host-neutral) and `adapters/standalone`
  (reference direct-path host); `cmd/phlogognosis-demo` is runnable.

## Quick start

```bash
# Build and test
gofmt -l .
go vet ./...
go build ./...
go test ./...
go test -race ./...

# Embedded loopback demo: real sockets, server-side delay/drop phases,
# shows initial selection, confirmed switch, failover and recovery.
go run ./cmd/phlogognosis-demo -local

# Config-driven demo against a local HTTP server
python -m http.server 8080 &
go run ./cmd/phlogognosis-demo -config examples/config/local-demo.json

# Public-network demo (direct paths only)
go run ./cmd/phlogognosis-demo -config examples/config/public-demo.json
```

The demo validates **direct paths only**. It does not claim proxy-tunnel
end-to-end quality, and it never fakes a measurement with fixed latency or random
data.

## Real proxy validation

`cmd/phlogo-e2e` validates Phlogo against a real proxy core. Given a real Mihomo
YAML, it derives a minimal isolated config, starts Mihomo, switches a Selector
group to one real node per path, measures through the mixed-port SOCKS5 listener,
probes the public exit IP and writes JSON evidence. It restores the original
selection and never touches a running user instance.

```bash
go run ./cmd/phlogo-e2e -spawn ./mihomo -config /path/to/real-mihomo.yaml   -group <selector-group> -nodes 6 -workload general_vpn   -url https://www.gstatic.com/generate_204 -out evidence.json
```

GitHub Actions builds Linux/Windows binaries plus matching Mihomo, sing-box and
Xray releases (`.github/workflows/e2e-build.yml`). School-machine runs through the
user's real Mihomo config are recorded in
[E2E-REAL-PROXY.md](docs/implementation/E2E-REAL-PROXY.md): Mihomo, sing-box and
Xray (converted with the old Sub-Store sidecar), six real nodes each, distinct
public exits versus direct egress, and lowest-RTT recommendations.

`cmd/phlogognosis-agent` goes one step further: it replaces a Mihomo or sing-box
Selector group's native choice, or an Xray balancer's choice. Probing runs through
a dedicated measurement group/surface, so live traffic is not disturbed; only the
final recommendation is applied to the live selection. See
[SELECTION-AGENT.md](docs/adapters/SELECTION-AGENT.md).

## Status and scope

- **Production adapters exist for Mihomo, sing-box and Xray** in
  `adapters/mihomo`/`adapters/xray` + `cmd/phlogognosis-agent`; Core does not
  import any engine-specific dependency.
- **The library requires no root, `CAP_NET_RAW`, netns, `tc`/netem or kernel
  sysctl changes.** Privileged test tools live under `testing/` behind build tags
  and are never required at runtime.
- No proxy configuration parser, no MiaoSpeed WebSocket protocol, no admin API, no
  PostgreSQL/Redis/message queue, no shared daemon (the agents expose a loopback
  API only).
- IPv6 STUN classification reports `ipv4`/`ipv6`, `no_nat`/`nat66`/`unknown` and
  never guesses without an alternate endpoint; deployment evidence is in
  `docs/evidence/04/`. QUIC handshake probing consumes a host-injected
  `PathQUICDialer` (no quic-go dependency in Core); missing host capability is
  `unsupported`. Path-MTU discovery is an embedded RFC 8899-style UDP payload
  search over a host-injected `PMTUProber`; the privileged ICMP raw-socket part
  stays deferred. Multi-hop orchestration (provenance only), connection
  migration, MPTCP and a script sandbox are deferred; see
  [ROADMAP](docs/implementation/ROADMAP.md).

## Write your own adapter

1. Implement `generic.Host`: identity/capabilities, one generation, paths, and
   `DialStream`/`DialPacket` that really route through the requested path.
2. Build `generic.Adapter` and `generic.Session` with a matrix executor and a
   `selection.DecisionEngine`.
3. Measure per path, call `Recommend`, and return/apply the recommendation.
4. Optionally implement `generic.SelectionApplier` and report feedback.

Start from [`examples/integrations/generic_host.go`](examples/integrations/generic_host.go)
and the adapter docs in [`docs/adapters/`](docs/adapters/README.md).

## Documentation

- [Architecture index](docs/architecture/README.md)
- [Path model](docs/architecture/PATH-MODEL.md) ·
  [Decision engine](docs/architecture/DECISION-ENGINE.md) ·
  [Measurement engine](docs/architecture/MEASUREMENT-ENGINE.md) ·
  [Security](docs/architecture/SECURITY.md)
- [Adapter development](docs/adapters/ADAPTER-DEVELOPMENT.md)
- [Implementation report](docs/implementation/IMPLEMENTATION-REPORT.md)
- [Third-party inventory](docs/THIRD_PARTY.md)
- Historical records: [Rust trim](docs/refactor/) · [Rust→Go port](docs/golang-port/) · [Legacy product](docs/archive/) · [Research notes](docs/research/). These records predate the rename and refer to the project as `Phlogo`.

## License

GNU Affero General Public License v3.0 (AGPL-3.0), see [LICENSE](LICENSE).
