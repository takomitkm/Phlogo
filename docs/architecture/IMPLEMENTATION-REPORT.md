# Implementation Report

## 1. Final architecture

Phlogo Core is a library workspace with packages `domain`, `engine`,
`measurement` (+ `netmacro`, `scriptmacro`, `defaults`), `scheduler`, `storage`,
`scoring`, `selection`, `config`, and `observability`. The dependency direction is
described in `SYSTEM-ARCHITECTURE.md` and enforced by imports:
no proxy engine package is imported.

## 2. Domain model

`domain.Node` is Phlogo-owned: stable internal `NodeID` derived from identity,
`Identity` hash/version, external adapter reference, display name, protocol,
endpoint, connection attributes, source, and catalog generation.
`domain.CatalogSnapshot` and `domain.OptimizationTarget` carry generations.
See `DOMAIN-MODEL.md` and `IDENTITY-AND-CATALOG.md`.

## 3. Engine Contract

`engine/contract.go` defines small optional interfaces: `CatalogSource`,
`StreamDialer`, `PacketDialer`, `ConfigRevision`, `OptimizationSink`. The base
`Engine` has only identity/capabilities. Unsupported capabilities return
`ErrCapabilityUnsupported`; no fake success path exists.

## 4. Interface design rationale

- `DialStream` returns standard `net.Conn`; `DialPacket` returns `net.PacketConn`
  — no reinvented connection interfaces.
- Node references are `domain.NodeID`; adapters own credential resolution.
- Selection is a separate `OptimizationSink.Apply` step so Core never mutates an
  engine as a side effect of scoring.
- Fakes are test-only (`engine/contract_test.go`), never exported as production
  adapters.

## 5. Measurement capability status

| Capability | Status | Evidence |
|---|---|---|
| TCP/HTTP latency, status, success/failure, max/total/sd | **Implemented** | `measurement/netmacro` `HTTPMacro`, `measurement/measurement_test.go` |
| Download/upload real byte transfer | **Implemented** | `SpeedMacro`; test transfers 128 KiB / 4 KiB |
| UDP connectivity/rtt/response bytes | **Implemented** | `UDPMacro`; local UDP echo test |
| STUN binding + mapped address | **Implemented (limited)** | `UDPMacro` RFC 5389 parsing; NAT type not classified |
| GeoIP provider lookup | **Implemented (provider required)** | `GeoIPMacro`; no default external provider |
| IP stack IPv4/IPv6 preference | **Implemented** | `IPStackMacro` |
| Script | **Implemented (restricted DSL, not a general sandbox)** | `scriptmacro.Runner`; arithmetic only, no I/O |
| Matrix/Macro registration and sharing | **Implemented** | `measurement/registry.go`, `measurement/executor.go` |

## 6. Matrix / Macro mapping

The authoritative list is `measurement/defaults/registry.go` and
`MEASUREMENT-CATALOG.md`. Matrices are grouped under six macros: `http_stream`,
`http_speed`, `udp_packet`, `geoip`, `ip_stack`, `script_measure`.

## 7. Scheduler

Implemented in `scheduler/scheduler.go`: job states, global/per-node semaphores,
retries, cancellation, progress, generation checks, optional history store.
Limitations: priority is recorded but does not preempt; per-macro resource class
budgets are not implemented.

## 8. Persistence

`storage.Store` is a local JSON document with atomic temp-file+rename writes,
history queries, age/count retention. Not a distributed store; whole-file rewrite
is an explicit small-scale trade-off.

## 9. Scoring

- `scoring.ComputeScore` preserves the audited `ewma-v1` baseline and golden
  fixture `0.967722`.
- `scoring.ComputeMulti` adds weighted, range-normalized, freshness-aware
  multi-metric scoring; missing metrics are excluded, invalid samples are
  reported separately.

## 10. Selection

`selection.Selector` implements health/sample/score/protocol hard filters,
score-ordered soft selection, switch margin, confirmation count, cooldown,
failover and current-path retention. `Validate` rejects stale generations and
nodes outside the target candidate set. The actual engine mutation is delegated
to `OptimizationSink.Apply`.

## 11. Removed historical modules

Removed from Core: `checker-miaospeed` (including WebSocket protocol),
`vproxy-adapter`, `payload-crypto`, `fetch`, `filter`. The full history remains
on `rust-core` and `archive`; current docs do not claim they are active.

## 12. Dependency changes

Core uses the Go standard library plus `github.com/google/uuid`.
`go mod tidy` has been run; `go mod graph` shows only that module (plus the Go
toolchain), and old dependencies (gorilla websocket, x/crypto, yaml) were only
used by removed modules and are no longer required.

## 13. Licensing / code source

Phlogo is AGPL-3.0. MiaoSpeed is a semantic reference only; no MiaoSpeed client
or code is linked. See `LICENSING.md` and `docs/THIRD_PARTY.md`.

## 14. Test status

Local result: `go test ./...` passes 12 test files / 36 `Test*` functions;
`go test -race ./...` passes; benchmark smoke: `BenchmarkComputeMulti` about
15 µs/op on the local WSL host; fuzz smoke: `FuzzComputeIdentity` 3 s / 187k
executions. Exact CI output is recorded in the final task report.

## 15. Known limitations (explicit)

- No real Mihomo/Xray/sing-box adapter; no proxy config parsing.
- STUN NAT type classification is not implemented; unknown is not fabricated.
- Script is a restricted arithmetic DSL; no file/process/network, not a general
  sandbox and not memory-hard-capped.
- Scheduler priority is not preemptive; per-macro resource classes are not
  separately budgeted.
- Storage is a single-process JSON store; not suitable for very large history or
  multi-writer deployment.
- Measurement history does not automatically filter generations on read; callers
  must check `RunRecord.Generation`.

## 16. Acceptance map

| Requirement | Status |
|---|---|
| Engine-independent Core | Implemented |
| Own domain model | Implemented |
| Engine Contract, no real adapter | Implemented |
| Matrix/Macro system | Implemented |
| Latency/speed/UDP/STUN/GeoIP/IP stack/script | Implemented with limits noted above |
| Scheduler | Implemented (priority/resource-class limits) |
| Local history persistence | Implemented |
| EWMA + multi-metric scoring | Implemented |
| Selection consistency | Implemented |
| Dependency cleanup | Implemented |
| Docs | This directory |
| CI/race/fuzz/bench | See `.github/workflows/go-verify.yml`; fuzz/bench files included where present |
| No key TODO/placeholder | Remaining known limits are explicitly listed above, not hidden |
