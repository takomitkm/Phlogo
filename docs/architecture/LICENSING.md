# Licensing

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Project

PhlogoGnosis is licensed under **AGPL-3.0** (see `LICENSE`).

## Third-party dependencies

Current Core uses only:

- `github.com/google/uuid` — BSD-3-Clause (UUIDv5 path/node IDs, random IDs).

The standard library covers networking, HTTP, JSON, crypto hashing and storage.
Any new dependency must update `docs/THIRD_PARTY.md` and this file with license,
purpose, maintenance status and alternatives before use.

## Research material

`docs/research/` is reference material provided with the task. It is not compiled
or linked. Its descriptions of upstream projects keep their original evidence
levels and do not change this project's license.

## MiaoSpeed reference

MiaoSpeed is a **reference for measurement ideas and metric names**, not a code
dependency. No MiaoSpeed client, WebSocket protocol implementation or source code
is linked into Core. MiaoSpeed is AGPL-3.0; referencing its semantics does not
imply code reuse.

## No engine dependencies

No Mihomo, Xray, sing-box or other proxy engine is imported by Core. Production
adapters live under `adapters/` and call the engines' own processes/APIs; they do
not link their code into Core. Each adapter owns its licensing obligations;
calling an external process or protocol does not exempt a reimplementation from
license obligations.

## Evidence-level discipline

Open PRs and discussions cited in `REFERENCE-RESEARCH.md` are design references,
not shipped capabilities; no code from them is included.