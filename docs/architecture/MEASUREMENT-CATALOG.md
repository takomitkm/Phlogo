# Measurement Catalog

> 状态：当前实现
> 证据基准：working tree 2026-12-11

The authoritative matrix definitions are `measurement/defaults/registry.go`.
Matrices requiring a transport capability declare `RequiredCapability` (`stream`
or `packet`); a missing capability yields `unsupported`, never zero.

## Latency / connectivity — `http_stream` (stream)

| Matrix | Unit | Meaning |
|---|---|---|
| `TEST_PING_RTT` | ms | Average full-request time over samples |
| `TEST_PING_CONN` | ms | Average connection establishment time |
| `TEST_PING_MAX_RTT` / `TEST_PING_MAX_CONN` | ms | Maximum sample |
| `TEST_PING_TOTAL_RTT` / `TEST_PING_TOTAL_CONN` | ms | Sum of samples |
| `TEST_PING_SD_RTT` / `TEST_PING_SD_CONN` | ms | Sample standard deviation |
| `TEST_PING_RTT_SAMPLES` | ms series | Raw RTT samples in probe order |
| `TEST_PING_P50_RTT` | ms | Median RTT |
| `TEST_PING_P95_RTT` | ms | P95 RTT |
| `TEST_PING_JITTER` | ms | Mean absolute successive difference |
| `TEST_PING_LOSS` | ratio | Failed probes / probes |
| `TEST_PING_LOSS_SEQUENCE` | bool series | Per-probe loss sequence (`true` = lost), source for RFC 3611-style burst/gap metrics |
| `TEST_HTTP_CODE` | code | Last HTTP status |
| `TEST_PING_SUCCESS_RATE` / `TEST_PING_FAILURE_RATE` | ratio | Probe outcome ratios |
| `TEST_TTFB_AVG` / `TEST_TTFB_P95` | ms | Time to first byte |
| `TEST_TLS_HANDSHAKE_AVG` | ms | TLS handshake time (https only) |
| `TEST_DNS_LOOKUP_AVG` / `TEST_DNS_LOOKUP_P95` | ms | Local DNS lookup time; absent (not zero) when a proxy resolves the hostname |

## Speed — `http_speed` (stream)

`SPEED_DOWNLOAD_AVG`, `SPEED_UPLOAD_AVG`, `SPEED_DOWNLOAD_MAX`,
`SPEED_UPLOAD_MAX`, `SPEED_DOWNLOAD_BYTES`, `SPEED_UPLOAD_BYTES`,
`SPEED_DOWNLOAD_DURATION`, `SPEED_DOWNLOAD_PER_SECOND`,
`SPEED_UPLOAD_PER_SECOND`, `SPEED_DOWNLOAD_TRUNCATED` (bool), plus the
MiaoSpeed-compatible aliases `SPEED_AVERAGE`, `SPEED_MAX`, `SPEED_PER_SECOND`.

Download is a real HTTP body transfer with a byte cap; upload is a real HTTP POST
with a capped payload. Per-second series comes from receive buckets (download) or
a single upload window bucket.

## UDP / STUN — `udp_packet` + `udp_burst` (packet)

| Matrix | Unit | Meaning |
|---|---|---|
| `UDP_CONNECTIVITY` | bool | UDP request got a response |
| `UDP_RTT` | ms | UDP request/response RTT |
| `UDP_RESPONSE_BYTES` | bytes | Response size |
| `UDP_LOSS_SEQUENCE` | bool series | Per-probe UDP loss sequence from repeated UDP/STUN probes |
| `UDP_LOSS_RATE` | ratio | UDP probe loss ratio |
| `UDP_RTT_P50` / `UDP_RTT_P95` | ms | UDP RTT percentiles |
| `UDP_JITTER` | ms | Mean absolute UDP RTT difference |
| `STUN_BINDING_SUCCESS` | bool | Binding response received |
| `STUN_MAPPED_ADDR` | text | XOR-MAPPED-ADDRESS / MAPPED-ADDRESS |
| `STUN_MAPPING_BEHAVIOR` | text | RFC 5780 mapping behavior or `unknown` |
| `STUN_FILTERING_BEHAVIOR` | text | RFC 5780 filtering behavior or `unknown` |
| `STUN_NAT_TYPE` | text | NAT type only when determinable |
| `STUN_NAT_UNKNOWN_REASON` | text | Why the type is unknown |
| `STUN_IP_FAMILY` | text | Address family of the mapped address (`ipv4`/`ipv6`) |
| `STUN_IPV6_NAT_CLASS` | text | IPv6 class `no_nat`/`nat66`/`unknown`; unknown without an alternate endpoint |

## QUIC handshake — `quic_probe` (host-injected)

Requires `engine.PathQUICDialer`; missing capability means `unsupported`. Core
does not link a QUIC library. `QUIC_HANDSHAKE_OK` (bool), `QUIC_HANDSHAKE_MS`
(ms), `QUIC_ZERO_RTT` (bool), `QUIC_VERSION` (text), `QUIC_RETRY` (bool),
`QUIC_FAILURE_KIND` (text: blocked/timeout/certificate/version/other).

## PMTU — `pmtu_probe` (host-injected)

Requires `engine.PMTUProber`; RFC 8899-style UDP payload search. `PMTU_ESTIMATED`
(bytes), `PMTU_PAYLOAD` (bytes), `PMTU_AT_LEAST_MAX` (bool), `PMTU_ROUNDS`
(count), `PMTU_UNKNOWN_REASON` (text). Filtered/silent paths are `unknown`.

## GeoIP — `geoip`

`GEOIP_COUNTRY`, `GEOIP_REGION`, `GEOIP_CITY`, `GEOIP_ISP`, `GEOIP_ASN`,
`GEOIP_ASN_ORG`, `GEOIP_TIMEZONE`, `GEOIP_IPV6`, `GEOIP_ENTRY_IP`,
`GEOIP_EXIT_IP`. A missing provider is a measurement error, not an invented value.

## IP stack — `ip_stack` (stream)

`IPSTACK_IPV4`, `IPSTACK_IPV6`, `IPSTACK_PREFER_IPV6`. It consumes real
family-specific dials; it does not infer host IPv6 capability from a proxy exit.

## Script — `script_measure`

`SCRIPT_RESULT` (text). See `MACRO-EXECUTION.md`; it is a restricted arithmetic DSL,
not a general runtime.

## Decision metric mapping

Adapters map matrix IDs to decision metrics (`rtt.p50_ms`, `rtt.p95_ms`,
`rtt.jitter_ms`, `loss.rate`, `loss.burst_max`, `ttfb.p95_ms`,
`throughput.download_bps`, `udp.reachable`, `udp.rtt_ms`, …). The generic
adapter's mapping is in `adapters/generic/session.go` (`DecisionMetric` and
`Session.observeBurstLoss`). Matrices not mapped are still persisted; they
simply do not feed the default policies.

Passive host telemetry is not a Matrix. `Session.IngestPassive` stores it under
separate `passive.*` names with `SourcePassiveTelemetry`, so it can never be
mistaken for active-probe data; `passive.tcp_retransmits` and
`passive.quic_loss_rate` are the host-provided TCP/QUIC statistics.

## Not in the catalog

QUIC handshake/0-RTT probing, ICMP, path-MTU discovery and remote-observer
matrix ingestion are not implemented in this version. They are explicit gaps,
not hidden zeros. QUIC statistics that a host already observes passively are
accepted through `PassiveSample.QUICLossRate`; that is not a handshake probe.
