# Macro Execution

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Sharing and error isolation

`measurement.Executor.Run` executes the requested matrices. Every Matrix that
references the same macro for the same node/path, params and generation shares one
macro execution; the cache key is a SHA-256 over those fields (`executor.go`
`cacheKey`). An in-process per-key mutex prevents duplicate concurrent executions.

Macro execution failure is isolated into per-matrix `failed` results; unrelated
matrices still run. A partial HTTP probe run produces values plus a loss rate; a
total failure returns an error so the scheduler records a failed job.

## State classification

`classifyResult` maps macro output to `MatrixResult.State`:

- explicit `MacroOutput.States[key]` wins;
- a per-key error → `failed`;
- a missing value with no error → `unknown`;
- a numeric zero → `zero`;
- any other present value → `measured`.

`ErrMetricUnsupported` (or a missing required capability checked by the executor)
→ `unsupported`. Matrix definitions may declare `RequiredCapability`: a request
without that capability yields `unsupported` without executing the macro.

## HTTP macro (`http_stream`)

- Real `GET` requests with keep-alives disabled; no redirect following; TLS
  verification on.
- If `MacroInput.DialStreamAddr` is set, the HTTP transport passes the real target
  address to the path dialer, so the probe actually traverses the requested path.
  The legacy address-less `DialStream` remains for node-level callers.
- Records per-probe RTT, connect time, TTFB (`httptrace`), TLS handshake time,
  status, success/failure/loss rates, p50/p95, jitter and raw sample series.
- Partial failures are data (loss rate + failing status), not hidden.

## Speed macro (`http_speed`)

- Real download/upload byte transfers over HTTP.
- Hard byte cap (`max_bytes`, default 256 KiB), duration cap (`max_duration_ms`,
  default 4000), upload payload cap, request interval via caller scheduling.
- Download truncation at the cap is reported (`transfer.download_truncated`), not
  hidden.
- Every reservation goes through the rolling `measurement.Budget` (global and
  per-path); unused bytes are refunded on completion/cancel.
- Upload per-second series is a single bucket (documented limit).

## UDP / STUN (`udp_packet`) and UDP burst (`udp_burst`)

- Uses an unconnected `PacketConn` (legacy `DialPacket`) or an address-aware
  connected dialer (`DialPacketAddr`); sends/receives real packets.
- `udp_mode=stun` sends a Binding Request and parses XOR-MAPPED-ADDRESS.
- `udp_mode=stun_nat` performs binding to a primary and alternate endpoint,
  mapping classification, and `CHANGE-REQUEST` filtering classification. A NAT
  type is reported only when both behaviors are determinable; otherwise
  `stun.nat_type=unknown` plus `stun.nat_unknown_reason`.
- A connected-only dialer cannot receive alternate-source responses, so NAT
  classification is explicitly unavailable rather than guessed.
- `udp_burst` repeats a plain or STUN request (`udp_repeats`, default 5) and
  returns `udp.loss_sequence`, `udp.loss_rate`, `udp.rtt.p50_ms`,
  `udp.rtt.p95_ms` and `udp.rtt.jitter_ms`; each probe has its own timeout.

## GeoIP (`geoip`)

- Replaceable provider function; no default external service is hardcoded.
- Provider failure is a measurement error, independent of path health; it never
  marks the path unhealthy.

## IP stack (`ip_stack`)

- Dials `tcp4`/`tcp6` through the supplied family-aware dialer (or consumes
  explicit probe outcomes).
- A local IPv6 success is not the exit's IPv6 capability; provenance/scope must
  state what was measured.

## Script (`script_measure`)

- Restricted DSL `name := expression` with `+`, `-`, `*`, precedence and
  left-associativity.
- No file, process or network helpers exist.
- Hard limits: step count (default 1000), output variables (64), expression length
  (512), nesting depth (32), timeout (100 ms) and panic recovery.
- **Not a sandbox.** Memory is not hard-capped; safety comes from the absence of an
  I/O surface.

## Error model

`MacroOutput.Errors[key]` marks a per-key failure. `MacroOutput.States[key]`
overrides the derived state when a macro needs to distinguish unsupported from
failed. A macro-level error marks every matrix that used it as failed/unsupported.