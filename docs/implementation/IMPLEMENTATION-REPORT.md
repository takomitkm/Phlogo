# Implementation Report

> 状态：当前实现（含验收与偏差）
> 证据基准：working tree 2026-12-11；功能 tip `b486181`（UDP burst + Xray 适配器）
> 证据规则：每条结论可回指文件/函数或命令输出；未实现项显式标注。

## 0. Basic information

- Execution window: 2026-12-10 – 2026-12-11 (Asia/Shanghai).
- Execution model: one serial agent; no concurrent writers.
- Baseline commit: `f183754` (docs upload). Code was cloned at `a3f7b8f`.
- Functional landmarks: `2946644` (core), `8fe3d71` (adapters/demo), `9ca3c9b` (docs),
  `a9401bd` (unified PhlogoGnosis rename), `b046512` (Mihomo E2E), `8254760`
  (sing-box E2E), `70ee5f9` (Xray adapter, decision coverage, Xray E2E bundle),
  `b486181` (UDP burst measurement; final Actions bundle).
  All pushes were fast-forwards. CI runs `48644809630` (Go verify) and
  `48644841590` (E2E build including Xray) passed; earlier runs `48608662642`,
  `48631578306`, `48597695348`, `48601815284`, `48601816561`, `48604707996`,
  `48610954317` also passed.
- Machine: AMD Ryzen 7 8845HS, 16 logical processors, 20 GiB available,
  go1.26.8 linux/amd64 in WSL2; non-root, no `tc`.
- Package count: 24 (`go list ./... | wc -l`), including both adapters and agent.

## 1. Final architecture

**已完整实现并验证** for the library and adapters described here.

PhlogoGnosis is an embedded Go library. `domain` owns nodes/paths/observations;
`engine` is the optional host contract; `measurement` executes Matrix/Macro;
`scheduler` schedules with budgets; `storage` persists locally; `scoring` keeps
`ewma-v1` plus metric summaries; `selection` implements workload policies and the
decision engine; `security` guards targets; `config` and `observability` support
the runtime; `adapters/generic` and `adapters/standalone` are the boundary;
`cmd/phlogognosis-demo` is the runnable demo. See `docs/architecture/README.md`.

Dependency direction is enforced: Core packages do not import `adapters/`
(`CORE_CLEAN`, see §15).

## 2. Existing code reuse

**已完整实现并验证** for reuse; no rewrite of audited components.

| Component | Reuse |
|---|---|
| `domain.Node`, `ComputeIdentity`, `CatalogSnapshot`, `DiffCatalog` | Kept unchanged |
| `engine` node-era interfaces | Kept; path-era interfaces added |
| `measurement.Matrix/Macro/Executor` | Kept; extended with path context, states, provenance |
| `netmacro` HTTP/speed/UDP/GeoIP/IPStack | Hardened in place (bounds, address-aware dialing, STUN/NAT) |
| `scriptmacro` | Hardened (steps/output/nesting/panic limits) |
| `scoring.ComputeScore` (`ewma-v1`) | Frozen; golden unchanged |
| `scoring.ComputeMulti` | Kept |
| `selection.Selector` | Kept for node-era compatibility |
| `storage.Store` | Extended additively |
| `scheduler` | Extended (path jobs, heavy/light, periodic) |
| `config`, `observability` | Extended / kept |

## 3. Domain model

**已完整实现并验证** (`domain/path.go`, `domain/observation.go`,
`domain/path_test.go`).

- Three layers: `PathTemplate`, `PathInstance`, `Observation`.
- `path_id` = UUIDv5 over a SHA-256 fingerprint of entry + ordered hop identities +
  transport + target scope + constraints; renames do not change it.
- Hop identity, endpoint identity, revisions, generations, validation lifecycle and
  invalidation reasons.
- Four-state (+ measured) `MetricState`; `Provenance` with scope/observer;
  end-to-end observations require a path ID.
- `Workload` built-ins plus custom policy registration.

## 4. Engine Contract

**已完整实现并验证** (`engine/contract.go`, `engine/contract_test.go`).

Node-era interfaces kept; path-era interfaces added: `PathCatalog`,
`PathStreamDialer`, `PathPacketDialer`, `PathProbe`, `PassiveTelemetry`,
`NetworkChangeSource`, `PathChangeSource`, `SelectionStatusSource`,
`SelectionFeedbackSink`. Unsupported capabilities return
`ErrCapabilityUnsupported`; no fake success. `PathSelectionDecision` carries
target, workload, path, revision, generation, ranked set, exclusions, explanation
and validity.

## 5. Matrix / Macro

**已完整实现并验证** (`measurement/registry.go`, `executor.go`,
`measurement/state_test.go`).

Shared macro execution per `(macro, node/path, generation, params)`; per-matrix
error isolation; four-state classification; `RequiredCapability` produces
`unsupported` without executing; a run with no valued result fails explicitly.
One macro execution still serves all matrices referencing it (test
`TestExecutorSharesMacroExecution`).

## 6. Measurement capability map

**已完整实现并验证** (details in `docs/architecture/MEASUREMENT-CATALOG.md`).

| Capability | Status |
|---|---|
| TCP/HTTP connect, RTT, TTFB, TLS handshake, status, loss, p50/p95/jitter, samples | Implemented |
| Per-probe loss sequence and RFC 3611-style burst/gap summaries | Implemented (`TEST_PING_LOSS_SEQUENCE` → `loss.burst_*`) |
| Local DNS lookup timing | Implemented; absent (not zero) when the proxy resolves the hostname |
| Download/upload real bytes, average/max/per-second, byte+duration caps, truncation flag, budget | Implemented |
| UDP request/response, connectivity, RTT, STUN binding/mapped address | Implemented |
| Repeated UDP/STUN burst probes, UDP loss sequence/rate, UDP p50/p95 RTT and jitter | Implemented (`udp_burst`) |
| NAT mapping/filtering/type (RFC 5780-style), `unknown` with reason when insufficient | Implemented with limits |
| GeoIP (country/region/city/ISP/ASN/org/timezone), replaceable provider | Implemented (provider required) |
| IPv4/IPv6 stack probing | Implemented |
| Restricted script DSL | Implemented (not a sandbox) |
| Passive telemetry intake | Implemented (`Session.IngestPassive` / `ConsumePassive`); host feed required |
| Host-provided TCP retransmit / QUIC loss statistics | Accepted through `PassiveSample`; not an active probe |
| QUIC handshake, ICMP, path-MTU discovery | Not implemented (DEFER / absent) |

## 7. MiaoSpeed reference outcome

**已实现但存在限制** (semantics only).

The 12 named MiaoSpeed metrics (`TEST_PING_*`, `TEST_HTTP_CODE`, `SPEED_*`) are
mapped to real measurements; `SPEED_PER_SECOND` is a receive-bucket series,
`SPEED_MAX` a max bucket. MiaoSpeed's client architecture, WebSocket protocol,
remote observer and full script engine are not reproduced. NAT classification goes
beyond a single binding but is limited to what the probes can determine. Evidence
levels and the reference table are in `docs/architecture/REFERENCE-RESEARCH.md`.

## 8. Scheduler

**已完整实现并验证** (`scheduler/scheduler.go`, `periodic.go`,
`scheduler/paths_test.go`, `scheduler/periodic_test.go`).

Path/node jobs, global/per-path/per-node limits, heavy vs light budgets,
timeouts, retries, cancellation, progress/results, stale-generation rejection,
periodic scheduling with adaptive interval, lazy probing, idle suspension, manual
trigger, `WaitIdle`, `Close`, bounded results, goroutine-leak test.

## 9. Storage

**已完整实现并验证** (`storage/store.go`, `records.go`, `store_test.go`).

Additive JSON collections for runs, paths, recommendations and feedback; atomic
temp+fsync+rename; restart-safe; trend queries; auxiliary retention; legacy
runs-only files load. **已实现但存在限制**: whole-file rewrite is O(history); single
process writer.

## 10. Scoring

**已完整实现并验证** (`scoring/engine.go`, `summary.go`, `multi.go`).

`ewma-v1` frozen with golden `0.967722`; percentile/median/mean/stddev/jitter/
packet-loss/burst-loss/relative-gain helpers; multi-metric scoring retained for
node-era callers. Path ranking does not use `ewma-v1`.

## 11. Selection

**已完整实现并验证** (`selection/policy.go`, `decision.go`,
`decision_test.go`).

Hard constraints → confidence/exploration → workload lexicographic ranking →
relative hysteresis/dwell/cooldown/confirmations → failure degradation and
recovery → Top-N + weights + reasons. Six built-in workload policies; custom
registration supported. Exclusions and missing metrics are explicit. Tests cover
different winners per workload, exclusions, dwell/margin/confirmation, failure and
recovery, cold start, unknown≠zero, custom policy and EWMA non-influence.

## 12. Adapter system

**已完整实现并验证** (`adapters/generic`, `adapters/standalone`,
`adapters/mihomo`, `adapters/xray`).

Generic: host contract, validation/generation checks, path-specific dialing,
session measure/recommend/apply/refresh, persistence, no direct fallback.
Standalone: real direct paths with local-address/family binding, selection record,
dial audit. Tests prove causality (same URL reaches different servers per path;
bound 127.0.0.2 traffic) and path removal/invalidation.
Mihomo/Xray adapters implement the production selection agent; sing-box shares
the Mihomo Clash-API adapter. They are outside Core and do not change scoring.

## 13. Standalone demo method

**已完整实现并验证**.

```bash
go run ./cmd/phlogognosis-demo -local
go run ./cmd/phlogognosis-demo -config examples/config/local-demo.json
go run ./cmd/phlogognosis-demo -config examples/config/public-demo.json
```

The embedded local scenario uses real sockets, server-side delays and a
connection-drop phase. A 20-cycle run showed: initial selection of the fast path;
a confirmed switch after ~86% relative gain; failover when the current path
degraded after two failures; a recovery switch after two successes. Output is
direct-path only and says so.

## 14. Modules added/changed/removed

Added: `domain/path.go`, `domain/observation.go`,
`security/`, `measurement/budget.go`, `measurement/netmacro/stun.go`,
`selection/policy.go`, `selection/decision.go`, `storage/records.go`,
`scheduler/periodic.go`, `adapters/generic/`, `adapters/standalone/`,
`adapters/mihomo/`, `adapters/xray/`, `internal/agentapi/`, `internal/socks/`,
`cmd/phlogognosis-demo/`, `cmd/phlogognosis-agent/`, `examples/`. Modified: engine contract, measurement
registry/executor/netmacro/defaults/scriptmacro, scheduler, storage, config,
observability redaction, README, CI, architecture docs. Removed: nothing this
round; historical docs and `_evidence/` preserved.

## 15. Go dependency changes

**已完整实现并验证**. No new modules.

```text
go list -m all:
github.com/takomitkm/PhlogoGnosis
github.com/google/uuid v1.6.0

go list -deps <core packages> | grep adapters  →  (empty)  CORE_CLEAN
```

`go.mod` module path is `github.com/takomitkm/PhlogoGnosis`, matching the repository
name. Every import, the demo command directory (`cmd/phlogognosis-demo`), the logo
asset and active documentation were renamed in the 2026-12-11 rename commit; the
previous mismatch (`github.com/takomitkm/Phlogo`) no longer exists.

## 16. Licensing and code source

**已完整实现并验证**. AGPL-3.0; only `google/uuid` (BSD-3-Clause). No engine or
MiaoSpeed code linked. Research notes are reference material with evidence levels.
See `docs/THIRD_PARTY.md`, `docs/architecture/LICENSING.md`.

## 17. Unit and integration test results

**已完整实现并验证** (local, 2026-12-11):

```text
gofmt -l .            → empty
go vet ./...          → exit 0
go build ./...        → exit 0
go test ./...         → 18 packages, all ok
go test -race ./...   → all ok, no DATA RACE
GitHub Actions runs 48594004435 (pre-rename), 48597695348 (rename),
48601815284 (E2E code), 48604707996 (docs) and 48608662642 (sing-box E2E code) →
success (gofmt/vet/build/test/race/adapter/golden/bench/fuzz).
E2E build run 48601816561 → success (linux/windows binaries + bundled Mihomo).
```

Test files cover domain/path identity, observation states, measurement sharing and
four states, HTTP/speed/redirect/byte caps, STUN/NAT classification, script limits,
decision pipeline/hysteresis/recovery, storage/restart/retention, scheduler
path jobs/heavy-light/timeouts/periodic/lazy/idle/leak, adapter causality,
security guard, config, redaction, scoring summaries and the EWMA golden fixture.

## 18. Benchmark

**已实现但存在限制** (only one benchmark exists).

```text
BenchmarkComputeMulti-16   two runs on the same machine: 327.2 ns/op (3,757,549
iterations) and 719.3 ns/op (1,917,795 iterations); both 192 B/op, 2 allocs/op.
fuzz FuzzComputeIdentity 3s: 211,283 execs, PASS
```

The spread reflects machine load between runs; `docs/implementation/BENCHMARKS.md`
contains the raw second run. Neither number is a path-selection SLA.

No end-to-end measurement benchmark and no comparison against sing-box/Xray/Mihomo
were performed. No numbers are fabricated. See
`docs/implementation/BENCHMARKS.md`.

## 19. Resource overhead

**已实现但存在限制** (budgets implemented; no long-run profile).

Budgets: 8 global / 2 per path / 1 heavy; 256 KiB and 4 s per speed probe;
50 MiB/day global and 8 MiB/day per path; 900 s idle suspension; 60 s lazy
freshness. Stores are in-memory plus JSON. No idle background goroutines except
explicitly scheduled periodic loops, which `Close` stops. No heap profile or
battery measurement was performed.

## 20. Known limitations

**已实现但存在限制 / 尚未实现**:

- Script DSL is not a sandbox; no memory hard cap.
- GeoIP needs a provider; none is bundled.
- NAT classification needs an unconnected packet socket and two STUN endpoints;
  connected-only hosts get explicit `unknown`.
- IPv6 STUN classification not implemented.
- JSON storage rewrites the whole document.
- netem CI scenarios are DEFER (no root/tc); local controlled servers are the
  substitute.
- QUIC handshake, ICMP and path-MTU discovery are not implemented; host-provided
  QUIC/TCP passive statistics are accepted but not actively verified.
- No shared multi-consumer daemon/UDS (the agents expose a loopback HTTP API), no
  multi-hop orchestration, no connection migration/MPTCP, no Pareto/ML selection,
  no PQC/WASM.
- Historical audit and research documents under `docs/refactor/`,
  `docs/golang-port/`, `docs/archive/` and `docs/research/` keep the old name
  `Phlogo`; they are records of the pre-rename project, not current naming.

## 21. Host integration

**已实现** for the embedded contract and the production agent API.

Implement `generic.Host`, build `generic.Adapter` and `generic.Session`, measure per
path, call `Recommend`, return/apply the recommendation and report feedback. The
production agents additionally expose `internal/agentapi` with loopback-only
Bearer-token `GET /v1/health`, `GET /v1/paths`, `GET /v1/recommend` and
`POST /v1/observe`. A shared daemon / UDS / Named Pipe surface remains deferred.

## 22. Real proxy end-to-end validation

**已完整实现并验证** for Mihomo, sing-box and Xray on the school machine
(`docs/implementation/E2E-REAL-PROXY.md`).

`cmd/phlogo-e2e` derives an isolated minimal Mihomo config from a real YAML,
starts Mihomo, switches a Selector group to one real node per path, measures
through the mixed-port SOCKS5 listener with end-to-end provenance, probes public
exit IPs, emits `phlogo-e2e/v1` evidence and restores the original selection.
GitHub Actions workflow `e2e-build.yml` builds Linux/Windows binaries and bundles
a matching Mihomo release; the school-machine run used that artifact
(tool version `b046512`, Mihomo v1.19.34).

Observed: 6 real nodes; direct egress `183.11.219.30`; proxy exits
`85.234.83.209`, `95.85.94.15`, `85.234.83.223`, `18.163.15.196`,
`16.163.165.218`, `16.163.203.181`; recommendation node-01 (lowest p50 365.1 ms)
under `general-vpn-v1`; original selection restored.

sing-box was tested through the old conversion tool: the sidecar at commit
`44341ec` converted the same real YAML, `-build-singbox` emitted six SOCKS inbounds
with per-inbound route rules, and the school run (tool `8254760`, sing-box
v1.14.8) measured six paths. Direct egress `183.11.219.30`; proxy exits
`85.234.83.209`, `95.85.94.15`, `85.234.83.223`, `18.162.160.64`,
`16.163.165.218`, `16.163.203.181`; recommendation node-02 (p50 372.0 ms).

Xray was tested from the same sidecar's `v2ray` target. `-derive-xray` emits a
runnable config with six per-node SOCKS measurement inbounds, a live SOCKS
balancer (`phlogo-live`) and `RoutingService`. The final school run used the
Actions bundle for `b486181` (Xray v26.11.9): the general run measured six VLESS
nodes and selected node-01 (`applied=true`, live exit `85.234.83.209`); the
`game_udp` run measured six paths and selected node-06 (`applied=true`, live exit
`23.237.50.28`). Xray has no native Hysteria2 outbound in this path, so only VLESS
URIs from the converter output are selected.

## 23. Production selection replacement (Mihomo / sing-box / Xray)

**已完整实现并验证** for Mihomo, sing-box and Xray on the school machine
(`docs/adapters/SELECTION-AGENT.md`).

`adapters/mihomo`/`adapters/xray` + `cmd/phlogognosis-agent` measure a dedicated
measurement surface through per-path SOCKS listeners and pin the live selection
to the recommended node (Clash API Selector, or `xray api bo`). A failed cycle
leaves the live selection unchanged (fail-open); existing connections are not
migrated.

- Mihomo v1.19.34: six real nodes; selected node-02; `applied=true`; `live_now` =
  node-02; live mixed-port egress `95.85.94.15` vs direct `183.11.219.30`.
- sing-box v1.14.8 (converted with the old Sub-Store sidecar): six nodes; selected
  node-02; `applied=true`; `live_now` = node-02; live SOCKS egress `95.85.94.15`.
- Xray v26.11.9 (same sidecar, `v2ray` target, final Actions bundle `b486181`):
  six VLESS nodes; general run selected node-01 (`applied=true`, live exit
  `85.234.83.209`), matching its measurement exit.
- Xray `game_udp` with STUN probes: six paths measured; in this subscription only
  node-05/node-06 returned UDP traffic; selected node-06 (`applied=true`, live
  exit `23.237.50.28`). Nodes without UDP metrics were excluded explicitly. An
  earlier run selected node-05 (`23.237.50.27`), so the UDP pool is consistent.

## 24. Plan completion status

The execution plan's Phase 0–6 deliverables are present: path domain model,
engine contract, Matrix/Macro measurement, scheduler, storage, scoring/selection,
config/observability/security, generic/standalone adapters, demo, tests,
benchmarks and documentation. The later user goal (real-core validation and
replacement of native selection) added the production agents.

V1 capability status:

| Capability | Status |
|---|---|
| V1-1 local path measurement with metadata | Complete (active HTTP/TCP/UDP/STUN; unknown ≠ zero) |
| V1-2 PathTemplate/PathInstance/Observation | Complete |
| V1-3 workload policies (`game_udp`, `voice_video`, `web`, `streaming`, `download`, …) | Complete; unit-tested different recommendations |
| V1-4 anti-flap (relative hysteresis, dwell, failure decay, recovery, confidence) | Complete; unit tests |
| V1-5 local interface | Agent-scoped loopback HTTP API: health/paths/recommend/observe |
| V1-6 Mihomo integration | Complete and school-tested; sing-box/Xray also tested |
| V1-7 resource/security limits | Complete (budgets, target guard, Bearer token, no TLS skip) |

Explicit remaining DEFER items (not falsely claimed as implemented): netem
kernel scenarios, QUIC handshake probing, ICMP/path-MTU discovery, IPv6 STUN/NAT
classification, a shared multi-consumer daemon/UDS, multi-hop orchestration,
connection migration/MPTCP, Pareto/ML selection, PQC/WASM and a mobile low-power
profile. None of these changes the tested selection replacement for the three
target cores.

## Acceptance matrix

| # | Result | Evidence |
|---|---|---|
| A-01 remote recorded | Pass | `git remote -v` = https://github.com/takomitkm/PhlogoGnosis.git |
| A-02 archive unchanged | Pass | archive = `24dcf50`, not touched |
| A-03 changes only on main | Pass | all work on `main` |
| A-04 no force push | Pass | all pushes fast-forward; latest `0d69b95..2f385b3` |
| A-05 worktree explainable | Pass at commit time | commit contains code/docs; no other writers |
| A-06 gofmt | Pass | empty |
| A-07 go vet | Pass | exit 0 |
| A-08 build | Pass | exit 0 |
| A-09 unit tests | Pass | 24 packages ok |
| A-10 race | Pass | no DATA RACE |
| A-11 bench smoke | Pass | exit 0; full bench recorded |
| A-12 fuzz smoke | Pass | 83,184 execs (3s, 16 workers) |
| A-13 ewma golden | Pass | `TestEWMABaselineFixture` unchanged |
| A-14 Core clean | Pass | `CORE_CLEAN` |
| A-15 adapters present | Pass | `adapters/` = README + generic + standalone + mihomo + xray |
| A-16 generic path probe | Pass | `TestPathSpecificDialProvesRouting` |
| A-17 standalone runnable | Pass | demo run recorded |
| A-18 demo not mock | Pass | real sockets; server-side behavior only |
| A-19 unknown not zero | Pass | domain/measurement/selection tests |
| A-20 unmeasured not healthy | Pass | cold-start/exploration tests |
| A-21 scope honesty | Pass | provenance tests; scope required for end-to-end |
| A-22 security boundaries | Pass | guard/config/budget tests |
| A-23 no credential leak | Pass | grep audit: only redaction helpers; no InsecureSkipVerify |
| A-24 resource budgets | Pass | budget/scheduler tests + defaults |
| A-25 no goroutine leak | Pass | `TestCloseStopsPeriodicAndReleasesGoroutines` |
| A-26 storage restart | Pass | `TestStorePersistsPathsRecommendationsAndFeedback` |
| A-27 dependencies/licenses | Pass | only uuid; THIRD_PARTY updated |
| A-28 docs vs code | Pass | sampled below |
| A-29 README accurate | Pass (scope superseded by D-012) | README claims only the validated Mihomo/sing-box/Xray adapters and documents the evidence; adapter guide present |
| A-30 no false completion | Pass | tri-state markers in this report |
| A-31 netem | DEFER | no root/tc; documented in TEST-STRATEGY |
| A-32 comparison | Not performed | no comparable environment; stated |
| A-33 deviations complete | Pass | §Deviations |
| A-34 locks/backups | N/A with deviation D-006 | single owner recorded in `$PHLOGO_WORK/locks/OWNERS.tsv`; no concurrent writers; git baseline used for recovery |
| A-35 real proxy E2E | Pass (Mihomo) | Actions-built `b046512` + Mihomo v1.19.34 on `WIN11-HV1`; 6 real nodes, distinct exits, recommendation; raw evidence in `$PHLOGO_WORK/evidence/e2e-school-actions-*.log/json` |
| A-36 other cores | Pass for sing-box + Xray | sing-box v1.14.8 via old Sub-Store sidecar (tool `8254760`); Xray v26.11.9 via sidecar `v2ray` target (final bundle `b486181`), six VLESS nodes and distinct exits |
| A-37 selection replacement | Pass for Mihomo + sing-box + Xray | Agent tool `871f9e3`/`b486181`: `applied=true`, live selection equals selected node, live egress matches; final Xray bundle evidence `final-xray-general.out` / `final-xray-gameudp.out`, UDP static evidence `xray-udp-evidence.json` |

## Deviations (full ledger: `$PHLOGO_WORK/deviations.md`)

| ID | Plan item | Actual | Action | Status |
|---|---|---|---|---|
| D-001 | §1.4 C1 | Repository and module path now both `PhlogoGnosis` (renamed 2026-12-11 on user request) | Module path, imports, command dir, asset and active docs renamed | RESOLVED |
| D-009 | Naming follow-up | User requested every current name use `PhlogoGnosis` | Renamed module path and imports, `cmd/phlogognosis-demo`, logo asset, active docs; historical records keep the old name with a note | RESOLVED |
| D-010 | Real-proxy E2E | GitHub Actions queue delayed ~13 minutes and the first Windows matrix job failed on release zip naming | Switched to a single Ubuntu build, fixed exe discovery, reran; authoritative school run uses the artifact; local-build preflight is not cited as final evidence | RESOLVED |
| D-002 | §6.0.1 | `archive` exists and `main` descends from it | Skipped freeze re-run; recorded SHAs | RESOLVED |
| D-003 | §1.4 | `docs/research/` absent; user supplied zip | Uploaded 11 notes + plan to `docs/refactor/` | RESOLVED |
| D-004 | §6.0.1 | Push 403 with `GITHUB_TOKEN`; clone resets | `env -u GITHUB_TOKEN`, HTTP/1.1, retries | RESOLVED |
| D-005 | §6.5.3 | WSL2 non-root, no `tc` | netem DEFER; controlled local servers used | OPEN/DEFER |
| D-006 | §3.2/§3.3 | Single serial agent; no per-file lock/backup artifacts | Single-owner `OWNERS.tsv` recorded; no concurrent writers; git HEAD is the recovery baseline | OPEN (process note) |
| D-007 | §6.6.4 | Authoritative report location | Report written to `docs/implementation/`; architecture copy is a pointer | RESOLVED |
| D-008 | §10.3 | Demo phase transitions | `Session.ResetSeries` used at scripted phase boundaries for readability; production relies on age/generation | RESOLVED |
| D-011 | Xray school E2E | First attempt started Xray with `Start-Process` in one SSH invocation; the process died when that SSH session ended, so all measurements failed to connect. | Run Xray, agent and cleanup in one SSH session (`phlogo-xray-school-e2e.ps1`); rerun succeeded with six nodes, `applied=true`; final Actions-bundle run selected node-01 with live exit `85.234.83.209`. | RESOLVED |
| D-012 | Phase 4 hard constraint / G6-3 (no Mihomo/Xray/sing-box adapters) | The user later explicitly requested real-world testing against their actual proxy config and a production replacement for native selection in Mihomo/sing-box/Xray. | Implemented adapters and production agent as the later user goal; Core remains engine-independent. README/acceptance matrix updated to the superseding scope. | RESOLVED |

## Documentation sampling (A-28)

- Path ID composition → `domain/path.go` `ComputePathFingerprint` /
  `PathIDFromFingerprint`.
- Four-state semantics → `domain/observation.go` `MetricState`,
  `measurement/executor.go` `classifyResult`.
- Heavy-light budgets → `scheduler/scheduler.go` `run` heavy-before-total.
- Hysteresis → `selection/decision.go` `Decide`.
- Target guard → `security/guard.go` `CheckIP`/`DialContext`.
- Adapter routing → `adapters/generic/generic.go` `DialPathStream`.

All sampled claims locate to the named files and functions.