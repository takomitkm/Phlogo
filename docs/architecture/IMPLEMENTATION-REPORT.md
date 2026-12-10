# Implementation Report

> 状态：当前架构（本页为入口指针）
> 证据基准：working tree 2026-12-11

The authoritative implementation report is
[`docs/implementation/IMPLEMENTATION-REPORT.md`](../implementation/IMPLEMENTATION-REPORT.md).
It records the 21 required areas with a tri-state marker per feature
(`已完整实现并验证` / `已实现但存在限制` / `尚未实现`), the acceptance matrix, and
the execution deviation summary.

This file previously held the implementation report for the pre-path Core. That
content is preserved in git history and in the historical documents under
`docs/golang-port/` and `docs/refactor/`; it is not the current report.

Quick state summary:

- Implemented and verified: path/observation domain model, engine contract,
  Matrix/Macro measurement with four states and provenance, bounded throughput,
  STUN/NAT classification (when conditions suffice), scheduler budgets and
  periodic/lazy/idle behavior, local storage extensions, decision engine with
  hysteresis/failure recovery, generic and standalone adapters, runnable demo,
  Mihomo/sing-box/Xray production selection agents.
- Implemented with limits: script DSL (not a sandbox), GeoIP (provider required),
  IPv6 STUN classification, whole-file JSON storage, connected-only NAT probes.
- Not implemented (explicit): shared daemon/IPC, netem CI scenarios, QUIC
  handshake, ICMP/path-MTU discovery, multi-hop orchestration, connection
  migration, MPTCP, Pareto/ML selection, PQC/WASM.

See the authoritative report for evidence and commands.