> **Historical record:** this document describes the earlier Rust→Go language port. The current architecture is documented in [`docs/architecture/`](../architecture/README.md).

# Golang port notes — language-only rewrite of the trimmed core

Date: 2026-12-10
Branches:

- `archive` = legacy full product (Go origin; read-only baseline).
- `rust-core` = the Rust trim result (`97a7bcd`, frozen).
- `main` = this Go rewrite, same design and boundaries as `rust-core`.

This rewrite is **language-only**: component boundaries, data models, protocol bytes,
security rules and tests are preserved. No Path Selector / Measurement Engine / Host
Adapter was added. The legacy product design was not reintroduced.

## Crate → package map

| Rust crate (`rust-core`) | Go package (`main`) | Responsibility |
|---|---|---|
| `crates/domain` | `domain/` | `NormalizedNode`, credentials, fingerprint v1/v2 |
| `crates/fetch` | `fetch/` + `fetch/ssrf/` | controlled HTTP + SSRF guard |
| `crates/filter` | `filter/` | typed Filter-AST parse/eval/parameterized SQL |
| `crates/observability` | `observability/` + `observability/redact/` | structured logging + redaction |
| `crates/payload-crypto` | `payload-crypto/` (`package payloadcrypto`) | XChaCha20-Poly1305 static storage encryption |
| `crates/scoring` | `scoring/` | pure `ewma-v1` scoring core |
| `crates/vproxy-adapter` | `vproxy-adapter/` (`package vproxyadapter`) | Clash/sing-box/Base64/URI parsers |
| `crates/checker-miaospeed` | `checker-miaospeed/` (`package miaospeed`) | MiaoSpeed WS protocol/adapter/result mapping |

## Behavior preservation anchors

- **MiaoSpeed protocol**: `HashMiaoSpeed` hash chain, jsoniter field ordering, Vendor=""
  signing quirk and the P0-02 golden signature are preserved; `TestGoldenSignatureMatchesP002`
  passes the same expected value as the Rust test.
- **Identity fingerprint**: same canonical string (`protocol|server|port|auth|transport|tls|net`),
  repeated percent-decode (max 16), SHA-256 first 16 bytes hex, v2 version stamp.
- **SSRF**: same blocked CIDR list, IPv4-mapped normalization, all-IP fail-closed resolution,
  DNS pinning via a custom `http.Transport` dialer.
- **Scoring**: same EWMA formula/constants/defaults and the `0.967722` golden fixture.
- **Filter**: same field/operator whitelists, depth/condition limits, `$n` parameterized SQL.
- **payload-crypto**: XChaCha20-Poly1305 (symmetric AEAD, 32-byte key, 24-byte random nonce,
  AAD=node id), hex/base64 key parsing, ephemeral fallback.
- **vproxy**: same protocol credential extraction, connection-affecting options,
  Clash/sing-box/Base64/URI parsing and raw payload rebuild.
- **redaction**: same secret field list, DSN/URI/keyword masking and failure-class preservation.

## Go-specific replacements (language idiom, not design)

- `serde_json` → `encoding/json` with struct field ordering for the byte-exact MiaoSpeed body.
- `serde_yaml` → `gopkg.in/yaml.v3`.
- `tokio-tungstenite` → `github.com/gorilla/websocket`.
- `chacha20poly1305` → `golang.org/x/crypto/chacha20poly1305`.
- `uuid` → `github.com/google/uuid`.
- `tracing`/`tracing-subscriber` → `log/slog` + a detector handler.
- `thiserror` → typed Go error structs (`Kind` + message).
- `Option<T>` → pointers for optional strings/structs and empty values for scalar version/hash.

## Tests

87 Go `Test*` functions across 8 packages; the Rust tests were ported 1:1 except:
- the removed builder-roundtrip vproxy tests stay removed (the builder lives only on
  `archive`/old branches);
- the DB-backed scoring acceptance D stays removed with the database layer;
- one extra `FromEnv` empty-env regression test.

Run locally (WSL Go 1.26.8):

```bash
gofmt -l . && go vet ./... && go test ./...
```

CI: `.github/workflows/go-verify.yml` runs gofmt/vet/build/test on GitHub Actions.
