<p align="center">
  <img src="assets/phlogo.png" alt="PhlogoGnosis" width="480">
</p>

# PhlogoGnosis

> **Universal Network Path Measurement and Optimization Backend** — Go core.
>
> The trimmed core is implemented in Go. The same design was previously implemented in
> Rust on the `rust-core` branch; the legacy full product lives on `archive`.

## Branches

| Branch | Content | Status |
|---|---|---|
| `main` | Go rewrite of the trimmed core | active |
| `rust-core` | Rust implementation of the same trimmed design (`97a7bcd`) | frozen / read-only |
| `archive` | legacy full subscription product (`24dcf50`) | frozen / read-only |

The Go rewrite changes **language only**: component boundaries, data models, protocol
bytes, security rules and tests match `rust-core`. It does not reintroduce the legacy
product design (admin API, worker, subscription distribution, PostgreSQL schema).

## Workspace

| Package | Role |
|---|---|
| `checker-miaospeed/` | Optional MiaoSpeed WebSocket adapter (protocol golden, result mapping) |
| `domain/` | Normalized proxy-node model + identity fingerprint (optional adapter model) |
| `fetch/` | Controlled HTTP fetch + SSRF guard (blocked ranges, DNS pinning, redirects) |
| `filter/` | Typed Filter-AST parser/evaluator (allowlists, depth/count limits) |
| `observability/` | Structured logging + secret/DSN/URL redaction |
| `payload-crypto/` | XChaCha20-Poly1305 symmetric AEAD for credential storage at rest |
| `scoring/` | Pure `ewma-v1` scoring core (golden fixture; no database) |
| `vproxy-adapter/` | Clash / sing-box / Base64 / URI proxy-config parser |

No `apps/`, database, queue, migrations or deployment assets on `main`.

## Verification

```bash
gofmt -l .            # must be empty
go vet ./...
go build ./...
go test ./...
```

CI: `.github/workflows/go-verify.yml` runs these on GitHub Actions.

## Documentation

- Go port mapping and behavior anchors: [`docs/golang-port/PORT-NOTES.md`](docs/golang-port/PORT-NOTES.md)
- Rust trim audit (historical, describes `rust-core`): [`docs/refactor/`](docs/refactor/)
- Legacy product docs: [`docs/archive/`](docs/archive/)
- Third-party notes: [`docs/THIRD_PARTY.md`](docs/THIRD_PARTY.md)

## License

GNU Affero General Public License v3.0 (AGPL-3.0), see [LICENSE](LICENSE).
