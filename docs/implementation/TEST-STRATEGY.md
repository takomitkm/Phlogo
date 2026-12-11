# Test Strategy

> 状态：当前实现
> 证据基准：working tree 2026-12-11（功能 tip `b486181`）

This document describes the tests that exist in the working tree, what each
category proves, and what is explicitly not tested. The test suite is ordinary
Go tests executed by `go test ./...`; no external service, database or root
privilege is required for the default suite.

## 1. Principles

- **No faked success.** A host that lacks a capability must return
  `engine.ErrCapabilityUnsupported`; the executor records `unsupported`, never a
  successful zero.
- **Real sockets where the code claims a real measurement.** Macro tests use
  local `httptest`/UDP servers and loopback sockets. Adapter tests prove that the
  requested path receives the traffic.
- **States are explicit.** Tests distinguish `measured`, `zero`, `unknown`,
  `failed` and `unsupported`, and assert that unknown is not treated as zero.
- **Determinism over sleeps where possible.** Time is injected through
  `DecisionConfig.Now` and `Scheduler.now` in tests that need clock control;
  real timers are limited to small, bounded waits.
- **No kernel-level impairment by default.** See §4 for the netem DEFER.

## 2. Test categories and actual files

| Area | Test file | What it proves |
|---|---|---|
| Multi-hop provenance | `domain/multihop_test.go`, `testing/multihop` (tag `multihop`) | Chain identity is stable across renames/catalog order and changes with hop order; per-hop provenance requires chain/index/identity/role while chain-level provenance forbids a hop identity; fake-dialer chain test records hop order and keeps per-hop vs chain-level states distinct (no real network). |
| Path identity and lifecycle | `domain/path_test.go` | ID stable across renames (`TestPathIDStableAcrossRenames`); ID changes with target, entry/transport and constraints; multi-hop role order; duplicate hop rejection; snapshot diff; validation lifecycle; tampered structure rejection; target scope validation; observation state/value invariants; workload parsing. |
| Node-era domain | `domain/domain_test.go`, `domain/fuzz_test.go` | Node identity ignores display name/ref and changes with connection attributes; `NodeID` stability; catalog diff; snapshot expiry; `FuzzComputeIdentity` smoke. |
| Measurement execution and states | `measurement/state_test.go` | One run produces `measured`, `zero`, `failed`, `unknown` with provenance; unsupported capability skips the macro entirely; unsupported macro error maps to `unsupported`; budget acquire/release/window reset/disabled. |
| Matrix/Macro behavior | `measurement/measurement_test.go` | Executor shares one macro execution across matrices; real HTTP request; speed download/upload; UDP + STUN; repeated UDP burst/loss sequence; GeoIP/IP-stack; script arithmetic; default registry contains core matrices. |
| STUN / NAT classification | `measurement/netmacro/stun_test.go` | A fake STUN server with primary/alternate address and port classifies full cone and symmetric/port-dependent mapping; NAT type stays `unknown` without an alternate endpoint; unreachable server reports failure; classification requires an unconnected socket; IPv6 XOR-MAPPED-ADDRESS decoding, IPv6 no-NAT/NAT66 classification and the missing-alternate `unknown` rule are covered; HTTP macro does not follow redirects; speed macro enforces its byte cap. |
| IPv6 STUN deployment | `testing/stun/ipv6_test.go` (build tag `ipv6`) | Real IPv6 STUN binding and NAT observation against `PHLOGO_STUN_V6`/`PHLOGO_STUN_V6_ALT`; skipped unless the environment provides a real IPv6 egress. Evidence: `docs/evidence/04/ipv6-run.md`. |
| Script DSL hardening | `measurement/scriptmacro/runner_test.go` | Operator precedence; input access; step limit; output limit; nesting limit; calls and invalid names are rejected. |
| Pareto pre-filter | `selection/pareto_test.go` | Disabled layer leaves the pipeline and exclusions unchanged; enabled layer excludes a dominated candidate with an explicit reason and keeps a non-dominated one; config validation rejects enabled-with-no-metrics and invalid directions. |
| Path decision engine | `selection/decision_test.go` | Workload policies choose different winners; hard constraints record exclusions and missing metrics; relative hysteresis, dwell, cooldown and confirmations; failure threshold and recovery threshold; cold start is provisional exploration; measured zero beats unknown; custom policy registration; `ewma-v1` profile does not affect ranking. |
| Legacy selection | `selection/selection_test.go` | Node-era initial selection and hysteresis; failover and validation behavior remain intact. |
| Storage | `storage/store_test.go` | Persist/reopen/prune by age and count; paths, recommendations and feedback survive reopen; auxiliary retention; a legacy `{"runs":[...]}` file loads with empty path collection. |
| Path scheduling | `scheduler/paths_test.go` | `SubmitPath` uses the per-path dialer and end-to-end provenance; generation mismatch is rejected; a heavy job does not starve a light job; job timeout cancels. |
| Periodic scheduling | `scheduler/periodic_test.go` | Lazy probing skips fresh results and `Trigger` forces a run; idle suspension stops probing and `SetDemand(true)` resumes; `Close` stops loops and releases goroutines; submit after close is rejected. |
| Power profiles | `scheduler/power_test.go`, `config/config_test.go` | Profile derivation for healthy/low/critical/metered/offline/unknown/stale states; critical/offline escalation is immediate and other transitions need confirmations; unknown state keeps the current profile; offline suspends periodic runs; low power rejects heavy jobs; budget scaling never raises the configured limit; config validation rejects inconsistent thresholds. |
| Node-era scheduling | `scheduler/scheduler_test.go` | A submitted node job runs, progresses and completes. |
| Generic adapter | `adapters/generic/generic_test.go`, `session_extension_test.go` | Path-specific dial routing with a host dial audit; unknown/malformed path rejected with no direct fallback; generation mismatch rejected; recommendation/apply/feedback persistence; removed path invalidated; passive telemetry separation, burst-loss conversion, network/path-change consumers. |
| SOCKS5 transport | `internal/socks/socks_test.go` | SOCKS5 UDP ASSOCIATE framing, connected PacketConn, echo round-trip; CONNECT is covered by E2E. |
| Agent local API | `internal/agentapi/server_test.go` | Loopback/token enforcement, GET health, POST observe, method rejection. |
| Standalone host | `adapters/standalone/host_test.go` | Two real loopback direct paths with local-IP binding; both receive traffic; the fast path wins and is recorded; config validation/load. |
| Target security | `security/guard_test.go` | Default policy blocks loopback/private/link-local/CGNAT/metadata; denied CIDR wins over allow flags; demo policy allows loopback only; URL scheme/userinfo/port checks; DNS rebinding rejected; host/port allow lists; `DialContext` uses a validated IP. |
| Config | `config/config_test.go` | Defaults and load; invalid config rejected; security policy conversion; invalid budget/decision values rejected. |
| Redaction | `observability/redact/redact_test.go`, `observability/redact/target.go` | Secrets, subscription URL query, field whitelist, DSN forms, failure class preserved, target redaction. |
| Contract | `engine/contract_test.go` | A fake engine satisfies the node contract; path contract unsupported dials return the documented errors. |
| Netem kernel scenarios | `testing/netem` (tag `netem`, Linux) | Applies `tc netem` to loopback for steady/loss-10/delay-30ms/correlated-loss/rate-2mbit; asserts observed loss/RTT and cleans the qdisc; skips without root/tc/sch_netem. Optional non-blocking `.github/workflows/netem.yml`; default suite never needs these. |
| MPTCP internal check | `testing/mptcp` (tag `mptcp`, Linux) | Requires `net.mptcp.enabled=1`; creates `IPPROTO_MPTCP` listener/client sockets, verifies loopback data and `ss -M` visibility; skips otherwise. Not a product capability. |
| PMTU | `measurement/pmtu/pmtu_test.go`, `testing/pmtu` (tag `pmtu`, Linux) | RFC 8899 search converges IPv4/IPv6 overhead and ICMP next-hop MTU; max-delivered is a lower bound; silent/filtered paths are unknown; rounds are bounded; missing prober is unsupported and guard-denied targets never reach the host. The tagged Linux test uses a real DF socket against `PHLOGO_PMTU_TARGET`. |
| QUIC probe | `measurement/quicprobe/quicprobe_test.go` | Fake host dialer success with 0-RTT/version/metadata; blocked/timeout/certificate/version failures become failed with a kind; missing dialer is unsupported; guard-denied targets never reach the host; incomplete handshake without an error is failed; executor marks the matrix unsupported without `quic_probe` capability. |
| Scoring baseline | `scoring/engine_test.go`, `scoring/multi_test.go`, `scoring/summary_test.go`, `scoring/bench_test.go` | `ewma-v1` golden `0.967722`; worst case; 6-decimal rounding; version/insufficient data; multi-score missing is not zero; percentile/median/mean/stddev/jitter; packet loss; burst loss; relative gain; normalize; one benchmark (`BenchmarkComputeMulti`). |

## 3. What the adapter tests actually prove

`adapters/generic/generic_test.go` `TestPathSpecificDialProvesRouting`:

- Two local `httptest` servers A and B are started. Two `domain.PathInstance`
  values are created. The test host maps path A to server A's address and path B
  to server B's address, and records every dial as `pathID|address`.
- The **same URL** (`serverA.URL`) is measured through path A and path B with
  `repeats: 2`. Because each path's dialer resolves the URL host to a different
  local server, server A and server B each receive 2 requests
  (`hitsA == 2 && hitsB == 2`). This proves that the path identity, not a global
  dialer, selected the network destination.
- The dial audit has 4 entries and contains `pathA.ID|serverA.Address` and
  `pathB.ID|serverA.URL-host:port`. A shared/global dialer would not produce
  path-specific records.
- Path A is faster, so the recommendation selects it; `Session.Apply` records the
  selection, persists one recommendation and one applied feedback record.
- Removing path B on refresh produces a `Removed` diff and marks its persisted
  record invalid; the post-removal recommendation has no exclusions.

`TestUnknownPathAndNoDirectFallback` additionally proves that an unknown or
malformed path ID is rejected **before** the host dial is called: the host's dial
audit stays empty. `TestInvalidPathGenerationIsRejected` proves a path whose
generation differs from the host generation cannot enter a snapshot.

`adapters/standalone/host_test.go` `TestStandaloneDirectPathsAndRecommendation`
proves the reference host creates two real direct paths bound to `127.0.0.1` and
`127.0.0.2`, both receive real HTTP traffic, the faster path is recommended and
recorded as the host selection, and the dial audit contains a local address
starting with `127.0.0.2`.

What these tests do **not** prove: they do not traverse a proxy tunnel, do not
exercise Mihomo/Xray/sing-box, do not emulate WAN conditions with `tc`, and do
not validate internet path quality. The demo and these tests are direct-path
evidence only.

## 4. netem scenarios: DEFER and substitute

- **Environment**: WSL2 (`Linux ... microsoft-standard-WSL2`), non-root, no
  `tc`. Creating qdiscs, netem delay/loss/reorder, or network namespaces
  requires privileges that are not available. No automated netem scenario is
  claimed.
- **Reason**: a test that cannot install the impairment would either skip
  silently or fake the impairment in user space; both would misrepresent what was
  verified.
- **Substitute now**: local controllable HTTP servers (`httptest`) with
  server-side delay and connection drop (hijack + close), measured through two
  real loopback direct paths bound to `127.0.0.1` / `127.0.0.2`. The
  `phlogognosis-demo -local` scenario uses this shape across four phases: baseline,
  flip, failure and recovery. STUN classification uses a fake UDP STUN server
  with primary/alternate address and port.
- **Trigger to add netem**: a Linux CI runner (or dedicated host) with root or a
  network-namespace helper and `tc`, plus a deterministic scenario definition
  that records the exact impairment parameters. Until then, the local-server
  scenario is the fast, portable layer; it is not equivalent to netem and must
  not be described as such.

## 5. Commands

Local/CI commands (CI uses the same steps in
`.github/workflows/go-verify.yml`):

```bash
gofmt -l .
go vet ./...
go build ./...
go test ./...
go test -race ./...
go test -run '^$' -bench . -benchtime=1x ./...        # CI bench smoke
go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain
```

Focused commands:

```bash
go test -v ./adapters/...                              # adapter tests only
go test -v ./selection ./domain ./measurement/... ./scheduler ./storage ./security ./config
go test -run 'TestStoreLoadsLegacyRunsOnlyFile|TestStoreAuxRetention' ./storage
go test -run 'TestPathSpecificDialProvesRouting|TestUnknownPathAndNoDirectFallback' ./adapters/generic
go run ./cmd/phlogognosis-demo -local -cycles 20 -interval 350ms
```

Observed on 2026-12-11 in WSL2 with go1.26.8 linux/amd64:

- `gofmt -l .` — no output.
- `go vet ./...` — success, no output.
- `go build ./...` — success.
- `go test -count=1 ./...` — 18 packages; 14 `ok`; 4 `[no test files]`
  (`cmd/phlogognosis-demo`, `examples/integrations`, `measurement/defaults`,
  `observability`).
- `go test -race -count=1 ./...` — every test-bearing package `ok`, no DATA
  RACE.
- `go test -run '^$' -fuzz=FuzzComputeIdentity -fuzztime=3s ./domain` — PASS;
  245 baseline corpus entries seeded, 181,614 executions, 257 interesting
  entries at the end of the run.
- `go test -run '^$' -bench . -benchmem ./...` — only `scoring` has a benchmark
  (`BenchmarkComputeMulti`); all packages PASS. Full output is in
  `docs/implementation/BENCHMARKS.md`.

CI mapping: the `go-verify.yml` workflow runs gofmt, vet, build, test, race,
bench smoke and a 3-second fuzz smoke. Adapter tests are included by
`go test ./...`; there is no separate CI job that omits them.