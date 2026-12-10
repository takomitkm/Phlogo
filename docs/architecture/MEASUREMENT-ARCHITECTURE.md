# Measurement Architecture

> 状态：当前架构（本页为入口摘要，权威内容见 `MEASUREMENT-ENGINE.md`）
> 证据基准：working tree 2026-12-11

The measurement layer is documented in one authoritative place:

- `MEASUREMENT-ENGINE.md` — Matrix/Macro model, four-state results, provenance,
  macros, budgets and limitations.
- `MEASUREMENT-CATALOG.md` — the matrix catalog and capability requirements.
- `MACRO-EXECUTION.md` — sharing, state classification, HTTP/speed/UDP/STUN/script
  execution details.

Quick summary:

- A matrix is a metric definition; a macro is a reusable execution unit.
- One macro execution is shared by all matrices that reference it for the same
  node/path, params and generation.
- Results carry `measured` / `zero` / `unknown` / `failed` / `unsupported` plus
  provenance; zero is never unknown.
- Active probes are bounded by byte, duration, concurrency and budget limits.

This file previously described the layer in detail; to avoid two authorities, the
detail now lives in `MEASUREMENT-ENGINE.md`. Historical content is preserved in
git history.