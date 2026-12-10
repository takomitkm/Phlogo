<p align="center">
  <img src="assets/phlogo.png" alt="PhlogoGnosis" width="480">
</p>

# PhlogoGnosis

> **Universal Network Path Measurement and Optimization Backend** — trimmed foundation.
>
> This repository was trimmed from the legacy Phlogo Gnosis subscription service on 2026-12-10.
> The complete legacy product (admin API, worker, subscription distribution, PostgreSQL schema,
> web UI and deployment assets) is preserved read-only on the `archive` branch.

## Status

This is a **library-only workspace**. It intentionally does **not** implement the next-stage
Path Selector, Measurement Engine, or Host Adapter system yet. The trim only keeps reusable
low-level components from the old product.

## Workspace

| Crate | Role |
|---|---|
| `crates/checker-miaospeed` | Optional MiaoSpeed WebSocket adapter (protocol signing, result mapping; golden tests) |
| `crates/domain` | Normalized proxy-node model and identity fingerprint (optional adapter model; **not renamed to Path**) |
| `crates/fetch` | Controlled HTTP fetching + SSRF guard (blocked ranges, DNS pinning, redirect checks) |
| `crates/filter` | Typed Filter-AST parser/evaluator (field/operator allowlists, depth/count limits) |
| `crates/observability` | Structured logging + secret/DSN/subscription-URL redaction |
| `crates/payload-crypto` | XChaCha20-Poly1305 symmetric AEAD for credential storage at rest (**not** post-quantum) |
| `crates/scoring` | Pure `ewma-v1` scoring core (golden fixture tests; no database dependency) |
| `crates/vproxy-adapter` | Optional proxy-config parser (Clash / sing-box / Base64 / URI; compatibility tool) |

## Verification

Heavy checks run in GitHub Actions (`trim-verify` workflow): `cargo metadata`, `cargo fmt --check`,
`cargo check --workspace`, `cargo clippy --workspace --all-targets -- -D warnings`,
`cargo test --workspace`. Contributors only need local language checks (`cargo metadata --no-deps`,
`cargo fmt --all -- --check`).

## Documentation

- Current trim audit and decisions: [`docs/refactor/`](docs/refactor/)
- Historical records from the legacy product: [`docs/archive/`](docs/archive/)
- Third-party licensing notes: [`docs/THIRD_PARTY.md`](docs/THIRD_PARTY.md)

The legacy branch is read-only: do not commit, force-push, delete or rename `archive`.
For old behavior use `git show archive:<path>` or `git diff main...archive`.

## License

GNU Affero General Public License v3.0 (AGPL-3.0), see [LICENSE](LICENSE).
