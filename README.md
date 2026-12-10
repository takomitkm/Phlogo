<p align="center">
  <img src="assets/phlogo.png" alt="Phlogo" width="480">
</p>

# Phlogo

> **Universal Proxy Measurement & Path Selection Core**
>
> Phlogo is an engine-independent core for proxy network measurement, scoring
> and path selection. Proxy engines (Mihomo, Xray, sing-box, …) are future
> adapters; this repository contains **Core only**.

## Architecture

- **Engine Contract** — small optional interfaces in `engine/`; no engine import.
- **Domain** — Phlogo-owned node identity, catalog snapshots, generations,
  optimization targets (`domain/`).
- **Measurement** — Matrix/Macro definitions and real local executors
  (`measurement/`, `measurement/netmacro`, `measurement/scriptmacro`).
- **Scheduler** — concurrency budgets, retries, cancellation, progress,
  generation checks (`scheduler/`).
- **Storage** — lightweight local JSON measurement history (`storage/`).
- **Scoring / Selection** — audited `ewma-v1` baseline + multi-metric scoring,
  hard filters and hysteresis (`scoring/`, `selection/`).
- **Config / Observability** — `config/`, `observability/`.

```text
adapter (future) ──implements──► engine/ contract
                                     ▲
domain ◄── measurement ◄── scheduler ◄── storage
   ▲            ▲
 scoring ◄── selection
```

## Current status

This phase implements the Core and its contract. **No Mihomo, Xray, or sing-box
adapter is implemented**, and no proxy configuration parser or MiaoSpeed
WebSocket protocol is part of Core. Measurement executors are exercised with
local fake engines/local test servers.

## Verify

```bash
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
go build ./...
```

GitHub Actions additionally runs a benchmark smoke and a short fuzz smoke
(`.github/workflows/go-verify.yml`).

## Documentation

- [Architecture index](docs/architecture/README.md)
- [Implementation report](docs/architecture/IMPLEMENTATION-REPORT.md)
- [Third-party inventory](docs/THIRD_PARTY.md)
- Historical records: [Rust trim](docs/refactor/) · [Rust→Go port](docs/golang-port/) · [Legacy product](docs/archive/)

## License

GNU Affero General Public License v3.0 (AGPL-3.0), see [LICENSE](LICENSE).
