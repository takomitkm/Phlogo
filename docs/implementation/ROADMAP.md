# Implementation Roadmap

> 状态：当前实现
> 证据基准：working tree 2026-12-11（功能 tip `b486181` + 后续文档/测试）

This document separates what is present in the working tree from what is
deferred. Every deferred item is a plan, not an implemented capability. Where a
statement depends on code, the file or symbol is cited; no benchmark or
capability number is invented.

## 1. What is implemented now

### 1.1 Path model — `domain/path.go`, `domain/observation.go`

Implemented and covered by `domain/path_test.go`:

- **Static topology**: `PathTemplate` (ID, name, entry interface, ordered hops,
  transport). Names are not identity.
- **Decision object**: `PathInstance` binding template, `TargetScope`,
  `PathConstraints`, fingerprint/revision, generation, capabilities, validation
  lifecycle (`unknown` / `valid` / `invalid` / `expired`) and an explicit
  `InvalidationReason`.
- **Hop model**: `Hop`, `HopDescriptor`, `ComputeHopIdentity` with a distinct
  domain-separation marker; `EntryInterfaceKind` (`direct`, `interface`, `host`);
  `HopRole` (`entry`, `middle`, `exit`) with order validation; duplicate hop
  identities are rejected.
- **Path identity**: `ComputePathFingerprint` hashes canonical JSON material of
  entry + ordered hop identities + transport + target scope + constraints;
  `PathIDFromFingerprint` derives an opaque UUIDv5 `PathID`. Renames and host
  references do not change the ID; entry, hops, transport, target or constraints
  do.
- **Target scope**: `endpoint`, `asn_port`, `category`; exactly the fields
  required by the kind must be present; `Canonical()` is the log-safe rendering.
- **Snapshots and diffs**: `PathSnapshot` (host, generation, revision, created/expiry,
  paths), `NewPathSnapshot` (unique IDs), `Get`, `ByID`, `Expired`, and
  `DiffPaths` (added/removed/changed by identity, revision, generation,
  validation and constraints; renames ignored).
- **Observation model**: `MetricState` with `measured`, `zero`, `unknown`,
  `failed`, `unsupported`; `MeasurementScope`; `MeasurementSource`;
  `Provenance` (path/revision/metric/target/protocol/source/observer/scope, with
  optional addresses that must be redacted); `Observation` with state/value
  invariants, confidence, validity and freshness; `PassiveSample` carrying
  `DemandActive` context (low throughput must not be treated as a bad path when
  there is no real demand); `NetworkEvent`; `PathChange`.
- **Workloads**: built-ins `online_game`, `game_udp`, `voice`, `voice_video`,
  `video`, `streaming`, `download`, `web`, `general_vpn`; `ParseWorkload`
  rejects unknown built-ins by design, while custom workloads are supported
  through policy registration.

### 1.2 Decision layer — `selection/policy.go`, `selection/decision.go`

Implemented and covered by `selection/decision_test.go`:

- **Workload policies as data**: `WorkloadPolicy` = hard `Constraint`s
  (`min`, `max`, `present`, `transport`), ordered `RankKey`s
  (`metric`, `direction`, `aggregation`), confidence/age/Top-N/TTL and optional
  weight metric. `PolicyRegistry` holds built-ins and accepts custom policies.
  Built-in policy table is documented in `docs/architecture/DECISION-ENGINE.md`.
- **Five-stage pipeline** in `DecisionEngine.Decide`:
  1. path validation, generation match and runtime health (hard constraints;
     every exclusion carries reasons);
  2. confidence gate (low-confidence candidates go to a bounded exploration set;
     cold start without a verified candidate is `Provisional`);
  3. lexicographic ranking over the policy's rank keys (missing values sort after
     present values; ties break by path ID);
  4. stability: relative hysteresis on the first differing rank key, `MinDwell`,
     `Cooldown`, and a confirmation quorum;
  5. failure/recovery: `FailureThreshold` degrades a path, `RecoveryThreshold`
     consecutive successes restore it; failover is immediate when the current
     path becomes ineligible.
- **Explainable output**: `Recommendation` carries selected/ranked/exploration
  paths, `ExcludedPath` reasons, `MissingMetrics`, confidence, data freshness,
  policy ID, previous path, decision validity and re-evaluation conditions;
  `RankedPath` carries the rank key values, weights and reasons.
- **`ewma-v1` is explanation only**: `PathCandidate.LongTerm` is carried into
  `RankedPath.LongTerm` but is never a real-time ranking key; this is asserted by
  `TestEWMAProfileDoesNotAffectRanking`.
- **Legacy selector unchanged**: `selection.Selector` remains for node-era
  callers (`selection/selection.go`, `selection/selection_test.go`).

### 1.3 Runtime, adapters and demo

- **Engine contract** (`engine/contract.go`): node-era `Engine`,
  `CatalogSource`, `StreamDialer`, `PacketDialer`, `NetworkStreamDialer`,
  `ConfigRevision`, `TargetProvider`, `OptimizationSink`; path-era
  `PathCatalog`, `PathStreamDialer`, `PathPacketDialer`, `PathProbe`,
  `PassiveTelemetry`, `NetworkChangeSource`, `PathChangeSource`,
  `SelectionStatusSource`, `SelectionFeedbackSink`; unsupported capabilities
  return `ErrCapabilityUnsupported`, never a fake success.
- **`adapters/generic`**: `Host` (identity, capabilities, generation, paths,
  path-aware stream/packet dialers) and `Session` (measure a path, ingest
  observations, build candidates, recommend, apply feedback, refresh/diff and
  persist path metadata). It also consumes passive telemetry and network/path
  change feeds; passive data stays under separate `passive.*` names. Unknown
  paths are rejected; there is no direct-dial fallback.
- **`adapters/mihomo` + `adapters/xray` + `cmd/phlogognosis-agent`**: production
  selection agents. They measure a dedicated measurement surface through
  per-path SOCKS listeners and apply the recommendation to the live Selector
  (Mihomo/sing-box via the Clash API) or Xray balancer (`xray api bo`). Mihomo
  derives the measurement group/listener from a real YAML; sing-box uses
  `-derive-singbox` on the old converter output; Xray uses `-derive-xray` on the
  converter's `v2ray` URI list (per-node SOCKS inbounds + live balancer). Fail-open:
  a failed cycle never changes the live selection.
- **`adapters/standalone`**: reference host that builds real direct paths,
  optionally bound to a local IP and `tcp`/`tcp4`/`tcp6` family, with a dial audit
  trail and recorded selection. It never claims proxy-tunnel validation.
- **`cmd/phlogognosis-demo`**: runnable demo (`-local` embedded loopback scenario and
  `-config` example files); every probe opens a real socket through the selected
  direct path, with server-side delay/drop phases.
- **Scheduler** (`scheduler/scheduler.go`, `scheduler/periodic.go`): heavy/light
  budgets, per-path/per-node semaphores, retries, cancellation, progress,
  generation checks, `WaitIdle`, `Close`, adaptive periodic intervals, lazy
  probing via `FreshFor`, idle suspension via `SetDemand`/`IdleTimeout`, and
  `Trigger`.
- **Measurement** (`measurement/`): Matrix/Macro registry and executor with
  shared macro execution, four-state results and provenance, rolling global/per
  path byte `Budget`, net macros (HTTP/speed/UDP/STUN/GeoIP/IP stack), UDP burst
  probes with loss sequence, and restricted arithmetic `scriptmacro`.
- **Security** (`security/guard.go`): target policy (allow/deny hosts, ports,
  CIDRs), metadata CIDR denial, DNS-rebinding check by validating every resolved
  address and dialing only a validated IP literal.
- **Storage** (`storage/store.go`, `storage/records.go`): atomic JSON store for
  runs, path records, recommendation records and feedback records, with
  retention and trend queries.
- **Config** (`config/config.go`): JSON config with defaults, validation, security
  policy conversion, budget/retention/decision fields.

### 1.4 Real-proxy validation harness — `cmd/phlogo-e2e` (2026-12-11)

Implemented and exercised on the school machine with the user's real Mihomo YAML:

- derive a minimal isolated Mihomo config (real proxies/groups preserved, TUN/DNS/
  original ports dropped), start it on dedicated ports and restore the original
  Selector after the run;
- switch the Selector group per path, dial through the mixed-port SOCKS5 listener,
  measure the standard matrices with end-to-end provenance, and probe the public
  exit IP;
- emit `phlogo-e2e/v1` JSON evidence with node labels, states, values, exit IPs and
  the recommendation;
- `cmd/phlogo-e2e/e2e_test.go` covers config derivation, SOCKS5 CONNECT, API
  selection verification and evidence masking;
- `.github/workflows/e2e-build.yml` builds Linux/Windows binaries and bundles a
  matching Mihomo release.

The authoritative run used the Actions-built artifact for commit `b046512` and the
bundled Mihomo v1.19.34: six real nodes, direct egress `183.11.219.30`, six distinct
proxy exits, and a lowest-p50 recommendation. Details are in
`docs/implementation/E2E-REAL-PROXY.md`.

sing-box was also tested: the old Sub-Store sidecar (commit `44341ec`) converted
the same real YAML, `-build-singbox` wrapped the outbounds into a runnable config
with one SOCKS inbound per node, and the school machine measured six sing-box
paths (tool `8254760`, sing-box v1.14.8).

Xray was tested from the same sidecar's `v2ray` target: `-derive-xray` built six
per-node SOCKS measurement inbounds plus a live balancer, and the school run
(Actions bundle commit `70ee5f9`, Xray v26.11.9) measured six VLESS nodes,
selected node-03, applied the balancer override, and observed live egress
`85.234.83.223` through the live SOCKS port.

### 1.5 Demonstrated behavior (real run, not a claim)

The following was executed in WSL2 on 2026-12-11:

```text
go run ./cmd/phlogognosis-demo -local -cycles 20 -interval 350ms
```

Observed output (abridged; full run is reproducible with the command):

- Cycle 1: initial selection of `loopback-b` (`reason: initial selection: best
  eligible candidate`).
- Cycle 10: switch to `loopback-a` after `86.5% relative gain and 2
  confirmations`.
- Cycle 13: failover to `loopback-b` (`reason: failover: current path became
  ineligible`) after `loopback-a` produced two failed measurement passes; the
  excluded reason was `path degraded: 2 failures and 0/2 recovery successes`.
- Cycle 18: recovery switch back to `loopback-a` after `86.3% relative gain and 2
  confirmations`.
- The run reported `measurement dials: 80 (all through the configured direct
  paths)`.

Scope limit: this demonstrates direct loopback paths against local HTTP servers.
It does not validate a proxy tunnel, Mihomo/Xray/sing-box behavior, or any
kernel-level network emulation.

## 2. DEFER list with trigger conditions

Rows below where the embedded part is now implemented carry an explicit note;
the remaining deferred part (privileged host capability, real deployment or
orchestration) is still not implemented. They are ordered by the dependency that
would have to exist first.

| Deferred item | Current state / reason | Trigger to start |
|---|---|---|
| Local daemon + IPC | Core is an embedded library. The production agents expose a small loopback HTTP API (`internal/agentapi`: health/paths/recommend/observe), but there is no shared multi-consumer daemon, UDS or Named Pipe. | More than one local consumer needs a shared selection, or the host requires process isolation. The minimal HTTP surface in §3 is the starting point; fail-open is mandatory. |
| Automated netem scenarios | Repository-internal test tool implemented: `testing/netem` (`-tags netem`, Linux) applies `tc netem` on loopback for steady/loss/delay/jitter/correlated-loss/rate scenarios, asserts observable loss/RTT, and cleans the qdisc. It skips when root/`tc`/`sch_netem` is unavailable. CI has an optional non-blocking `netem.yml` workflow; default `go test ./...` never needs root or `tc`. | Runner provides root + `tc` + `sch_netem`; see `docs/evidence/02/`. It is not a product capability. |
| QUIC handshake probing | Implemented as a host-injected capability: `engine.PathQUICDialer` + `CapQUICProbe`, and the `quic_probe` macro consumes host-reported handshake metadata (success, duration, 0-RTT, version, Retry) and maps typed failures (blocked/timeout/certificate/version/other) to `failed` with an explicit reason. Core adds **no** quic-go dependency and never opens a QUIC socket; a missing host dialer is `unsupported`. Optional self-contained quic-go build tag is **not** implemented (dependency deferred). Tests use a fake host dialer. | A host that actually owns a QUIC stack exposes path-level handshake metadata; real handshake validation is an operator-run check on that host. |
| IPv6 STUN / NAT classification | IPv6 XOR-MAPPED-ADDRESS parsing was already present. The working tree now reports `stun.ip_family` and an IPv6 NAT class (`no_nat` / `nat66` / `unknown`) only when primary+alternate bindings succeed and the local source address is known; without an alternate endpoint both the RFC 5780 NAT type and the IPv6 class stay `unknown`. Offline IPv6 loopback tests cover decode, no-NAT, NAT66, missing-alternate and timeout paths (`measurement/netmacro/stun_test.go`); a real IPv6 deployment check is built with `-tags ipv6` (`testing/stun/ipv6_test.go`) and recorded in `docs/evidence/04/`. | Product needs IPv6 NAT classification and a real IPv6 STUN server pair with an alternate endpoint is available. Until then the deployment validation remains an operator-run check; the code never guesses. |
| ICMP / path-MTU discovery | Implemented embedded part: RFC 8899-style UDP payload PMTU search (`measurement/pmtu`) over a host-injected `engine.PMTUProber`; `CapPMTU` is separate from `CapICMP`. Filtered/silent probes and budgets produce `unknown`, never a guessed MTU. The privileged ICMP raw-socket part is **deferred**; Core never opens raw sockets and has no default ICMP capability. | A host supplies a DF-capable datagram probe for PMTU. The ICMP/raw-socket part starts only if a host provides its own privileged ICMP capability. |
| Script sandbox / WASM | `measurement/scriptmacro` is a restricted arithmetic DSL with step/output/nesting limits; it is not a general-purpose language sandbox. | Untrusted user-authored measurement scripts must run. A sandbox or WASM runtime would need resource limits, determinism and an explicit capability boundary. |
| PQC | Core contains no transport cryptography and no post-quantum KEM/signature implementation. | An engine requires post-quantum TLS/handshake support, or a product requirement makes it mandatory. It belongs to the transport/host layer, not the measurement core. |
| Multi-hop orchestration | Per-hop provenance and chain identity are implemented: `domain.ComputeChainIdentity`/`PathInstance.ChainIdentity`, `Provenance.ChainID/HopLevel/HopIndex/HopIdentity/HopRole`, `CapMultiHop`, and a repository-internal fake-dialer chain test (`testing/multihop`, tag `multihop`). The library still does **not** implement chain-level dialing, failover or rerouting; the host owns dialing. | A host exposes multi-hop chains and the decision layer must reason about hop-level health. The first step (provenance + chain identity + fake-dialer test) is done; real chain dialing stays host-owned. |
| MPTCP | Repository-internal verification tool implemented: `testing/mptcp` (`-tags mptcp`, Linux) checks `net.mptcp.enabled`, creates `IPPROTO_MPTCP` sockets, verifies the loopback data path and `ss -M` visibility; it skips when the kernel/sysctl/`ss` is unavailable. No MPTCP scheduler, aggregation or product capability exists. | Host exposes MPTCP and the deployment platform supports it; real dual-path validation is an operator-run internal check. |
| Connection migration | No connection lifecycle or QUIC migration control exists. Decisions are per measurement cycle, not per live connection. | A QUIC-capable host exposes migration and the product requires preserving live connections across path changes. |
| Pareto / ML selection | Data audit found 0 real observation/feedback records and 0 supervised labels (`docs/evidence/10/`), so ML is a documented **no-go**. An optional Pareto pre-filter (`selection/pareto.go`, `ParetoConfig`) is implemented and **disabled by default**: it removes dominated candidates only on explicitly configured metrics, keeps missing-metric candidates, records domination reasons in `Excluded`, and leaves the lexicographic + hysteresis pipeline untouched when disabled. `ewma-v1` golden and `TestEWMAProfileDoesNotAffectRanking` are unchanged. | ML: a host-provided read-only dataset (≥ tens of thousands of recommendations over ≥30 days) plus measured evidence that lexicographic rules are insufficient. Pareto: enable per workload after data shows it changes decisions usefully. |
| Mobile low-power profile | Implemented as an opt-in scheduler feature (`scheduler/power.go`): host-reported `engine.PowerState` (battery/charging/low-power/radio/metered/timestamp), profiles `normal`/`metered`/`low_power`/`critical`/`offline`, hysteresis (critical/offline escalate immediately, other changes need confirmations), interval/fresh-window multipliers, heavy-probe gating and scaled byte budgets. `PowerConfig.Enabled` defaults to false, so behavior is unchanged unless the host opts in. Unknown or stale state keeps the current profile; it is never treated as healthy. | A real mobile host integration can report battery/radio state. Injection tests cover all profiles and boundaries (`scheduler/power_test.go`); real-device validation is `ENV-BLOCKED` in this environment. |

## 3. Agent local API and deferred daemon surface

`internal/agentapi` implements a small loopback HTTP API used by the production
agents: `GET /v1/health`, `GET /v1/paths`, `GET /v1/recommend` and
`POST /v1/observe` (observations/passive samples). It is not a daemon: it lives
inside one agent process, binds only to loopback and requires a Bearer token.
A shared daemon / UDS / Named Pipe surface remains deferred.

The broader host-neutral daemon sketch is:

| Method and path | Purpose |
|---|---|
| `GET /v1/paths` | List the current path catalog: path IDs, template/host refs, generation, revision, validation state, capabilities. Read-only. |
| `POST /v1/paths` | Register or refresh host paths for a generation. Must validate identity, generation and capability honesty; unknown fields are rejected, not guessed. Not applicable to the current agent mode, which derives paths from host configuration. |
| `POST /v1/observe` | Ingest observations and passive samples with provenance. Must reject end-to-end samples without a path ID. Implemented in the agent API. |
| `GET /v1/recommend?workload=&target=` | Return a recommendation: selected/ranked/exploration paths, weights, confidence, excluded reasons, missing metrics, validity and re-evaluation conditions. The current agent returns its last recommendation; workload/target selection is fixed by its config. |
| `GET /v1/health` | Return `api_version` and `capabilities[]` so a host can decide whether the daemon understands the contract. Implemented. |

Contract requirements for that future daemon:

- **Fail-open**: the data plane must never depend on the daemon. If the daemon is
  absent, slow, restarting or returning errors, the host keeps its current
  selection and connectivity. Recommendations are advisory; the host applies
  them. No packet forwarding, DNS resolution or dialing may block on the control
  plane.
- **Bounded control-plane latency**: every request has a timeout; a stale
  recommendation carries an explicit validity window (`DecisionValidUntil`) and
  must not be treated as fresh forever.
- **No credentials in the API**: the daemon exchanges path IDs, non-sensitive
  metadata and observations. Engine credentials stay in the host adapter.
- **Idempotent ingestion**: observations and feedback are append-only records;
  retries must not fabricate success (return the original error/state).
- **Versioned surface**: `api_version` plus `capabilities[]` lets hosts negotiate
  without silent feature assumptions. Unsupported capabilities return
  `ErrCapabilityUnsupported` semantics rather than an empty success.

## 4. Evidence pointers

| Area | Authoritative files |
|---|---|
| Path/observation model | `domain/path.go`, `domain/observation.go`, `domain/path_test.go` |
| Decision pipeline | `selection/policy.go`, `selection/decision.go`, `selection/decision_test.go` |
| Host contract | `engine/contract.go`, `engine/contract_test.go` |
| Adapters | `adapters/generic/generic.go`, `adapters/generic/session.go`, `adapters/standalone/host.go` |
| Demo | `cmd/phlogognosis-demo/main.go`, `examples/config/*.json`, `examples/integrations/generic_host.go` |
| Scheduler | `scheduler/scheduler.go`, `scheduler/periodic.go` |
| Security/budget | `security/guard.go`, `measurement/budget.go` |
| Storage | `storage/store.go`, `storage/records.go` |
| Current architecture docs | `docs/architecture/README.md`, `docs/architecture/DECISION-ENGINE.md`, `docs/architecture/PATH-MODEL.md` |
| Test and benchmark evidence | `docs/implementation/TEST-STRATEGY.md`, `docs/implementation/BENCHMARKS.md` |
| Migration and rollback | `docs/implementation/MIGRATION.md` |