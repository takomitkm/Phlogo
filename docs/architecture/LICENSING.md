# Licensing

## Project

Phlogo is licensed under **AGPL-3.0** (see `LICENSE`).

## Third-party dependencies

Current Core uses only:

- `github.com/google/uuid` — BSD-3-Clause (node IDs).

The standard library covers networking, HTTP, JSON, crypto hashing and storage.
If additional dependencies are introduced, update `docs/THIRD_PARTY.md` and this
file with license and purpose before use.

## MiaoSpeed reference

MiaoSpeed is used as a **reference for measurement ideas and metric names**, not
as a code dependency. This repository does not contain a MiaoSpeed WebSocket
client in Core and does not link MiaoSpeed code. Historical Rust/Go port notes
are in `docs/refactor/` and `docs/golang-port/`; they are not part of the current
runtime.

## No engine dependencies

No Mihomo, Xray, sing-box, or other proxy engine is imported by Core. Future
adapters remain separate modules and own their licensing obligations.
