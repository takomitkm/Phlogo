# Macro Execution

## HTTP macro (`http_stream`)

- Uses the adapter's `DialStream` for every connection; no direct proxy dialing.
- Measures dial duration (`TEST_PING_CONN`) and HTTP request/response duration.
- Supports configurable URL, repeat count and timeout; reads the body.
- Per-request errors become Matrix errors; other matrices in the same run still
  execute.

## Speed macro (`http_speed`)

- Download: real HTTP GET, counts bytes while reading, records per-second buckets.
- Upload: real HTTP POST with a generated payload, counts bytes sent.
- No throughput is reported if the request fails.
- Known limit: upload does not produce multiple per-second buckets yet.

## UDP / STUN (`udp_packet`)

- Uses `DialPacket`; sends and receives real packets.
- `udp_mode=stun` sends an RFC 5389 Binding Request and parses XOR-MAPPED-ADDRESS.
- STUN server URL/address is supplied by the caller. If it is missing or
  unresponsive, the result is an explicit measurement error.
- NAT mapping/filtering classification is **not implemented**: a single STUN
  observation cannot distinguish all NAT behaviors, so no guessed type is
  returned. This is a known capability limitation.

## GeoIP (`geoip`)

- `GeoIPMacro.Lookup` is a replaceable provider function.
- Provider failure is independent from network connectivity.
- Entry/exit IP must be measured/supplied; no default public service is hardcoded.

## IP stack (`ip_stack`)

- If the adapter implements `engine.NetworkStreamDialer`, the macro dials `tcp4` and `tcp6` through the node and records real success/failure.
- If the adapter cannot select a family, callers may supply explicit `ipv4_ok`/`ipv6_ok` probe outcomes; otherwise the macro reports a configuration error.
- It does not claim host IPv6 capability equals proxy exit IPv6 capability.

## Script (`script_measure`)

Restricted expression language:

- Lines of `name := expression`; supports `+`, `-`, `*` over numeric inputs.
- No `load`, file, process, environment, or network access exists in the runner.
- Context timeout, line count and result output are bounded by the scheduler and
  runner parameters.
- **Limitation:** this is not a general-purpose sandboxed language; memory is not
  hard-capped. It is a safe arithmetic evaluator for custom derived metrics.

## Error model

`MacroOutput.Errors[matrix]` is set for missing/invalid results. A Macro may
return partial output; the executor keeps unrelated matrix values and records the
rest as errors.
