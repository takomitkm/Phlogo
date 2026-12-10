# Reference Research

## MiaoSpeed

Reference version: MiaoSpeed tag **4.7.9** (the version pinned in the historical
P0-02 research). The historical evidence is archived at
`docs/archive/rebuild-legacy/01-p0-upstream-verification/p0-02-miaospeed.md` and
`docs/archive/rebuild-legacy/12-protocol-coverage-audit.md`.

Phlogo uses MiaoSpeed only as a **measurement semantics reference**. It does not
implement or depend on the MiaoSpeed WebSocket protocol. Mapping:

| MiaoSpeed idea | Phlogo Matrix family | Implementation |
|---|---|---|
| `TEST_PING_RTT` / conn / max / total / sd | `TEST_PING_*` | HTTP request/response + dial timing in `measurement/netmacro` |
| `TEST_HTTP_CODE` | `TEST_HTTP_CODE` | HTTP status |
| `SPEED_AVERAGE` / `SPEED_MAX` / `SPEED_PER_SECOND` | `SPEED_*` | real HTTP GET/POST byte transfer |
| UDP/STUN | `UDP_*`, `STUN_*` | real PacketConn, RFC 5389 Binding request |
| GeoIP | `GEOIP_*` | replaceable provider callback |
| IP stack | `IPSTACK_*` | explicit IPv4/IPv6 probe outcomes |
| Script | `SCRIPT_RESULT` | restricted arithmetic DSL (not the MiaoSpeed script engine) |

Known mapping limits:

- MiaoSpeed's full NAT classification is not reproduced; a single STUN binding
  gives mapped address and success, not a trustworthy NAT type.
- MiaoSpeed's upload/speed sampling details are not byte-for-byte reproduced;
  Phlogo records real bytes and timing, with upload per-second sampling noted as
  a limitation.
- No MiaoSpeed code is linked.

## Upstream `paily-core`

The legacy upstream Go service (`dda4e6f2`) was consulted for Go idioms and for
the algorithms that had originally been ported into Rust (`internal/scoring`,
`internal/node/upsert.go`). Its **product design** (admin API, worker, PostgreSQL,
subscription distribution) is not reintroduced into Core.

## Other references

- `net/http`, `net`, `crypto/tls`, `crypto/sha256`, `encoding/json` — standard
  library behavior.
- RFC 5389 — STUN binding request/response subset used by `udp_packet`.
