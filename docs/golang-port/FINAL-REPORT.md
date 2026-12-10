> **Historical record:** this document describes the earlier Rust→Go language port. The current architecture is documented in [`docs/architecture/`](../architecture/README.md).

# Golang port — final report

Date: 2026-12-10

## Branches

| Branch | Tip | Meaning |
|---|---|---|
| `archive` | `24dcf50` | legacy full product (unchanged, read-only) |
| `rust-core` | `97a7bcd` | Rust implementation of the trimmed core (frozen) |
| `main` | Go implementation of the same trimmed design; final code commit `03f2e29` | active |

The Go rewrite was done **from `rust-core`**, not from the upstream legacy design. Upstream
`paily-core` Go source at root commit `dda4e6f2` was consulted only as a Go-idiom/reference
for algorithms that the Rust core itself had ported (`scoring.go`, `upsert.go` node hash),
not as a design source. No admin API, worker, subscription distribution, PostgreSQL schema
or web UI was reintroduced.

## Go workspace

8 packages:

- `checker-miaospeed/` (`package miaospeed`)
- `domain/`
- `fetch/` + `fetch/ssrf/`
- `filter/`
- `observability/` + `observability/redact/`
- `payload-crypto/` (`package payloadcrypto`)
- `scoring/`
- `vproxy-adapter/` (`package vproxyadapter`)

## Design/behavior preservation

- MiaoSpeed protocol: same hash chain, field order, Vendor="" signing quirk and P0-02
  golden signature (`TestGoldenSignatureMatchesP002` passes the exact expected value).
- Fingerprint: same canonical string/percent-decode/SHA-256 truncation/version.
- SSRF: same blocked CIDR list, IPv4-mapped normalization, all-IP fail-closed + DNS pinning.
- Scoring: same EWMA formula/constants and `0.967722` golden fixture.
- Filter: same field/operator whitelists, depth/condition limits and `$n` SQL parameterization.
- payload-crypto: same XChaCha20-Poly1305 symmetric AEAD, 32B key/24B nonce/AAD=node id.
- vproxy: same protocol credential extraction, connection options, Clash/sing-box/Base64/URI
  parsing and raw rebuild.
- Redaction: same secret field list/DSN/URI/keyword masking and failure-class preservation.

Go-specific replacements are listed in `docs/golang-port/PORT-NOTES.md` (serde→encoding/json,
tungstenite→gorilla/websocket, tracing→slog, etc.).

## Verification

- Local (WSL Go 1.26.8): `gofmt -l .` clean, `go vet ./...` clean, `go build ./...` clean,
  `go test ./...` green — 87 `Test*` functions across 8 packages.
- Mutation/red-green calibration: each of the 8 packages was temporarily mutated and
  observed RED, then restored and re-tested green (see `.tmp/phlogo-go/mutation.py` run log;
  not committed).
- GitHub Actions `go-verify` runs:
  - `48531347578` (commit `befa41e`, Go port) — success
  - `48531745164` (commit `1c765d2`, Rust workspace removal/cleanup) — success
  - `48532993308` (commit `03f2e29`, final Go code incl. live_check example) — success
- Each run executes gofmt + go vet + go build + go test.

## Removed / preserved from Rust tree

- Removed from `main`: `Cargo.toml`, `Cargo.lock`, `rust-toolchain.toml`, `deny.toml`,
  `crates/` (Rust sources), `.github/workflows/trim-verify.yml`.
- Kept: `docs/refactor/` (historical Rust-trim audit), `docs/archive/` (legacy product docs),
  `docs/golang-port/PORT-NOTES.md`, assets, LICENSE.
- `rust-core` keeps the full Rust source and its CI workflow as the frozen implementation
  reference.
