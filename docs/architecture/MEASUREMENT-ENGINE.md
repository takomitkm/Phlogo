# Measurement Engine

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The measurement layer lives in `measurement/` and executes real network
operations. It never invents a latency, a byte count or a NAT type.

## Matrix and Macro

- **Matrix** (`measurement/registry.go`): a metric definition — ID, version, unit,
  value kind, optional min/max, `MacroID`, `OutputKey`, `RequiredCapability`,
  stream/packet needs and description.
- **Macro** (`measurement.MacroExecutor`): a reusable execution unit that performs
  the underlying work. One macro execution is shared by every Matrix that
  references the same macro for the same node/path, params and generation. The
  executor key includes `NodeID`, `PathID`, `Generation` and `Params`
  (`measurement/executor.go` `cacheKey`).
- Macro failures are isolated into per-matrix errors; one bad macro does not abort
  unrelated matrices. Partial results are allowed.

## Four-state results

`measurement.MatrixResult.State` is authoritative:

| State | Meaning | Value |
|---|---|---|
| `measured` | Successful non-zero measurement | present |
| `zero` | Successful measurement equal to zero | present (0) |
| `unknown` | Not measured / not produced | nil |
| `failed` | Attempted and failed | nil |
| `unsupported` | Capability missing or explicitly unsupported | nil |

Zero is never used as a sentinel for unknown. A run whose every result is
`failed`/`unknown` returns an error (`measurement: no metric produced a value`);
an all-`unsupported` run still returns explicit unsupported results.

## Provenance

Every result carries `domain.Provenance`: path ID and revision, measurement type,
target scope, protocol, probe method, source (`active_probe`, `host_probe`,
`passive_telemetry`, `remote_observer`), observer (`local` or `remote:<id>`),
network interface, local/remote addresses, and scope (`node_connectivity`,
`node_entry`, `node_exit`, `path_end_to_end`, `application`). End-to-end and
application observations require a path ID. Addresses are hashed before display
by `observability/redact`.

## Macros

### HTTP (`http_stream`)

Real `GET` requests with `DisableKeepAlives`, no redirect following
(`http.ErrUseLastResponse`), TLS verification left on, and no
`InsecureSkipVerify` anywhere. It records per-probe RTT, connect time (dial
recorder), TTFB (`httptrace.GotFirstResponseByte`), TLS handshake
(`httptrace.TLSHandshakeDone`), status, success/failure rates, loss rate, p50/p95,
jitter and raw samples. Partial failures produce values plus a loss rate; total
failure returns an error so the path is marked failed.

Address-aware dialing: when `DialStreamAddr` is provided the HTTP transport passes
the real target address to the path dialer. This is what makes a direct path or a
proxy path route the probe correctly. A legacy `DialStream` without an address is
still supported for node-level callers.

### Speed (`http_speed`)

Real download and upload byte transfers over HTTP, bounded by:

- `max_bytes` (default 256 KiB),
- `max_duration_ms` (default 4000),
- `upload_bytes` (default 64 KiB, clamped to `max_bytes`),
- the rolling `measurement.Budget` (global and per-path day bytes).

Truncation at the byte cap is reported (`transfer.download_truncated`), never
hidden. Per-second buckets are byte counts per wall-clock second (an approximation
of bytes/s for the final partial second). Actual byte counts and duration are
reported alongside the average.

### UDP / STUN / NAT (`udp_packet`) and UDP burst (`udp_burst`)

- Real UDP request/response with RTT, response bytes and connectivity.
- Optional STUN binding: parses XOR-MAPPED-ADDRESS and MAPPED-ADDRESS for IPv4
  and IPv6. The result reports `stun.ip_family`; IPv6 probes additionally
  report `stun.ipv6_nat_class` (`no_nat` / `nat66` / `unknown`). The class is
  only derived when primary and alternate bindings both succeed and the local
  source address is known; without an alternate endpoint it is `unknown`.
- NAT classification (`stun_nat` mode): binding to a primary and alternate
  endpoint, mapping behavior from mapped addresses, filtering behavior from
  `CHANGE-REQUEST` responses, and a NAT type only when both mapping and filtering
  are determinable (RFC 5780-style table). Otherwise the result is `unknown` with
  an explicit reason (`stun.nat_unknown_reason`).
- A connected-only packet dialer cannot receive a response from an alternate
  address, so the macro refuses to guess: it records that NAT classification is
  unavailable for that path.
- `udp_burst` repeats UDP/STUN requests through the same path and records a
  per-probe loss sequence, loss rate, p50/p95 RTT and jitter. A timeout is a lost
  probe, never a fabricated RTT.
- UDP unreachable, UDP blocked, STUN unavailable and insufficient conditions are
  distinct states/reasons; none is reported as a NAT type.

### QUIC handshake (`quic_probe`)

Consumes `engine.PathQUICDialer`; Core never imports a QUIC library. The host
reports a completed handshake with duration, 0-RTT use, version, Retry and wire
bytes. A typed `engine.QUICProbeError` maps blocked/timeout/certificate/version
failures to `failed` with the kind preserved in `quic.failure_kind`. A host that
does not implement the dialer makes every QUIC matrix `unsupported`; the macro
never fabricates a handshake. `stun.ip_family` style guesses are not used here.

### PMTU (`pmtu_probe`)

RFC 8899-style bounded search over `engine.PMTUProber`: probe the minimum and
maximum payload with a host-supplied DF-capable datagram sender, use ICMP
next-hop MTU when available, binary-search the largest delivered payload, and
report `pmtu.estimated_bytes` / `pmtu.payload_bytes` / `pmtu.at_least_max` /
`pmtu.rounds` / `pmtu.probe_method`. A filtered, silent or black-holed path is
`unknown` with `pmtu.unknown_reason`; a missing prober is `unsupported`. Core does
not open raw sockets, set kernel parameters or require root.

### GeoIP (`geoip`)

A replaceable provider function returns country/region/city/ISP/ASN/ASN
organization/timezone. A lookup failure is an independent measurement error; it
never marks the path unhealthy and never equals a connection failure. No default
external provider is bundled.

### IP stack (`ip_stack`)

Compares IPv4/IPv6 reachability from supplied family-specific dials or declared
input. A local IPv6 result is not the exit's IPv6 capability; scope and provenance
must make that clear.

### Script (`script_measure`)

A deliberately restricted arithmetic DSL (`metric := expr`), not a sandbox and not
a general scripting runtime. It has no file, process or network API; commands are
rejected as unknown operands. Hard limits: step count, output variable count,
expression length, nesting depth, timeout and panic recovery. Because there is no
I/O surface, scripts cannot bypass the scheduler; this is a capability limit, not
a claim of memory-safe sandboxing.

### Passive telemetry

Passive telemetry is host input (`domain.PassiveSample`), not an active macro. It
is accepted through `engine.PassiveTelemetry`, carries `DemandActive`, and must
never be mixed with active probe samples. No-demand low throughput is not evidence
of a bad path.

## Budgets and cancellation

`measurement.Budget` enforces a rolling window with a global byte limit and a
per-path limit. Reservations are taken before a transfer and unused bytes are
refunded, so cancellation does not permanently consume budget. Every macro
operation runs under a context; cancellations surface as failed/cancelled results
rather than fake values.

## Default catalog

`measurement/defaults/registry.go` registers the matrices and their capability
requirements. The catalog is documented in `MEASUREMENT-CATALOG.md`.

## Known limitations

- DNS timing through a proxy path is not measured; the proxy resolves remotely; `dns` metrics are absent rather than fabricated.
- QUIC handshake probing requires a host-injected `PathQUICDialer`; the embedded Core
  ships no QUIC stack and no quic-go dependency.
- IPv6 STUN alternate-endpoint classification is implemented for the offline
  loopback/test matrix; a real IPv6 deployment requires an IPv6 STUN server pair
  and is recorded as an operator-run check (`-tags ipv6`), not as a default test.
- Upload per-second series has a single bucket by design.
- Script is not a security sandbox.
- ICMP raw-socket probing is deferred; only the UDP-payload PMTU search is embedded.
- netem-based impairment tests are deferred in this environment; see
  `docs/implementation/TEST-STRATEGY.md`.