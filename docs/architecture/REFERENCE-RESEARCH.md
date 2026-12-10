# Reference Research

> 状态：当前架构（外部参考的证据规则）
> 证据基准：working tree 2026-12-11

## Evidence levels

External claims must carry one of: `Released`, `Merged`, `Open PR`,
`Discussion-Issue`, `Research-Standard`, `Marketing Claim`, `Unverified`.
`Open PR` and `Discussion-Issue` are design references, never shipped
capabilities. `Marketing Claim` never enters a capability list. `Unverified`
keeps its label and states what was not verified.

## Research material in this repository

`docs/research/` contains the 11 research notes provided with the refactor task
(1537 lines). They are **reference material**: they describe upstream projects and
include old Rust-era snapshots of this repository. They are not evidence of the
current Go tree. When citing them, say "材料记载" and, for Rust paths, "旧快照".

## MiaoSpeed

MiaoSpeed is a **measurement-semantics reference only**; no MiaoSpeed code or
WebSocket protocol is linked. The historical P0-02 research is archived at
`docs/archive/rebuild-legacy/01-p0-upstream-verification/p0-02-miaospeed.md`.

| MiaoSpeed idea | PhlogoGnosis implementation | Status |
|---|---|---|
| `TEST_PING_RTT/CONN/MAX/TOTAL/SD` | `http_stream` real request + dial timing | Implemented |
| `TEST_HTTP_CODE` | HTTP status | Implemented |
| `SPEED_AVERAGE` / `SPEED_MAX` / `SPEED_PER_SECOND` | `http_speed` real byte transfer, bounded | Implemented |
| UDP / STUN binding / mapped address | `udp_packet` real packets | Implemented |
| NAT mapping/filtering/type | `stun_nat` two-endpoint + CHANGE-REQUEST classification | Implemented with explicit `unknown` when conditions are insufficient |
| GeoIP | replaceable provider callback | Implemented (provider required) |
| IP stack | family-specific dials | Implemented |
| Script | restricted arithmetic DSL | Implemented (not a sandbox) |

Not reproduced: MiaoSpeed's client architecture, WebSocket protocol, remote
observer service, full script engine, byte-for-byte upload sampling.

## Upstream proxy cores

The design references are documented in `docs/research/` with evidence levels.
Selected examples:

- Xray `strategy_leastload.go` / observatory burst logic — `Released` design
  reference for hard-filter + lexicographic + set output.
- sing-box `protocol/group/urltest.go` — `Released`; default URL/interval/tolerance
  behavior.
- sing-box PR #4398 (bounded-byte probe idea) — `Open PR`, unmerged; used only as a
  design reference for byte caps. It is not a capability claim.
- Mihomo health-check/group behavior — `Released` reference for probing behavior.
- Tailscale `net/netcheck` — `Released` reference for multi-endpoint probing.

No upstream code is copied into this repository in this version.

## Protocol references

- RFC 5389 / RFC 8489 — STUN message format used by `udp_packet`.
- RFC 5780 — NAT mapping/filtering behavior tests implemented in `stun.go`.
- RFC 3550 — jitter definition used by `scoring.Jitter` (simplified mean absolute
  difference).
- RFC 3611 §4.7.2 — burst/gap idea used by `scoring.ComputeBurstLoss`.

## How to cite

A citation must include project, version/commit, file path and evidence level.
Line numbers from this repository must be confirmed at execution time; never copy
them from the plan or from research notes.