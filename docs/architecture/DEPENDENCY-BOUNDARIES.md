# Dependency Boundaries

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Rules

1. `domain` imports no PhlogoGnosis package.
2. `engine` imports `domain` only.
3. Core packages (`domain`, `engine`, `measurement`, `scheduler`, `storage`,
   `scoring`, `selection`, `security`, `config`, `observability`) never import
   `adapters/`.
4. `adapters/` imports Core, never the reverse.
5. `cmd/` may import both.
6. No cyclic imports.

## Actual edges

| From | To (PhlogoGnosis) |
|---|---|
| `engine` | `domain` |
| `measurement` | `domain`, `security` |
| `measurement/netmacro` | `measurement` |
| `measurement/scriptmacro` | `measurement` |
| `measurement/defaults` | `measurement`, `netmacro`, `scriptmacro` |
| `scheduler` | `domain`, `engine`, `measurement`, `security`, `storage` |
| `storage` | `domain` |
| `selection` | `domain`, `engine`, `scoring` |
| `config` | `security` |
| `observability/redact` | `domain` |
| `adapters/generic` | `domain`, `engine`, `measurement`, `security`, `selection`, `storage` |
| `adapters/standalone` | `domain`, `engine` |
| `adapters/mihomo` | `adapters/generic`, `domain`, `engine`, `measurement`, `security`, `selection`, `storage` |
| `cmd/phlogognosis-demo` | all of the above |
| `cmd/phlogo-e2e` | `adapters/generic`, `domain`, `engine`, `measurement`, `security`, `selection` |
| `cmd/phlogognosis-agent` | `adapters/mihomo`, `observability` |

## Enforced check

```bash
go list -deps ./domain ./engine ./measurement ./scheduler ./storage ./scoring \
  ./selection ./config ./observability ./security | grep -E '(^|/)adapters(/|$)'
```

The command must print nothing (`CORE_CLEAN`). CI runs `go vet`/`go build`/tests,
which also fail on an illegal import cycle.

## External dependencies

| Module | Version | Purpose | Why not stdlib |
|---|---|---|---|
| `github.com/google/uuid` | v1.6.0 | UUIDv5 path/node IDs, random recommendation IDs | Go stdlib has no UUID package; UUID is the established opaque-ID format |

Nothing else is a direct dependency. `go.sum` contains only this module and its
transitive requirements. License and source notes are in `LICENSING.md` and
`docs/THIRD_PARTY.md`.

## Boundary exceptions

- `config` imports `security` to convert `SecurityConfig` into a
  `security.Policy`. Both are Core packages; this is a data conversion, not a
  runtime coupling.
- `adapters/standalone` imports `domain`/`engine` because it is a reference host;
  it does not import `selection` and does not reimplement scoring.
- Test fakes live in `_test.go` files and are not exported as production code.

## Removed packages

The old `checker-miaospeed`, `vproxy-adapter`, `payload-crypto`, `fetch`, and
`filter` packages were removed from Core. Their history remains on `rust-core`
and `archive`; they are not dependencies of the new Core.