# Measurement Catalog

The authoritative Matrix definitions are `measurement/defaults/registry.go`.
This page summarizes the implemented catalog; units and limits are in code.

## Latency / connectivity — Macro `http_stream`

| Matrix | Unit | Meaning |
|---|---|---|
| `TEST_PING_RTT` | ms | Average HTTP round-trip over samples |
| `TEST_PING_CONN` | ms | Average connection establishment time |
| `TEST_PING_MAX_RTT` | ms | Maximum RTT |
| `TEST_PING_MAX_CONN` | ms | Maximum connection time |
| `TEST_PING_TOTAL_RTT` | ms | Sum of RTT samples |
| `TEST_PING_TOTAL_CONN` | ms | Sum of connection samples |
| `TEST_PING_SD_RTT` | ms | Sample standard deviation of RTT |
| `TEST_PING_SD_CONN` | ms | Sample standard deviation of connection time |
| `TEST_HTTP_CODE` | code | Last HTTP status |
| `TEST_PING_SUCCESS_RATE` | ratio | Successful probes / probes |
| `TEST_PING_FAILURE_RATE` | ratio | Failed probes / probes |

Failure: request/dial error is returned as a Matrix error, never as a successful
zero. `TEST_PING_CONN` is measured at the adapter dial boundary.

## Speed — Macro `http_speed`

`SPEED_DOWNLOAD_AVG`, `SPEED_UPLOAD_AVG`, `SPEED_DOWNLOAD_MAX`,
`SPEED_UPLOAD_MAX`, `SPEED_DOWNLOAD_BYTES`, `SPEED_UPLOAD_BYTES`,
`SPEED_DOWNLOAD_DURATION`, `SPEED_DOWNLOAD_PER_SECOND`,
`SPEED_UPLOAD_PER_SECOND`, plus compatibility aliases `SPEED_AVERAGE`,
`SPEED_MAX`, `SPEED_PER_SECOND`.

Download is real HTTP body transfer. Upload is a real HTTP POST body. Per-second
values are derived from receive buckets (download) or the measured transfer
window (upload, currently a single bucket). This limitation is explicit.

## UDP / STUN — Macro `udp_packet`

`UDP_CONNECTIVITY`, `UDP_RTT`, `UDP_RESPONSE_BYTES`, `STUN_BINDING_SUCCESS`,
`STUN_MAPPED_ADDR`.

`STUN_MAPPED_ADDR` is parsed from XOR-MAPPED-ADDRESS or MAPPED-ADDRESS. NAT
mapping/filtering type is not reported unless a future multi-server probe is
implemented; unknown is never fabricated.

## GeoIP — Macro `geoip`

`GEOIP_COUNTRY`, `GEOIP_ISP`, `GEOIP_ASN`, `GEOIP_TIMEZONE`, `GEOIP_IPV6`,
`GEOIP_ENTRY_IP`, `GEOIP_EXIT_IP`. A missing provider returns a measurement
error, not an invented country/ASN.

## IP stack — Macro `ip_stack`

`IPSTACK_IPV4`, `IPSTACK_IPV6`, `IPSTACK_PREFER_IPV6`. The macro consumes
explicit IPv4/IPv6 probe outcomes; it does not infer host IPv6 capability from a
proxy exit.

## Script — Macro `script_measure`

`SCRIPT_RESULT` (text/series-compatible). See [MACRO-EXECUTION.md](MACRO-EXECUTION.md)
for the restricted language and limits. It is intentionally not a general-purpose
script runtime.
